package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-tab/whotoken/backend/internal/auth"
)

func sessionFromRequest(r *http.Request) (auth.Session, bool) {
	cookie, err := r.Cookie(auth.SessionCookie)
	if err != nil {
		return auth.Session{}, false
	}
	return auth.SessionFromToken(cookie.Value)
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := sessionFromRequest(r); !ok {
			writeJSON(w, http.StatusUnauthorized, failure("AUTH_REQUIRED", "请先登录"))
			return
		}
		next(w, r)
	}
}

func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return requireAuth(func(w http.ResponseWriter, r *http.Request) {
		session, _ := sessionFromRequest(r)
		if session.Role != auth.RoleAdmin {
			writeJSON(w, http.StatusForbidden, failure("AUTH_FORBIDDEN", "需要管理员权限"))
			return
		}
		next(w, r)
	})
}

// webLoginRequired 决定调试台 Web 是否强制浏览器登录；默认关闭。
// 与 runtimeconfig 读同一个环境变量，配置文件里的值已由 Load() 回填到进程环境。
func webLoginRequired() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("WHOTOKEN_WEB_LOGIN_REQUIRED"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    token,
		Path:     "/whotoken",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   12 * 60 * 60,
		Expires:  time.Now().Add(12 * time.Hour),
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	user, ok, err := auth.Authenticate(input.Username, input.Password)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("AUTH_STORE_ERROR", err.Error()))
		return
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, failure("AUTH_INVALID_CREDENTIALS", "用户名或密码不正确"))
		return
	}
	token, err := auth.CreateSession(user)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("AUTH_SESSION_ERROR", err.Error()))
		return
	}
	setSessionCookie(w, token)
	writeJSON(w, http.StatusOK, success(map[string]any{"username": user.Username, "role": user.Role}))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.SessionCookie); err == nil {
		auth.DeleteSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/whotoken",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
	})
	writeJSON(w, http.StatusOK, success(map[string]any{"ok": true}))
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	session, ok := sessionFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusOK, success(map[string]any{
			"authenticated":      false,
			"web_login_required": webLoginRequired(),
		}))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{
		"authenticated":      true,
		"username":           session.Username,
		"role":               session.Role,
		"web_login_required": webLoginRequired(),
	}))
}

func (s *Server) listUsers(w http.ResponseWriter, _ *http.Request) {
	users, err := auth.ListUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, failure("AUTH_STORE_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"users": users}))
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var input auth.CreateInput
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := auth.CreateUser(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, failure("AUTH_USER_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, success(user))
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var input auth.UpdateInput
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := auth.UpdateUser(r.PathValue("username"), input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("AUTH_USER_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(user))
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	err := auth.DeleteUser(r.PathValue("username"))
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, auth.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, failure("AUTH_USER_ERROR", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, success(map[string]any{"username": r.PathValue("username")}))
}
