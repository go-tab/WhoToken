// Package httpapi 暴露 WhoToken 的 HTTP 契约端点。
package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-tab/whotoken/backend/internal/portal"
)

type Server struct {
	portals map[string]portal.Portal
	token   string
	webFS   fs.FS
	limiter *ipLimiter
}

// New 构造 HTTP handler。token 为空时全部鉴权失败（fail-closed）。
// webDir 非空且目录存在时从磁盘提供静态页（部署包形态），否则回退内嵌 FS。
func New(portals map[string]portal.Portal, token string, webFS fs.FS, webDir string) http.Handler {
	s := &Server{portals: portals, token: token, webFS: webFS, limiter: newIPLimiter()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /v1/portals", s.listPortals)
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

func (s *Server) authorized(r *http.Request) bool {
	if s.token == "" {
		return false
	}
	return r.Header.Get("Authorization") == "Bearer "+s.token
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

func (s *Server) listPortals(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, failure("UNAUTHORIZED", "Bearer token 不匹配"))
		return
	}
	names := make([]string, 0, len(s.portals))
	for name := range s.portals {
		names = append(names, name)
	}
	sort.Strings(names)
	items := make([]map[string]any, 0, len(names))
	for _, name := range names {
		p := s.portals[name]
		items = append(items, map[string]any{
			"name": p.Name, "kind": p.Kind, "base_url": p.BaseURL,
			"introspect_path": p.IntrospectPath, "third_type": p.ThirdType, "tenant_id": p.TenantID,
		})
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"portals": items}))
}

func (s *Server) introspect(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, failure("UNAUTHORIZED", "Bearer token 不匹配"))
		return
	}
	if !s.limiter.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, failure("PORTAL_RATE_LIMITED", "请求过于频繁"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", err.Error()))
		return
	}
	var req struct {
		Portal     string `json:"portal"`
		Token      string `json:"token"`
		JeecgToken string `json:"jeecgtoken"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", err.Error()))
		return
	}
	p, ok := s.portals[req.Portal]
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
		log.Printf("introspect failed portal=%s token_fp=%s err=%v", req.Portal, fingerprint(token), err)
		writeJSON(w, http.StatusBadGateway, failure("PORTAL_UPSTREAM_ERROR", err.Error()))
		return
	}
	if !identity.Valid {
		log.Printf("introspect rejected portal=%s token_fp=%s reason=%s", req.Portal, fingerprint(token), identity.Reason)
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
