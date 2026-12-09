package portal

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "whotoken.db")
	t.Setenv(envDBKey, path)
	return path
}

func testedPtr(value bool) *bool { return &value }

func TestYAMLTestedDefaultAndOverride(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "portals.yaml", `portals:
  - name: default-tested
    enabled: true
    base_url: http://127.0.0.1:8080
    introspect_path: /x/{token}
  - name: explicit-untested
    enabled: true
    tested: false
    base_url: http://127.0.0.1:8081
    introspect_path: /x/{token}
`)
	t.Setenv(envConfigKey, dir)
	setTestDB(t)

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	byName := make(map[string]Portal, len(all))
	for _, p := range all {
		byName[p.Name] = p
	}
	if !byName["default-tested"].Tested {
		t.Fatalf("未配置 tested 的 YAML 实例应默认已联调: %+v", byName["default-tested"])
	}
	if byName["explicit-untested"].Tested {
		t.Fatalf("显式 tested: false 的 YAML 实例应保持未联调: %+v", byName["explicit-untested"])
	}
}

func TestPortalTestedPersistedInSQLite(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	created, err := CreatePortal(PortalInput{
		Name:           "demo",
		Enabled:        true,
		Tested:         testedPtr(false),
		Kind:           KindJeecg,
		BaseURL:        "http://127.0.0.1:8080",
		IntrospectPath: "/x/{token}",
	})
	if err != nil {
		t.Fatalf("CreatePortal: %v", err)
	}
	if created.Tested {
		t.Fatalf("创建后 tested 应为 false: %+v", created)
	}
	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(all) != 1 || all[0].Tested {
		t.Fatalf("未联调状态应写入 SQLite: %+v", all)
	}

	updated, err := UpdatePortal("demo", PortalInput{
		Name:           "demo",
		Enabled:        true,
		Tested:         testedPtr(true),
		Kind:           KindJeecg,
		BaseURL:        "http://127.0.0.1:8081",
		IntrospectPath: "/x/{token}",
	})
	if err != nil {
		t.Fatalf("UpdatePortal: %v", err)
	}
	if !updated.Tested {
		t.Fatalf("更新后 tested 应为 true: %+v", updated)
	}
	all, err = LoadAll()
	if err != nil {
		t.Fatalf("LoadAll after update: %v", err)
	}
	if len(all) != 1 || !all[0].Tested {
		t.Fatalf("已联调状态应写回 SQLite: %+v", all)
	}
}

