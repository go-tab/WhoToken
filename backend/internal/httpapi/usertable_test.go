package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-tab/whotoken/backend/internal/portal"
	"github.com/go-tab/whotoken/backend/internal/scripts"
)

func userTableTestServer() *Server {
	return &Server{limiter: newIPLimiter(), scripts: scripts.NewEngine()}
}

func TestUserTableSkippedWithoutSceneHint(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{"valid": true, "username": "admin"}
	p := portal.Portal{Name: "demo", AccountMode: portal.AccountModeRule, AccountRule: portal.DefaultAccountRule}
	got := s.buildUserTable(context.Background(), p, accountHint{}, identity,
		buildVerification(identity), nil, map[string]any{})
	if got.Status != "skipped" || got.Mode != portal.AccountModeRule || len(got.Fields) != 0 {
		t.Fatalf("宿主未标注时应跳过，且不生成字段: %+v", got)
	}
}

func TestUserTableSkippedWhenVerificationFailed(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{"valid": false, "reason": "门户判定令牌无效"}
	p := portal.Portal{Name: "demo", AccountMode: portal.AccountModeRule, AccountRule: portal.DefaultAccountRule}
	got := s.buildUserTable(context.Background(), p, accountHint{Needed: true}, identity,
		buildVerification(identity), nil, map[string]any{})
	if got.Status != "skipped" || len(got.Fields) != 0 {
		t.Fatalf("验真未通过时不应生成用户信息表: %+v", got)
	}
}

func TestUserTableRuleMode(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{
		"valid": true, "username": "zhangsan", "realname": "张三",
		"org_code": "A01", "depart_ids": "A01-01, A01-02", "roles": []any{"viewer"},
	}
	p := portal.Portal{
		Name: "demo", Kind: "jeecg",
		AccountMode: portal.AccountModeRule, AccountRule: portal.DefaultAccountRule,
	}
	got := s.buildUserTable(context.Background(), p, accountHint{Needed: true, Scene: "portal-direct-page"},
		identity, buildVerification(identity), nil, map[string]any{})
	if got.Status != "ok" {
		t.Fatalf("规则档应生成成功: %+v", got)
	}
	f := got.Fields
	if f["username"] != "zhangsan" || f["display_name"] != "张三" || f["org_code"] != "A01" {
		t.Fatalf("用户信息表字段不符: %+v", f)
	}
	if f["source"] != "external-portal" || f["status"] != "active" || f["portal"] != "demo" {
		t.Fatalf("中性默认字段不符: %+v", f)
	}
	if f["account_scene"] != "portal-direct-page" {
		t.Fatalf("场景标注应透传给规则: %+v", f)
	}
	ids, ok := f["department_ids"].([]any)
	if !ok || len(ids) != 2 || ids[0] != "A01-01" || ids[1] != "A01-02" {
		t.Fatalf("部门字段整理不符: %+v", f["department_ids"])
	}
}

func TestUserTableMappedMode(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{"valid": true, "username": "lisi", "display_name": "李四", "org_code": "B02"}
	p := portal.Portal{
		Name: "demo", AccountMode: portal.AccountModeMapped,
		AccountMapping: `{"login_name":"username","shown":"display_name","org":"org_code","from":"固定值::external-portal","portal":"portal"}`,
	}
	got := s.buildUserTable(context.Background(), p, accountHint{Needed: true}, identity,
		buildVerification(identity), nil, map[string]any{})
	if got.Status != "ok" {
		t.Fatalf("对照表档应生成成功: %+v", got)
	}
	f := got.Fields
	if f["login_name"] != "lisi" || f["shown"] != "李四" || f["org"] != "B02" ||
		f["from"] != "external-portal" || f["portal"] != "demo" {
		t.Fatalf("字段对照表产出不符: %+v", f)
	}
}

func TestUserTableRuleFailureIsolated(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{"valid": true, "username": "admin"}
	p := portal.Portal{
		Name: "demo", AccountMode: portal.AccountModeRule,
		AccountRule: `function account(ctx) { return 42; }`,
	}
	got := s.buildUserTable(context.Background(), p, accountHint{Needed: true}, identity,
		buildVerification(identity), nil, map[string]any{})
	if got.Status != "failed" || got.Reason == "" || len(got.Fields) != 0 {
		t.Fatalf("规则产出非对象应判失败且不带字段: %+v", got)
	}
}

