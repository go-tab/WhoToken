package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-tab/whotoken/backend/internal/portal"
)

// debugTokenPayload 是调试台暂存令牌的读写结构；saved=false 表示该实例没有存储。
type debugTokenPayload struct {
	Saved      bool   `json:"saved"`
	Token      string `json:"token"`
	TokenParam string `json:"token_param"`
	ExpiresAt  int64  `json:"expires_at"`
}

func (s *Server) getDebugToken(w http.ResponseWriter, r *http.Request) {
	p, ok := s.portalForAPI(w, r)
	if !ok {
		return
	}
	record, found, err := portal.GetDebugToken(p.Name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("DEBUG_TOKEN_READ_ERROR", err.Error()))
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, success(debugTokenPayload{Saved: false, TokenParam: portal.TokenParam(p)}))
		return
	}
	writeJSON(w, http.StatusOK, success(debugTokenPayload{
		Saved:      true,
		Token:      record.Token,
		TokenParam: record.TokenParam,
		ExpiresAt:  record.ExpiresAt,
	}))
}

// saveDebugToken 保存/清除调试台令牌：token 留空表示删除该实例的存储。
func (s *Server) saveDebugToken(w http.ResponseWriter, r *http.Request) {
	p, ok := s.portalForAPI(w, r)
	if !ok {
		return
	}
	var input struct {
		Token      string `json:"token"`
		TokenParam string `json:"token_param"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	record, err := portal.SaveDebugToken(p.Name, input.Token, input.TokenParam)
	if err != nil {
		if errors.Is(err, portal.ErrDebugTokenExpired) {
			writeJSON(w, http.StatusBadRequest, failure("DEBUG_TOKEN_EXPIRED", err.Error()))
			return
		}
		writeJSON(w, http.StatusInternalServerError, failure("DEBUG_TOKEN_SAVE_ERROR", err.Error()))
		return
	}
	if strings.TrimSpace(input.Token) == "" {
		writeJSON(w, http.StatusOK, success(debugTokenPayload{Saved: false, TokenParam: portal.TokenParam(p)}))
		return
	}
	writeJSON(w, http.StatusOK, success(debugTokenPayload{
		Saved:      true,
		Token:      record.Token,
		TokenParam: record.TokenParam,
		ExpiresAt:  record.ExpiresAt,
	}))
}