func TestPortalTestedMigrationDefaultsTrue(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	path := setTestDB(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	oldSchema := `CREATE TABLE portals (
		name TEXT PRIMARY KEY,
		display_name TEXT NOT NULL DEFAULT '',
		category TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'jeecg',
		base_url TEXT NOT NULL DEFAULT '',
		introspect_path TEXT NOT NULL DEFAULT '',
		token_sources TEXT NOT NULL DEFAULT '["query:jeecgtoken"]',
		third_type TEXT NOT NULL DEFAULT '',
		tenant_id TEXT NOT NULL DEFAULT '',
		timeout_ms INTEGER NOT NULL DEFAULT 5000,
		enabled INTEGER NOT NULL DEFAULT 1,
		extra_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL
	)`
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO portals (name, base_url, introspect_path, updated_at)
		VALUES ('legacy', 'http://127.0.0.1:8080', '/x/{token}', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("迁移后 LoadAll: %v", err)
	}
	if len(all) != 1 || !all[0].Tested {
		t.Fatalf("旧库实例应默认已联调: %+v", all)
	}
}

func TestLoadEnabledDropIn(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "a.yaml", `portals:
  - name: p1
    enabled: true
    base_url: http://127.0.0.1:8080/ctx
    introspect_path: /sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}
  - name: off
    enabled: false
    base_url: http://127.0.0.1:9999
    introspect_path: /x/{token}
`)
	writeConfig(t, dir, "b.yaml", `portals:
  - name: p2
    enabled: true
    base_url: https://portal.example.com/
    introspect_path: /introspect/{token}
    kind: ruoyi
`)
	t.Setenv(envConfigKey, dir)
	setTestDB(t)
	got, err := LoadEnabled()
	if err != nil {
		t.Fatalf("LoadEnabled: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("期望 2 个启用门户, 实得 %d", len(got))
	}
	p1 := got["p1"]
	if p1.TimeoutMS != 5000 || p1.TenantID != "0" || p1.ThirdType != "dataportal" || p1.Kind != KindJeecg {
		t.Fatalf("缺省值未生效: %+v", p1)
	}
	if p1.Source != SourceYAML {
		t.Fatalf("YAML 来源标记错误: %q", p1.Source)
	}
	if p1.Category != "jeecgboot" {
		t.Fatalf("jeecg 默认分类应为 jeecgboot: %q", p1.Category)
	}
	if got["p2"].BaseURL != "https://portal.example.com" || got["p2"].IntrospectPath != "/introspect/{token}" {
		t.Fatalf("ruoyi 默认值/base_url 归一失败: %+v", got["p2"])
	}
	if got["p2"].Category != "ruoyi" {
		t.Fatalf("ruoyi 默认分类应为 ruoyi: %q", got["p2"].Category)
	}
}

func TestYAMLDuplicateNamesKeepLast(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "example.yaml", `portals:
  - name: jeecg-3.8.3-dataportal
    enabled: false
    base_url: http://127.0.0.1:8080/jeecg-boot
    introspect_path: /demo/{token}
`)
	writeConfig(t, dir, "z.local.yaml", `portals:
  - name: jeecg-3.8.3-dataportal
    display_name: 本地启用实例
    category: jeecgboot
    enabled: true
    kind: jeecg
    base_url: http://127.0.0.1:8080/jeecg-boot
    introspect_path: /local/{token}
`)
	t.Setenv(envConfigKey, dir)
	setTestDB(t)

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("同名 YAML 应只保留 1 条, 实得 %d: %+v", len(all), all)
	}
	if !all[0].Enabled || all[0].IntrospectPath != "/local/{token}" || all[0].Source != SourceYAML {
		t.Fatalf("后加载的 YAML 应覆盖前加载的同名配置: %+v", all[0])
	}
}

func TestLoadEnabledRejectsBadConfig(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "bad.yaml", `portals:
  - name: bad
    enabled: true
    base_url: ftp://x
    introspect_path: /no-placeholder
`)
	t.Setenv(envConfigKey, dir)
	setTestDB(t)
	if _, err := LoadEnabled(); err == nil {
		t.Fatal("非法配置应报错")
	}
}

func TestSQLiteOverridesYAMLWithSource(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir, "base.yaml", `portals:
  - name: jeecgboot
    enabled: true
    base_url: http://yaml.local
    introspect_path: /yaml/{token}
`)
	t.Setenv(envConfigKey, dir)
	setTestDB(t)

	_, err := CreatePortal(PortalInput{
		Name:           "jeecgboot",
		Category:       "jeecgboot",
		Enabled:        true,
		Kind:           KindJeecg,
		BaseURL:        "http://sqlite.local",
		IntrospectPath: "/sqlite/{token}",
	})
	if err != nil {
		t.Fatalf("CreatePortal: %v", err)
	}

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(all) != 1 {
		t.Fatalf("同名配置合并后应只有 1 条, 实得 %d", len(all))
	}
	if all[0].Source != SourceSQLite || all[0].BaseURL != "http://sqlite.local" {
		t.Fatalf("SQLite 应覆盖 YAML 并标记来源: %+v", all[0])
	}
}