func TestUserTableRuleDropsCredentials(t *testing.T) {
	s := userTableTestServer()
	identity := map[string]any{"valid": true, "username": "admin"}
	p := portal.Portal{
		Name: "demo", AccountMode: portal.AccountModeRule,
		AccountRule: `function account(ctx) { return { username: 'u', token: 'abc', password: 'p' }; }`,
	}
	got := s.buildUserTable(context.Background(), p, accountHint{Needed: true}, identity,
		buildVerification(identity), nil, map[string]any{})
	if got.Status != "ok" {
		t.Fatalf("规则应执行成功: %+v", got)
	}
	if _, exists := got.Fields["token"]; exists {
		t.Fatalf("凭据类字段必须被丢弃: %+v", got.Fields)
	}
	if _, exists := got.Fields["password"]; exists {
		t.Fatalf("凭据类字段必须被丢弃: %+v", got.Fields)
	}
}

// 端到端：宿主带场景标注时聚合响应多出用户信息表；不带标注时老调用方行为不变。
func TestAggregateUserTableEndToEnd(t *testing.T) {
	setupAPIEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/i/aaa.bbb.ccc" {
			_, _ = w.Write([]byte(`{"success":true,"code":200,"result":{"userInfo":{"username":"zhangsan","realname":"张三","orgCode":"A01","departIds":"1,2","roles":["viewer"]}}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create, err := json.Marshal(map[string]any{
		"name": "demo", "display_name": "演示", "enabled": true, "kind": "jeecg",
		"base_url": upstream.URL, "introspect_path": "/i/{token}",
		"account_mode": portal.AccountModeRule, "account_rule": portal.DefaultAccountRule,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec := doJSON(t, handler, http.MethodPost, "/whotoken/v1/portals", string(create), nil); rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, handler, http.MethodGet, "/whotoken/v1/portals/demo/apis", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("初始化起始接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	const request = `"request":{"method":"GET","url":"/?portal=demo&jeecgtoken=aaa.bbb.ccc","path":"/","query":{"portal":"demo","jeecgtoken":"aaa.bbb.ccc"},"headers":{},"cookies":{}}`
	for _, tt := range []struct {
		name       string
		body       string
		wantStatus string
	}{
		{"带场景标注", `{` + request + `,"account":{"needed":true,"scene":"portal-direct-page"}}`, "ok"},
		{"不带场景标注", `{` + request + `}`, "skipped"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := doJSON(t, handler, http.MethodPost, "/whotoken/v1/aggregate", tt.body, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("聚合 status=%d: %s", rec.Code, rec.Body.String())
			}
			var out struct {
				Data struct {
					Identity  map[string]any `json:"identity"`
					UserTable struct {
						Status string         `json:"status"`
						Mode   string         `json:"mode"`
						Fields map[string]any `json:"fields"`
						Reason string         `json:"reason"`
					} `json:"user_table"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Data.Identity["valid"] != true {
				t.Fatalf("验真结果应始终正常: %+v", out.Data.Identity)
			}
			if out.Data.UserTable.Status != tt.wantStatus {
				t.Fatalf("用户信息表状态不符: %+v", out.Data.UserTable)
			}
			if tt.wantStatus == "ok" {
				if out.Data.UserTable.Fields["username"] != "zhangsan" ||
					out.Data.UserTable.Fields["display_name"] != "张三" {
					t.Fatalf("用户信息表字段不符: %+v", out.Data.UserTable.Fields)
				}
				if scene, ok := out.Data.UserTable.Fields["account_scene"].(string); !ok || scene != "portal-direct-page" {
					t.Fatalf("场景标注未透传: %+v", out.Data.UserTable.Fields)
				}
			} else if len(out.Data.UserTable.Fields) != 0 {
				t.Fatalf("跳过时不应有字段: %+v", out.Data.UserTable.Fields)
			}
		})
	}
}
