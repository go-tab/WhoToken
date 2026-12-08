package auth

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// SessionCookie 是调试台会话 cookie 名。
const SessionCookie = "whotoken_session"

const sessionTTL = 12 * time.Hour

// Session 是当前登录态；角色每次从账户记录读取，避免改角色后旧会话仍保留权限。
type Session struct {
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
}

var sessionStore = struct {
	sync.Mutex
	tokens map[string]Session
}{tokens: make(map[string]Session)}

// CreateSession 为已验证账户创建会话，返回随 cookie 下发的随机令牌。
func CreateSession(user User) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	sessionStore.Lock()
	sessionStore.tokens[token] = Session{
		Username:  user.Username,
		Role:      user.Role,
		ExpiresAt: time.Now().Add(sessionTTL),
	}
	sessionStore.Unlock()
	return token, nil
}

// SessionFromToken 校验令牌并读取最新账户状态；过期、停用或已删除账户的会话立即失效。
func SessionFromToken(token string) (Session, bool) {
	if token == "" {
		return Session{}, false
	}
	sessionStore.Lock()
	session, ok := sessionStore.tokens[token]
	if ok && !time.Now().Before(session.ExpiresAt) {
		delete(sessionStore.tokens, token)
		ok = false
	}
	sessionStore.Unlock()
	if !ok {
		return Session{}, false
	}
	user, err := GetUser(session.Username)
	if err != nil || !user.Enabled {
		DeleteSession(token)
		return Session{}, false
	}
	session.Role = user.Role
	return session, true
}

// DeleteSession 注销单个会话。
func DeleteSession(token string) {
	sessionStore.Lock()
	delete(sessionStore.tokens, token)
	sessionStore.Unlock()
}