func TestPortalCRUD(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	created, err := CreatePortal(PortalInput{
		Name:           "ruoyi-3.9.2-getinfo",
		DisplayName:    "本地若依",
		Category:       "ruoyi",
		Enabled:        true,
		Kind:           KindRuoYi,
		BaseURL:        "http://127.0.0.1:8082",
		IntrospectPath: "/getInfo",
		TimeoutMS:      3000,
		ExtraJSON:      `{"note":"demo"}`,
	})
	if err != nil {
		t.Fatalf("CreatePortal: %v", err)
	}
	if created.Source != SourceSQLite || created.TimeoutMS != 3000 || created.Category != "ruoyi" {
		t.Fatalf("创建结果不符: %+v", created)
	}

	updated, err := UpdatePortal("ruoyi-3.9.2-getinfo", PortalInput{
		Name:           "ruoyi-3.9.2-getinfo",
		DisplayName:    "本地若依改",
		Category:       "ruoyi",
		Enabled:        false,
		Kind:           KindRuoYi,
		BaseURL:        "http://127.0.0.1:8083",
		IntrospectPath: "/getInfo",
		TimeoutMS:      4000,
	})
	if err != nil {
		t.Fatalf("UpdatePortal: %v", err)
	}
	if updated.DisplayName != "本地若依改" || updated.Enabled || updated.TimeoutMS != 4000 {
		t.Fatalf("更新结果不符: %+v", updated)
	}

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(all) != 1 || all[0].BaseURL != "http://127.0.0.1:8083" || all[0].Category != "ruoyi" || all[0].ExtraJSON != "{}" {
		t.Fatalf("更新持久化不符: %+v", all)
	}

	if err := DeletePortal("ruoyi-3.9.2-getinfo"); err != nil {
		t.Fatalf("DeletePortal: %v", err)
	}
	all, err = LoadAll()
	if err != nil {
		t.Fatalf("LoadAll after delete: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("删除后应为空, 实得 %+v", all)
	}
}

const okBody = `{"success":true,"code":200,"message":"ok","result":{"userInfo":{"username":"admin","realname":"管理员","orgCode":"A01","departIds":"d1,d2","roles":["admin"]}}}`

func TestJeecgIntrospect(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(okBody))
	}))
	defer srv.Close()
	p := Portal{Kind: KindJeecg, BaseURL: srv.URL, IntrospectPath: "/i/{token}/{thirdType}/{tenantId}", ThirdType: "dataportal", TenantID: "0", TimeoutMS: 2000}
	id, err := Introspect(context.Background(), p, "aaa.bbb.ccc")
	if err != nil {
		t.Fatalf("Introspect: %v", err)
	}
	if !id.Valid || id.Username != "admin" || id.OrgCode != "A01" || id.DepartIDs != "d1,d2" || len(id.Roles) != 1 {
		t.Fatalf("归一身份不符: %+v", id)
	}
	if gotPath != "/i/aaa.bbb.ccc/dataportal/0" {
		t.Fatalf("占位符替换错误: %s", gotPath)
	}
}

func TestIntrospectDeniedAndMalformed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"success":false,"code":401,"message":"token验证失败"}`))
	}))
	defer srv.Close()
	p := Portal{Kind: KindJeecg, BaseURL: srv.URL, IntrospectPath: "/i/{token}", TimeoutMS: 2000}
	id, err := Introspect(context.Background(), p, "aaa.bbb.ccc")
	if err != nil || id.Valid || id.Reason != "token验证失败" {
		t.Fatalf("401 结论归一错误: %+v %v", id, err)
	}
	if id, err := Introspect(context.Background(), p, "not-a-jwt"); err != nil || id.Valid {
		t.Fatalf("畸形令牌应判无效: %+v %v", id, err)
	}
}

func TestRuoYiIntrospect(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","user":{"userName":"ruoyi","nickName":"若依","dept":{"deptId":103,"deptName":"研发部门"}},"roles":["admin"]}`))
	}))
	defer srv.Close()
	p := Portal{Kind: KindRuoYi, BaseURL: srv.URL, TimeoutMS: 2000}
	id, err := Introspect(context.Background(), p, "aaa.bbb.ccc")
	if err != nil || !id.Valid || id.Username != "ruoyi" || id.OrgCode != "103" {
		t.Fatalf("ruoyi 归一身份不符: %+v %v", id, err)
	}
	if gotAuth != "Bearer aaa.bbb.ccc" {
		t.Fatalf("ruoyi 应走 Bearer 头: %q", gotAuth)
	}
}

