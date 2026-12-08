package httpapi

import "testing"

func TestBuildVerificationKeepsLegacyMappings(t *testing.T) {
	verification := buildVerification(map[string]any{
		"valid": true, "username": "zhangsan", "realname": "张三",
		"org_code": "A01", "roles": []any{"admin", "viewer"},
		"permissions": []any{"report:view"},
	})
	if verification.SchemaVersion != 1 || verification.Status != "ok" || verification.ReasonCode != "OK" {
		t.Fatalf("成功信封不正确: %+v", verification)
	}
	username, ok := verification.Fields["username"]
	if !ok || username.SQLKey != "__external_username" || len(username.LegacySQLKeys) == 0 || username.LegacySQLKeys[0] != "__portal_username" {
		t.Fatalf("username 映射丢失: %+v", username)
	}
	roles := verification.Fields["roles"]
	if !roles.SQLEligible || roles.SQLKey != "__external_roles" {
		t.Fatalf("roles 映射丢失: %+v", roles)
	}
	if got, ok := roles.Value.([]string); !ok || len(got) != 2 {
		t.Fatalf("roles 应归一为 []string: %#v", roles.Value)
	}
	permissions := verification.Fields["permissions"]
	if permissions.SQLKey != "" || permissions.SQLEligible {
		t.Fatalf("未声明字段默认不进 SQL: %+v", permissions)
	}
	if _, ok := verification.Fields["display_name"]; !ok {
		t.Fatal("display_name 应由 realname 自动补齐")
	}
}

func TestBuildVerificationFailsClosedWithoutUsername(t *testing.T) {
	verification := buildVerification(map[string]any{"valid": true, "reason": "ok"})
	if verification.Status != "failed" || verification.ReasonCode != "IDENTITY_USER_MISSING" {
		t.Fatalf("验真通过但没有用户名应 fail-closed: %+v", verification)
	}
}

func TestBuildVerificationMarksInvalidToken(t *testing.T) {
	verification := buildVerification(map[string]any{"valid": false, "reason": "token expired"})
	if verification.Status != "failed" || verification.ReasonCode != "TOKEN_INVALID" || verification.Reason != "token expired" {
		t.Fatalf("令牌无效分类不正确: %+v", verification)
	}
}
