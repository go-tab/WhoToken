package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-tab/whotoken/backend/internal/portal"
	"github.com/go-tab/whotoken/backend/internal/scripts"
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
	writeJSON(w, http.StatusOK, success(map[string]any{
		"portal": portalView(p), "token_param": portal.TokenParam(p), "apis": apis,
	}))
}

// validateAPIScripts 在保存接口前编译校验两段脚本，避免坏脚本进库。
func (s *Server) validateAPIScripts(w http.ResponseWriter, r *http.Request, input portal.APIInput) bool {
	if err := s.scripts.Validate(r.Context(), "api.request", scripts.RequestFunc, input.RequestScript); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return false
	}
	if err := s.scripts.Validate(r.Context(), "api.response", scripts.ResponseFunc, input.ResponseScript); err != nil {
		writeJSON(w, http.StatusBadRequest, failure("SCRIPT_INVALID", err.Error()))
		return false
	}
	return true
}

func (s *Server) createAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.portalForAPI(w, r); !ok {
		return
	}
	var input portal.APIInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if !s.validateAPIScripts(w, r, input) {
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
	if !s.validateAPIScripts(w, r, input) {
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

// applyTemplate 按实例 kind 重建默认接口列表；页面需先确认，因为会替换该实例的全部接口登记。
func (s *Server) applyTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.portalForAPI(w, r)
	if !ok {
		return
	}
	apis, err := portal.ApplyTemplate(p)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_SAVE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"portal": p.Name, "apis": apis}))
}

// debugAPI 用令牌单跑一条接口，同样走「请求脚本 → HTTP → 结果脚本」两个环节。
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
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", "请填写令牌"))
		return
	}
	if len(token) > 4096 {
		writeJSON(w, http.StatusBadRequest, failure("PORTAL_BIND_ERROR", "令牌过长"))
		return
	}
	param := portal.TokenParam(p)
	snapshot := portal.RequestSnapshot{
		Method: http.MethodGet, Path: "/", URL: "/",
		Query:   map[string]string{"portal": p.Name, param: token},
		Headers: map[string]string{}, Cookies: map[string]string{},
	}
	resolution := portal.RequestResolution{
		Portal: p, Token: token, TokenSource: "query:" + param,
		StripQuery: []string{"portal", param},
	}
	writeJSON(w, http.StatusOK, success(s.runAPI(r.Context(), p, a, snapshot, resolution, nil)))
}

func maskTokenInBody(body, token string) string {
	return maskToken(body, token)
}

// maskToken 把日志、响应与请求预览里可能回显的令牌统一替换成 <JWT>。
func maskToken(text, token string) string {
	if token == "" {
		return text
	}
	return strings.ReplaceAll(text, token, "<JWT>")
}

func truncateIdentityText(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > 300 {
		return string(runes[:300])
	}
	return string(runes)
}

func sanitizeAggregateError(err error, token string) string {
	return truncateIdentityText(maskToken(err.Error(), token))
}