func TestAPIStarterAndCRUD(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	p := Portal{
		Name: "jeecg-3.8.3-dataportal", Kind: KindJeecg,
		BaseURL: "http://127.0.0.1:8080/jeecg-boot", IntrospectPath: "/i/{token}", Enabled: true,
	}
	if err := EnsureStarterAPI(p); err != nil {
		t.Fatalf("EnsureStarterAPI: %v", err)
	}
	if err := EnsureStarterAPI(p); err != nil {
		t.Fatalf("重复 EnsureStarterAPI: %v", err)
	}
	apis, err := ListAPIs(p.Name)
	if err != nil {
		t.Fatalf("ListAPIs: %v", err)
	}
	if len(apis) != 1 || apis[0].Name != "introspect" || apis[0].Path != "/i/{token}" {
		t.Fatalf("起始接口应只生成一条: %+v", apis)
	}
	if len(apis[0].Targets) == 0 || apis[0].Targets[0] != "valid" {
		t.Fatalf("起始接口应带默认 targets: %+v", apis[0].Targets)
	}

	created, err := CreateAPI(p.Name, APIInput{
		Name: "identity", DisplayName: "身份信息", Purpose: "身份", Targets: []string{"Username", "roles", "username"},
		Method: "post", Path: "/sys/user/info", HeadersJSON: `{"X-Token":"{token}"}`, Enabled: true, SortOrder: 2,
	})
	if err != nil {
		t.Fatalf("CreateAPI: %v", err)
	}
	if created.Method != http.MethodPost || created.HeadersJSON != `{"X-Token":"{token}"}` {
		t.Fatalf("创建结果不符: %+v", created)
	}
	if len(created.Targets) != 2 || created.Targets[0] != "username" || created.Targets[1] != "roles" {
		t.Fatalf("targets 未归一化去重: %+v", created.Targets)
	}

	updated, err := UpdateAPI(p.Name, "identity", APIInput{
		DisplayName: "身份信息改", Purpose: "身份", Targets: []string{"realname"}, Method: http.MethodPut,
		Path: "/sys/user/info/v2", Enabled: false, SortOrder: 3,
	})
	if err != nil {
		t.Fatalf("UpdateAPI: %v", err)
	}
	if updated.Method != http.MethodPut || updated.Enabled || updated.SortOrder != 3 {
		t.Fatalf("更新结果不符: %+v", updated)
	}
	if len(updated.Targets) != 1 || updated.Targets[0] != "realname" {
		t.Fatalf("targets 更新未持久化: %+v", updated.Targets)
	}
	if got, err := GetAPI(p.Name, "identity"); err != nil || got.DisplayName != "身份信息改" {
		t.Fatalf("更新未持久化: %+v %v", got, err)
	}

	if err := DeleteAPI(p.Name, "identity"); err != nil {
		t.Fatalf("DeleteAPI: %v", err)
	}
	if err := DeleteAPI(p.Name, "introspect"); err != nil {
		t.Fatalf("DeleteAPI introspect: %v", err)
	}
	if err := EnsureStarterAPI(p); err != nil {
		t.Fatalf("删光后 EnsureStarterAPI: %v", err)
	}
	apis, err = ListAPIs(p.Name)
	if err != nil || len(apis) != 0 {
		t.Fatalf("删除后不应自动重建起始接口: %+v %v", apis, err)
	}
}

