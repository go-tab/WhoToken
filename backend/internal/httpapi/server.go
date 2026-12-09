// Package httpapi 暴露 WhoToken 的 HTTP 契约端点。
package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-tab/whotoken/backend/internal/logging"
	"github.com/go-tab/whotoken/backend/internal/portal"
	"github.com/go-tab/whotoken/backend/internal/scripts"
)

type Server struct {
	limiter *ipLimiter
	scripts *scripts.Engine
	debug   bool
}

// New 构造 HTTP handler。调试台启用自身鉴权；宿主验真链路保持开放。
// webDir 非空且目录存在时从磁盘提供静态页（部署包形态），否则回退内嵌 FS。
func New(webFS fs.FS, webDir string) http.Handler {
	s := &Server{limiter: newIPLimiter(), scripts: scripts.NewEngine(), debug: debugLoggingEnabled()}
	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /whotoken/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	// 宿主验真链路（introspect / aggregate）与只读配置清单保持开放；写操作需要登录，用户管理仅管理员可用。
	apiMux.HandleFunc("POST /whotoken/v1/auth/login", s.login)
	apiMux.HandleFunc("POST /whotoken/v1/auth/logout", s.logout)
	apiMux.HandleFunc("GET /whotoken/v1/auth/session", s.getSession)
	apiMux.HandleFunc("GET /whotoken/v1/users", requireAdmin(s.listUsers))
	apiMux.HandleFunc("POST /whotoken/v1/users", requireAdmin(s.createUser))
	apiMux.HandleFunc("PUT /whotoken/v1/users/{username}", requireAdmin(s.updateUser))
	apiMux.HandleFunc("DELETE /whotoken/v1/users/{username}", requireAdmin(s.deleteUser))
	apiMux.HandleFunc("GET /whotoken/v1/portals", s.listPortals)
	apiMux.HandleFunc("POST /whotoken/v1/portals", requireAdmin(s.createPortal))
	apiMux.HandleFunc("PUT /whotoken/v1/portals/{name}", requireAdmin(s.updatePortal))
	apiMux.HandleFunc("DELETE /whotoken/v1/portals/{name}", requireAdmin(s.deletePortal))
	apiMux.HandleFunc("GET /whotoken/v1/portals/{name}/apis", s.listAPIs)
	apiMux.HandleFunc("POST /whotoken/v1/portals/{name}/apis", requireAdmin(s.createAPI))
	apiMux.HandleFunc("PUT /whotoken/v1/portals/{name}/apis/{api}", requireAdmin(s.updateAPI))
	apiMux.HandleFunc("DELETE /whotoken/v1/portals/{name}/apis/{api}", requireAdmin(s.deleteAPI))
	apiMux.HandleFunc("POST /whotoken/v1/portals/{name}/apis/template", requireAdmin(s.applyTemplate))
	apiMux.HandleFunc("POST /whotoken/v1/portals/{name}/apis/{api}/debug", requireAdmin(s.debugAPI))
	// 调试台暂存的门户令牌：按实例存本地库，默认 7 天（令牌 exp 更早则按 exp）。
	apiMux.HandleFunc("GET /whotoken/v1/portals/{name}/debug-token", requireAuth(s.getDebugToken))
	apiMux.HandleFunc("PUT /whotoken/v1/portals/{name}/debug-token", requireAuth(s.saveDebugToken))
	apiMux.HandleFunc("POST /whotoken/v1/scripts/validate", requireAuth(s.validateScripts))
	apiMux.HandleFunc("POST /whotoken/v1/introspect", s.introspect)
	apiMux.HandleFunc("POST /whotoken/v1/aggregate", s.aggregate)

	var staticFS fs.FS
	if webDir != "" {
		if info, err := os.Stat(webDir); err == nil && info.IsDir() {
			logging.Infof("web static from disk: %s -> /whotoken/", webDir)
			staticFS = os.DirFS(webDir)
		} else {
			logging.Infof("web static dir %q 不存在，回退内嵌资源", webDir)
		}
	}
	if staticFS == nil && webFS != nil {
		if sub, err := fs.Sub(webFS, "static"); err == nil {
			staticFS = sub
		}
	}
	// 所有路由都显式带 /whotoken 基座；根路径不暴露任何 API，避免共享服务器上的路由污染。
	if staticFS != nil {
		mountWeb(apiMux, staticFS)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(portal.RequestIDHeader)
		if !requestIDPattern.MatchString(id) {
			id = newRequestID()
		}
		gtabTraceID := r.Header.Get(portal.GTabTraceIDHeader)
		if !gtabTraceIDPattern.MatchString(gtabTraceID) {
			gtabTraceID = ""
		}
		w.Header().Set(portal.RequestIDHeader, id)
		if gtabTraceID != "" {
			w.Header().Set(portal.GTabTraceIDHeader, gtabTraceID)
		}
		ctx := portal.WithGTabTraceID(portal.WithRequestID(r.Context(), id), gtabTraceID)
		recorder := &statusRecorder{ResponseWriter: w}
		start := time.Now()
		apiMux.ServeHTTP(recorder, r.WithContext(ctx))
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		if s.debug {
			logging.Accessf("level=debug %s event=http_access method=%s path=%s status=%d elapsed_ms=%d",
				traceLogFields(ctx), r.Method, r.URL.Path, status, time.Since(start).Milliseconds())
		}
	})
}

