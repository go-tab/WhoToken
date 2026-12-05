// Package httpapi 暴露 WhoToken 的 HTTP 契约端点。
package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-tab/whotoken/backend/internal/portal"
)

type Server struct {
	limiter *ipLimiter
}

// New 构造 HTTP handler。当前 WhoToken 是内部工具，不启用自身鉴权。
// webDir 非空且目录存在时从磁盘提供静态页（部署包形态），否则回退内嵌 FS。
func New(webFS fs.FS, webDir string) http.Handler {
	s := &Server{limiter: newIPLimiter()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/portals", s.listPortals)
	mux.HandleFunc("POST /v1/portals", s.createPortal)
	mux.HandleFunc("PUT /v1/portals/{name}", s.updatePortal)
	mux.HandleFunc("DELETE /v1/portals/{name}", s.deletePortal)
	mux.HandleFunc("POST /v1/introspect", s.introspect)

	if webDir != "" {
		if info, err := os.Stat(webDir); err == nil && info.IsDir() {
			log.Printf("web static from disk: %s -> /whotoken/", webDir)
			mountWeb(mux, http.FileServer(http.Dir(webDir)))
			return mux
		}
		log.Printf("web static dir %q 不存在，回退内嵌资源", webDir)
	}
	if webFS != nil {
		if sub, err := fs.Sub(webFS, "static"); err == nil {
			mountWeb(mux, http.FileServer(http.FS(sub)))
		}
	}
	return mux
}

func mountWeb(mux *http.ServeMux, fileServer http.Handler) {
	mux.Handle("/whotoken/", http.StripPrefix("/whotoken/", fileServer))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/whotoken/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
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
		"source": p.Source, "enabled": p.Enabled,
		"base_url": p.BaseURL, "introspect_path": p.IntrospectPath,
		"third_type": p.ThirdType, "tenant_id": p.TenantID,
		"timeout_ms": p.TimeoutMS, "extra_json": p.ExtraJSON,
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

func (s *Server) createPortal(w http.ResponseWriter, r *http.Request) {
	var input portal.PortalInput
	if !decodeJSON(w, r, &input) {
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
		Portal     string `json:"portal"`
		Token      string `json:"token"`
		JeecgToken string `json:"jeecgtoken"`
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
	token := req.Token
	if strings.TrimSpace(token) == "" {
		token = req.JeecgToken
	}
	identity, err := portal.Introspect(r.Context(), p, token)
	if err != nil {
		log.Printf("introspect failed portal=%s source=%s token_fp=%s err=%v", req.Portal, p.Source, fingerprint(token), err)
		writeJSON(w, http.StatusBadGateway, failure("PORTAL_UPSTREAM_ERROR", err.Error()))
		return
	}
	if !identity.Valid {
		log.Printf("introspect rejected portal=%s source=%s token_fp=%s reason=%s", req.Portal, p.Source, fingerprint(token), identity.Reason)
	}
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