func TestAPIValidation(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	for _, bad := range []APIInput{
		{Name: "坏标识", Method: http.MethodGet, Path: "/x"},
		{Name: "ok", Method: http.MethodGet, Path: "http://evil.example/x"},
		{Name: "ok", Method: "TRACE", Path: "/x"},
		{Name: "ok", Method: http.MethodGet, Path: "/x", HeadersJSON: `{"X":1}`},
		{Name: "ok", Method: http.MethodGet, Path: "/x", Targets: []string{"Bad Target"}},
		{Name: "ok", Method: http.MethodGet, Path: "/x", Targets: []string{"apis"}},
	} {
		if _, err := CreateAPI("demo", bad); err == nil {
			t.Fatalf("非法接口应被拒绝: %+v", bad)
		}
	}
}

func TestInvokeAPIMasksToken(t *testing.T) {
	var gotPath, gotTokenHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTokenHeader = r.Header.Get("X-Token")
		// 上游故意把令牌回显在响应头里，验证返回给调试台前也会被抹掉。
		w.Header().Set("X-Echo-Token", "Bearer aaa.bbb.ccc")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	p := Portal{Name: "demo", Kind: KindJeecg, BaseURL: srv.URL, ThirdType: "dataportal", TenantID: "0", TimeoutMS: 2000}
	a := PortalAPI{
		Name: "verify", Method: http.MethodGet,
		Path: "/i/{token}/{thirdType}/{tenantId}", HeadersJSON: `{"X-Token":"{token}"}`,
	}
	result, err := InvokeAPI(context.Background(), p, a, "aaa.bbb.ccc")
	if err != nil {
		t.Fatalf("InvokeAPI: %v", err)
	}
	if gotPath != "/i/aaa.bbb.ccc/dataportal/0" || gotTokenHeader != "aaa.bbb.ccc" {
		t.Fatalf("占位符替换不符: path=%q header=%q", gotPath, gotTokenHeader)
	}
	if result.Status != http.StatusOK || result.Body != `{"ok":true}` {
		t.Fatalf("调试结果不符: %+v", result)
	}
	if !strings.Contains(result.RequestPreview, "<JWT>") || strings.Contains(result.RequestPreview, "aaa.bbb.ccc") {
		t.Fatalf("请求预览必须给令牌打码: %q", result.RequestPreview)
	}

	// 调试台四个 tab 依赖的结构化字段：请求信息、请求头、返回头都得是打码后的内容。
	if result.RequestMethod != http.MethodGet {
		t.Fatalf("请求方法不符: %q", result.RequestMethod)
	}
	if !strings.Contains(result.RequestURL, "<JWT>") || strings.Contains(result.RequestURL, "aaa.bbb.ccc") {
		t.Fatalf("请求地址必须打码: %q", result.RequestURL)
	}
	if result.RequestHeaders["X-Token"] != "<JWT>" {
		t.Fatalf("请求头必须打码: %+v", result.RequestHeaders)
	}
	if result.ResponseHeaders["X-Echo-Token"] != "Bearer <JWT>" {
		t.Fatalf("响应头里的令牌必须打码: %+v", result.ResponseHeaders)
	}
	snapshot := result.RequestURL + result.RequestBody + result.RequestPreview
	for key, value := range result.RequestHeaders {
		snapshot += key + value
	}
	for key, value := range result.ResponseHeaders {
		snapshot += key + value
	}
	if strings.Contains(snapshot, "aaa.bbb.ccc") {
		t.Fatalf("结构化请求/响应信息泄漏了令牌: %q", snapshot)
	}
	if _, err := InvokeAPI(context.Background(), p, PortalAPI{Method: http.MethodGet, Path: "http://evil.example/{token}"}, "aaa.bbb.ccc"); err == nil {
		t.Fatal("绝对地址接口应被拒绝")
	}
}