// 与宿主同口径：单请求 ID 合法值原样透传，缺失/非法时本地生成并回写；
// 会话级 ID 只接受合法值，缺失或非法时直接不回写、不生成替代值。
var (
	requestIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	gtabTraceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
)

// traceLogFields 统一拼出日志前缀；没有会话链路 ID 时与原来的 request_id=... 完全一致。
func traceLogFields(ctx context.Context) string {
	fields := "request_id=" + portal.RequestIDFromContext(ctx)
	if id := portal.GTabTraceIDFromContext(ctx); id != "" {
		fields += " gtab_trace_id=" + id
	}
	return fields
}

// statusRecorder 只记录首个响应状态；Unwrap 保留底层 ResponseWriter 的可选能力。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func newRequestID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "req-fallback"
	}
	return hex.EncodeToString(buf)
}

func debugLoggingEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WHOTOKEN_DEBUG"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// logDebug 只在 WHOTOKEN_DEBUG=1 时输出一行结构化日志；detail 中不得含令牌明文。
func (s *Server) logDebug(ctx context.Context, event, detail string) {
	if !s.debug {
		return
	}
	logging.Debugf("level=debug %s event=%s %s", traceLogFields(ctx), event, detail)
}

func mountWeb(mux *http.ServeMux, staticFS fs.FS) {
	fileServer := http.FileServer(http.FS(staticFS))
	mux.Handle("/whotoken/", http.StripPrefix("/whotoken/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(r.URL.Path, "/")
		// 登录页本身必须免登录可达，否则会形成重定向循环。自动登录也经由本页完成：
		// 前端识别 web_login_required=false 后预填并提交默认账户，流程与其他登录一致。
		if clean == "login" {
			serveIndex(w, r, staticFS)
			return
		}
		if !isPublicWebAsset(clean) {
			if _, ok := sessionFromRequest(r); !ok {
				http.Redirect(w, r, "/whotoken/login", http.StatusFound)
				return
			}
		}
		if isPortalDetailPath(r.URL.Path) {
			serveIndex(w, r, staticFS)
			return
		}
		fileServer.ServeHTTP(w, r)
	})))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/whotoken/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
}

// isPublicWebAsset 判断是否为登录页也需要加载的静态资源；其余文档路由走会话校验。
func isPublicWebAsset(path string) bool {
	clean := strings.TrimPrefix(path, "/")
	if clean == "" {
		return false
	}
	if strings.HasPrefix(clean, "assets/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".js", ".css", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".ico", ".woff", ".woff2", ".map":
		return true
	default:
		return false
	}
}

// isPortalDetailPath 判断是否为前端子页面路由；静态资源仍交给 FileServer。
func isPortalDetailPath(path string) bool {
	clean := strings.TrimPrefix(path, "/")
	return clean == "login" || clean == "users" || clean == "portals" || strings.HasPrefix(clean, "portals/")
}

func serveIndex(w http.ResponseWriter, r *http.Request, staticFS fs.FS) {
	data, err := fs.ReadFile(staticFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func success(data any) map[string]any {
	return map[string]any{"code": 0, "message": "ok", "data": data}
}

func failure(code, message string) map[string]any {
	return map[string]any{"code": code, "message": message, "data": nil}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", err.Error()))
		return false
	}
	if err := json.Unmarshal(body, target); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", err.Error()))
		return false
	}
	return true
}

