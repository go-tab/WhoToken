package portal

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 调试台令牌暂存。
//
// 调试台每次都要粘一个 A（门户）带出的 JWT；门户默认令牌有效期是 7 天，
// 关一次页面就丢、每次都重贴，调试成本全花在复制粘贴上。这里按实例把令牌
// 存进本地 SQLite（与实例/接口登记同一个库），默认 7 天，令牌自带 exp 更早就按 exp。
//
// 边界：只服务本机调试台（WhoToken 默认只监听回环），不参与 /v1/aggregate 的取令牌逻辑，
// 也不进任何对外响应；验真请求仍由调用方显式带令牌。
const (
	// DebugTokenTTL 门户默认令牌有效期 7 天
	DebugTokenTTL = 7 * 24 * time.Hour
	// debugTokenMaxLen 单条令牌长度上限，防异常粘贴撑爆本地库
	debugTokenMaxLen = 8192

	debugTokenTableSQL = `CREATE TABLE IF NOT EXISTS portal_debug_tokens (
		portal TEXT PRIMARY KEY,
		token TEXT NOT NULL,
		token_param TEXT NOT NULL DEFAULT '',
		expires_at INTEGER NOT NULL,
		updated_at TEXT NOT NULL
	)`
)

// ErrDebugTokenExpired 表示令牌自身 exp 已经过去，存下来只会立刻失效。
var ErrDebugTokenExpired = errors.New("令牌已过期（exp 早于当前时间）")

// DebugToken 是某个实例暂存的调试令牌；ExpiresAt 为毫秒时间戳。
type DebugToken struct {
	Portal     string `json:"portal"`
	Token      string `json:"token"`
	TokenParam string `json:"token_param"`
	ExpiresAt  int64  `json:"expires_at"`
	UpdatedAt  string `json:"updated_at"`
}

// DebugTokenExpiry 计算暂存失效时间：取「现在 + 7 天」与令牌 exp 的更早者。
func DebugTokenExpiry(token string, now time.Time) time.Time {
	deadline := now.Add(DebugTokenTTL)
	if exp, ok := jwtExpiry(token); ok && exp.Before(deadline) {
		return exp
	}
	return deadline
}

// jwtExpiry 从 JWT 载荷里读 exp；解不出来返回 false，交给固定 7 天兜底。
func jwtExpiry(token string) (time.Time, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp float64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(int64(claims.Exp), 0), true
}

// GetDebugToken 读取实例暂存的令牌；过期记录顺手清掉，按未命中处理。
func GetDebugToken(portalName string) (DebugToken, bool, error) {
	portalName = strings.TrimSpace(portalName)
	if portalName == "" {
		return DebugToken{}, false, errors.New("portal required")
	}
	db, err := openDB()
	if err != nil {
		return DebugToken{}, false, err
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	if _, err := db.Exec(`DELETE FROM portal_debug_tokens WHERE portal = ? AND expires_at <= ?`, portalName, now); err != nil {
		return DebugToken{}, false, fmt.Errorf("清理过期调试令牌失败: %w", err)
	}
	var record DebugToken
	err = db.QueryRow(
		`SELECT portal, token, token_param, expires_at, updated_at FROM portal_debug_tokens WHERE portal = ?`,
		portalName,
	).Scan(&record.Portal, &record.Token, &record.TokenParam, &record.ExpiresAt, &record.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DebugToken{}, false, nil
	}
	if err != nil {
		return DebugToken{}, false, fmt.Errorf("读取调试令牌失败: %w", err)
	}
	return record, true, nil
}

// SaveDebugToken 覆盖保存实例的调试令牌；token 传空串即删除。
func SaveDebugToken(portalName, token, tokenParam string) (DebugToken, error) {
	portalName = strings.TrimSpace(portalName)
	if portalName == "" {
		return DebugToken{}, errors.New("portal required")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		if err := DeleteDebugToken(portalName); err != nil {
			return DebugToken{}, err
		}
		return DebugToken{Portal: portalName}, nil
	}
	if len(token) > debugTokenMaxLen {
		return DebugToken{}, fmt.Errorf("令牌过长（上限 %d 字节）", debugTokenMaxLen)
	}

	now := time.Now()
	expiresAt := DebugTokenExpiry(token, now).UnixMilli()
	if expiresAt <= now.UnixMilli() {
		return DebugToken{}, ErrDebugTokenExpired
	}
	record := DebugToken{
		Portal:     portalName,
		Token:      token,
		TokenParam: strings.TrimSpace(tokenParam),
		ExpiresAt:  expiresAt,
		UpdatedAt:  nowString(),
	}

	db, err := openDB()
	if err != nil {
		return DebugToken{}, err
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO portal_debug_tokens (portal, token, token_param, expires_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(portal) DO UPDATE SET
			token = excluded.token,
			token_param = excluded.token_param,
			expires_at = excluded.expires_at,
			updated_at = excluded.updated_at
	`, record.Portal, record.Token, record.TokenParam, record.ExpiresAt, record.UpdatedAt); err != nil {
		return DebugToken{}, fmt.Errorf("保存调试令牌失败: %w", err)
	}
	return record, nil
}

// DeleteDebugToken 删除实例的调试令牌；不存在也算成功。
func DeleteDebugToken(portalName string) error {
	portalName = strings.TrimSpace(portalName)
	if portalName == "" {
		return errors.New("portal required")
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM portal_debug_tokens WHERE portal = ?`, portalName); err != nil {
		return fmt.Errorf("删除调试令牌失败: %w", err)
	}
	return nil
}