// 上游不可达时也要把「请求信息 / 请求头」带回来，失败的接口在调试台不能是黑箱。
func TestInvokeAPIReturnsRequestInfoOnUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	p := Portal{Name: "demo", BaseURL: srv.URL, TimeoutMS: 1000}
	srv.Close()

	a := PortalAPI{Method: http.MethodGet, Path: "/i/{token}", HeadersJSON: `{"X-Token":"{token}"}`}
	result, err := InvokeAPI(context.Background(), p, a, "aaa.bbb.ccc")
	if err == nil {
		t.Fatal("上游不可达时应返回错误")
	}
	if result.RequestMethod != http.MethodGet || !strings.Contains(result.RequestURL, "<JWT>") {
		t.Fatalf("错误路径应带回打码后的请求地址: %+v", result)
	}
	if result.RequestHeaders["X-Token"] != "<JWT>" || !strings.Contains(result.RequestPreview, "<JWT>") {
		t.Fatalf("错误路径应带回打码后的请求头与预览: %+v", result)
	}
	if result.ResponseHeaders == nil {
		t.Fatal("响应头字段应是对象，不能是 null")
	}
	if strings.Contains(result.RequestURL+result.RequestPreview+err.Error(), "aaa.bbb.ccc") {
		t.Fatalf("错误信息泄漏令牌: %+v / %v", result, err)
	}
}

// 魔改门户会改名/改路径：实例改名必须连同接口登记与起始接口标记一起迁移。
func TestRenamePortalAndAPI(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)

	base := PortalInput{
		DisplayName: "本地 Jeecg", Category: "jeecgboot", Enabled: true, Kind: KindJeecg,
		BaseURL:        "http://127.0.0.1:8080/jeecg-boot",
		IntrospectPath: "/sys/thirdLogin/getLoginUser/{token}/{thirdType}/{tenantId}",
		TimeoutMS:      5000,
	}
	first := base
	first.Name = "jeecg-3.8.3-sb2"
	if _, err := CreatePortal(first); err != nil {
		t.Fatalf("CreatePortal: %v", err)
	}
	second := base
	second.Name = "jeecg-3.8.3-sb2-copy"
	if _, err := CreatePortal(second); err != nil {
		t.Fatalf("CreatePortal 第二个实例: %v", err)
	}
	if err := EnsureStarterAPI(Portal{Name: first.Name, Kind: KindJeecg, IntrospectPath: first.IntrospectPath, Enabled: true}); err != nil {
		t.Fatalf("EnsureStarterAPI: %v", err)
	}
	if _, err := CreateAPI(first.Name, APIInput{Name: "identity", Method: http.MethodGet, Path: "/sys/user/info", Enabled: true}); err != nil {
		t.Fatalf("CreateAPI: %v", err)
	}

	conflict := base
	conflict.Name = second.Name
	if _, err := UpdatePortal(first.Name, conflict); err == nil {
		t.Fatal("改名到已有实例名应被拒绝")
	}

	renamed := base
	renamed.Name = "jeecg-3.8.3-sb2-magic"
	if _, err := UpdatePortal(first.Name, renamed); err != nil {
		t.Fatalf("UpdatePortal 改名: %v", err)
	}
	all, err := LoadAll()
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("改名后应仍是 2 个实例: %+v", all)
	}
	names := map[string]bool{}
	for _, p := range all {
		names[p.Name] = true
	}
	if names[first.Name] || !names[renamed.Name] || !names[second.Name] {
		t.Fatalf("实例名未正确迁移: %+v", names)
	}
	apis, err := ListAPIs(renamed.Name)
	if err != nil || len(apis) != 2 {
		t.Fatalf("改名后接口应随实例迁移: %+v %v", apis, err)
	}
	old, err := ListAPIs(first.Name)
	if err != nil || len(old) != 0 {
		t.Fatalf("旧实例名下不应残留接口: %+v %v", old, err)
	}
	db, err := openDB()
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	var marker string
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "starter_api:"+renamed.Name).Scan(&marker); err != nil {
		t.Fatalf("起始接口标记未迁移: %v", err)
	}
	_ = db.Close()

	if _, err := UpdateAPI(renamed.Name, "identity", APIInput{
		Name: "profile", Method: http.MethodGet, Path: "/sys/user/profile", Enabled: true,
	}); err != nil {
		t.Fatalf("UpdateAPI 改名: %v", err)
	}
	if _, err := GetAPI(renamed.Name, "identity"); !errors.Is(err, ErrAPINotFound) {
		t.Fatalf("旧接口标识应已不存在: %v", err)
	}
	profile, err := GetAPI(renamed.Name, "profile")
	if err != nil || profile.Path != "/sys/user/profile" {
		t.Fatalf("新接口标识未生效: %+v %v", profile, err)
	}
	if _, err := UpdateAPI(renamed.Name, "profile", APIInput{
		Name: "introspect", Method: http.MethodGet, Path: "/x", Enabled: true,
	}); err == nil {
		t.Fatal("接口改名到已有标识应被拒绝")
	}
}