func portalView(p portal.Portal) map[string]any {
	return map[string]any{
		"name": p.Name, "display_name": p.DisplayName, "category": p.Category, "kind": p.Kind,
		"source": p.Source, "enabled": p.Enabled, "tested": p.Tested,
		"base_url": p.BaseURL, "introspect_path": p.IntrospectPath, "token_sources": p.TokenSources,
		"third_type": p.ThirdType, "tenant_id": p.TenantID,
		"timeout_ms": p.TimeoutMS, "extra_json": p.ExtraJSON,
		"account_mode": p.AccountMode, "account_rule": p.AccountRule, "account_mapping": p.AccountMapping,
	}
}

func (s *Server) listPortals(w http.ResponseWriter, _ *http.Request) {
	all, err := portal.LoadAll()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	items := make([]map[string]any, 0, len(all))
	for _, p := range all {
		items = append(items, portalView(p))
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"portals": items}))
}

// validateAccountRule 只编译校验实例级开户规则草稿，不保存、不发请求。
func (s *Server) validateAccountRule(w http.ResponseWriter, r *http.Request, input portal.PortalInput) bool {
	if !strings.EqualFold(strings.TrimSpace(input.AccountMode), portal.AccountModeRule) {
		return true
	}
	if err := s.scripts.Validate(r.Context(), "portal.account", scripts.AccountFunc, input.AccountRule); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return false
	}
	return true
}

func (s *Server) createPortal(w http.ResponseWriter, r *http.Request) {
	var input portal.PortalInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if !s.validateAccountRule(w, r, input) {
		return
	}
	p, err := portal.CreatePortal(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, success(portalView(p)))
}

func (s *Server) updatePortal(w http.ResponseWriter, r *http.Request) {
	var input portal.PortalInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if !s.validateAccountRule(w, r, input) {
		return
	}
	p, err := portal.UpdatePortal(r.PathValue("name"), input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, portal.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(portalView(p)))
}

func (s *Server) deletePortal(w http.ResponseWriter, r *http.Request) {
	err := portal.DeletePortal(r.PathValue("name"))
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, portal.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"name": r.PathValue("name")}))
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func fingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

func (s *Server) introspect(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, failure("PORTAL_RATE_LIMITED", "请求过于频繁"))
		return
	}
	var req struct {
		Portal string `json:"portal"`
		Token  string `json:"token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	portals, err := portal.LoadEnabled()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	p, ok := portals[req.Portal]
	if !ok {
		writeJSON(w, http.StatusNotFound, failure("PORTAL_UNKNOWN", "未配置该门户"))
		return
	}
	token := strings.TrimSpace(req.Token)
	identity, err := portal.Introspect(r.Context(), p, token)
	if err != nil {
		reason := sanitizeAggregateError(err, token)
		logging.Errorf("level=error %s event=introspect_failed portal=%s source=%s token_fp=%s err=%q",
			traceLogFields(r.Context()), req.Portal, p.Source, fingerprint(token), reason)
		writeJSON(w, http.StatusBadGateway, failure("PORTAL_UPSTREAM_ERROR", reason))
		return
	}
	if !identity.Valid {
		logging.Errorf("level=error %s event=introspect_rejected portal=%s source=%s token_fp=%s reason=%q",
			traceLogFields(r.Context()), req.Portal, p.Source, fingerprint(token), maskToken(identity.Reason, token))
	}
	s.logDebug(r.Context(), "introspect_done", fmt.Sprintf("portal=%s valid=%t token_fp=%s", req.Portal, identity.Valid, fingerprint(token)))
	writeJSON(w, http.StatusOK, success(identity))
}

type ipLimiter struct {
	mu      sync.Mutex
	hits    map[string][]time.Time
	maxHits int
	window  time.Duration
}

func newIPLimiter() *ipLimiter {
	return &ipLimiter{hits: make(map[string][]time.Time), maxHits: 120, window: time.Minute}
}

func (l *ipLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	recent := l.hits[ip][:0]
	for _, t := range l.hits[ip] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.maxHits {
		l.hits[ip] = recent
		return false
	}
	l.hits[ip] = append(recent, now)
	return true
}
