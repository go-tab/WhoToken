package portal

import (
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"
)

func fakeJWT(exp time.Time) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"exp":` + strconv.FormatInt(exp.Unix(), 10) + `}`))
	return "header." + payload + ".signature"
}

// 非 JWT 按 7 天兜底，令牌 exp 更早时按 exp，更晚仍按 7 天。
func TestDebugTokenExpiry(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	if got := DebugTokenExpiry("not-a-jwt", now); !got.Equal(now.Add(DebugTokenTTL)) {
		t.Fatalf("非 JWT 应按 7 天：%v", got)
	}
	soon := now.Add(2 * time.Hour)
	if got := DebugTokenExpiry(fakeJWT(soon), now); !got.Equal(soon) {
		t.Fatalf("应按令牌 exp 截断：期望 %v，实际 %v", soon, got)
	}
	later := now.Add(30 * 24 * time.Hour)
	if got := DebugTokenExpiry(fakeJWT(later), now); !got.Equal(now.Add(DebugTokenTTL)) {
		t.Fatalf("令牌 exp 更晚时仍按 7 天：期望 %v，实际 %v", now.Add(DebugTokenTTL), got)
	}
}

// 按实例保存/读取/清除；过期令牌拒绝保存，历史过期记录读取时清理。
func TestDebugTokenStore(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	if _, found, err := GetDebugToken("demo"); err != nil || found {
		t.Fatalf("空库不应命中：found=%v err=%v", found, err)
	}

	saved, err := SaveDebugToken("demo", "token-a", "jeecgtoken")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.Token != "token-a" || saved.ExpiresAt <= time.Now().UnixMilli() {
		t.Fatalf("保存结果不符: %+v", saved)
	}
	record, found, err := GetDebugToken("demo")
	if err != nil || !found || record.Token != "token-a" || record.TokenParam != "jeecgtoken" {
		t.Fatalf("读取结果不符: %+v found=%v err=%v", record, found, err)
	}
	// 实例之间互不影响
	if _, found, _ := GetDebugToken("other"); found {
		t.Fatal("其它实例不应命中")
	}

	if _, err := SaveDebugToken("demo", "", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, found, _ := GetDebugToken("demo"); found {
		t.Fatal("清除后不应命中")
	}

	if _, err := SaveDebugToken("demo", fakeJWT(time.Now().Add(-time.Minute)), ""); !errors.Is(err, ErrDebugTokenExpired) {
		t.Fatalf("已过期令牌应拒绝保存: %v", err)
	}
}