func TestResolveRequestTokenSources(t *testing.T) {
	p := Portal{
		Name: "demo", Kind: KindJeecg, BaseURL: "http://127.0.0.1:8080",
		IntrospectPath: "/i/{token}", Enabled: true,
	}
	if err := normalize(&p); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(p.TokenSources) != 1 || p.TokenSources[0] != "query:jeecgtoken" {
		t.Fatalf("默认 token_sources 不符: %+v", p.TokenSources)
	}
	portals := map[string]Portal{"demo": p}

	req := RequestSnapshot{
		Query:   map[string]string{"portal": "demo", "jeecgtoken": "aaa.bbb.ccc"},
		Headers: map[string]string{"X-Access-Token": "header-token"},
	}
	res, err := ResolveRequest(portals, req)
	if err != nil || res.Token != "aaa.bbb.ccc" || res.TokenSource != "query:jeecgtoken" {
		t.Fatalf("query 解析不符: %+v %v", res, err)
	}
	if len(res.StripQuery) != 2 || res.StripQuery[0] != "portal" || res.StripQuery[1] != "jeecgtoken" {
		t.Fatalf("strip_query 不符: %+v", res.StripQuery)
	}

	p.TokenSources = []string{" header:X-Access-Token ", "query:jeecgtoken"}
	portals["demo"] = p
	res, err = ResolveRequest(portals, req)
	if err != nil || res.Token != "header-token" || res.TokenSource != "header:x-access-token" {
		t.Fatalf("header 优先解析不符: %+v %v", res, err)
	}

	p.TokenSources = []string{"cookie:jeecgtoken"}
	portals["demo"] = p
	req.Cookies = map[string]string{"jeecgtoken": "cookie-token"}
	res, err = ResolveRequest(portals, req)
	if err != nil || res.Token != "cookie-token" {
		t.Fatalf("cookie 解析不符: %+v %v", res, err)
	}

	if _, err := ResolveRequest(portals, RequestSnapshot{Query: map[string]string{"jeecgtoken": "x"}}); !errors.Is(err, ErrPortalParamMissing) {
		t.Fatalf("缺少 portal 应返回 ErrPortalParamMissing: %v", err)
	}
	if _, err := ResolveRequest(portals, RequestSnapshot{Query: map[string]string{"portal": "demo"}}); !errors.Is(err, ErrTokenMissing) {
		t.Fatalf("缺少令牌应返回 ErrTokenMissing: %v", err)
	}
	if _, err := normalizeTokenSources([]string{"body:token"}); err == nil {
		t.Fatal("非法 token_source 应被拒绝")
	}
}

