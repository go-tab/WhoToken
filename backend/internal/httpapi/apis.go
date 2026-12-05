package httpapi

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/go-tab/whotoken/backend/internal/portal"
)

// portalForAPI 找出路径 {name} 对应的实例；配置加载失败与实例不存在分别返回 500/404。
func (s *Server) portalForAPI(w http.ResponseWriter, r *http.Request) (portal.Portal, bool) {
	all, err := portal.LoadAll()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return portal.Portal{}, false
	}
	name := r.PathValue("name")
	for _, p := range all {
		if p.Name == name {
			return p, true
		}
	}
	writeJSON(w, http.StatusNotFound, failure("PORTAL_UNKNOWN", "未配置该门户"))
	return portal.Portal{}, false
}

func (s *Server) listAPIs(w http.ResponseWriter, r *http.Request) {
	p, ok := s.portalForAPI(w, r)
	if !ok {
		return
	}
	if err := portal.EnsureStarterAPI(p); err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	apis, err := portal.ListAPIs(p.Name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("PORTAL_CONFIG_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"portal": portalView(p), "apis": apis}))
}

func (s *Server) createAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.portalForAPI(w, r); !ok {
		return
	}
	var input portal.APIInput
	if !decodeJSON(w, r, &input) {
		return
	}
	created, err := portal.CreateAPI(r.PathValue("name"), input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, success(created))
}

func (s *Server) updateAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.portalForAPI(w, r); !ok {
		return
	}
	var input portal.APIInput
	if !decodeJSON(w, r, &input) {
		return
	}
	updated, err := portal.UpdateAPI(r.PathValue("name"), r.PathValue("api"), input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, portal.ErrAPINotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(updated))
}

func (s *Server) deleteAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.portalForAPI(w, r); !ok {
		return
	}
	if err := portal.DeleteAPI(r.PathValue("name"), r.PathValue("api")); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, portal.ErrAPINotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"name": r.PathValue("api")}))
}

func (s *Server) debugAPI(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, failure("PORTAL_RATE_LIMITED", "请求过于频繁"))
		return
	}
	p, ok := s.portalForAPI(w, r)
	if !ok {
		return
	}
	apiName := r.PathValue("api")
	a, err := portal.GetAPI(p.Name, apiName)
	if err != nil {
		writeJSON(w, http.StatusNotFound, failure("PORTAL_UNKNOWN", err.Error()))
		return
	}
	var req struct {
		Token      string `json:"token"`
		JeecgToken string `json:"jeecgtoken"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		token = strings.TrimSpace(req.JeecgToken)
	}
	if token == "" {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", "请填写令牌"))
		return
	}
	if len(token) > 4096 {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", "令牌过长"))
		return
	}
	result, err := portal.InvokeAPI(r.Context(), p, a, token)
	if err != nil {
		log.Printf("api debug failed portal=%s api=%s token_fp=%s err=%v", p.Name, apiName, fingerprint(token), err)
		writeJSON(w, http.StatusBadGateway, failure("PORTAL_UPSTREAM_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(result))
}