// 旧库没有两段脚本字段：启动时应补列并回填默认脚本，接口仍可读取。
func TestScriptColumnsMigration(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	path := setTestDB(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	oldSchema := `CREATE TABLE portal_apis (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		portal_name TEXT NOT NULL, name TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '',
		purpose TEXT NOT NULL DEFAULT '', targets TEXT NOT NULL DEFAULT '[]',
		method TEXT NOT NULL DEFAULT 'GET', path TEXT NOT NULL DEFAULT '',
		headers_json TEXT NOT NULL DEFAULT '{}', body_template TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1,
		sort_order INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL,
		UNIQUE(portal_name, name)
	)`
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO portal_apis
		(portal_name, name, method, path, headers_json, updated_at)
		VALUES ('demo', 'introspect', 'GET', '/i/{token}', '{}', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	migrated, err := openDB()
	if err != nil {
		t.Fatalf("迁移后打开数据库失败: %v", err)
	}
	_ = migrated.Close()

	apis, err := ListAPIs("demo")
	if err != nil {
		t.Fatalf("迁移后读取接口失败: %v", err)
	}
	if len(apis) != 1 || apis[0].RequestScript == "" || apis[0].ResponseScript == "" {
		t.Fatalf("旧接口应补上两段默认脚本: %+v", apis)
	}
	if !strings.Contains(apis[0].RequestScript, "function build") || !strings.Contains(apis[0].ResponseScript, "function handle") {
		t.Fatalf("回填脚本内容不符: %+v", apis[0])
	}
}

// 老库没有账号对接字段时，启动应自动加列并保持「不生成用户信息表」的默认行为。
func TestAccountColumnsMigration(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	path := setTestDB(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	oldSchema := `CREATE TABLE portals (
		name TEXT PRIMARY KEY,
		display_name TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'jeecg',
		base_url TEXT NOT NULL DEFAULT '',
		introspect_path TEXT NOT NULL DEFAULT '',
		third_type TEXT NOT NULL DEFAULT '',
		tenant_id TEXT NOT NULL DEFAULT '',
		timeout_ms INTEGER NOT NULL DEFAULT 5000,
		enabled INTEGER NOT NULL DEFAULT 1,
		extra_json TEXT NOT NULL DEFAULT '{}',
		updated_at TEXT NOT NULL
	)`
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO portals (name, base_url, introspect_path, updated_at)
		VALUES ('demo', 'http://127.0.0.1:8080', '/i/{token}', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	migrated, err := openDB()
	if err != nil {
		t.Fatalf("迁移后打开数据库失败: %v", err)
	}
	_ = migrated.Close()

	var mode, rule, mapping string
	if err := db.QueryRow(`SELECT account_mode, account_rule, account_mapping FROM portals WHERE name = 'demo'`).
		Scan(&mode, &rule, &mapping); err != nil {
		t.Fatalf("迁移后读取账号对接字段失败: %v", err)
	}
	if mode != AccountModeNone || rule != "" || mapping != "{}" {
		t.Fatalf("迁移默认值不符: mode=%q rule=%q mapping=%q", mode, rule, mapping)
	}

	all, err := LoadAll()
	if err != nil {
		t.Fatalf("迁移后读取实例失败: %v", err)
	}
	if len(all) != 1 || all[0].AccountMode != AccountModeNone {
		t.Fatalf("迁移后实例应保持默认不生成用户信息表: %+v", all)
	}
}

func TestAccountModeValidation(t *testing.T) {
	t.Setenv(envConfigKey, t.TempDir())
	setTestDB(t)
	input := PortalInput{
		Name: "demo", BaseURL: "http://127.0.0.1:8080", IntrospectPath: "/i/{token}", Enabled: true,
		AccountMode: "unknown", AccountRule: DefaultAccountRule,
	}
	if _, err := CreatePortal(input); err == nil {
		t.Fatal("非法账号对接方式应被拒绝")
	}
	input.AccountMode = AccountModeRule
	input.AccountMapping = "not-json"
	if _, err := CreatePortal(input); err == nil {
		t.Fatal("非 JSON 对象的字段对照表应被拒绝")
	}
	input.AccountMapping = DefaultAccountMapping
	created, err := CreatePortal(input)
	if err != nil {
		t.Fatalf("合法配置应保存成功: %v", err)
	}
	if created.AccountMode != AccountModeRule || created.AccountRule != DefaultAccountRule {
		t.Fatalf("保存后的字段不符: %+v", created)
	}
}
