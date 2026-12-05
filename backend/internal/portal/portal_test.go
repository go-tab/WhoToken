package portal

import (
	"context"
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

	created, err := CreateAPI(p.Name, APIInput{
		Name: "identity", DisplayName: "身份信息", Purpose: "身份", Method: "post",
		Path: "/sys/user/info", HeadersJSON: `{"X-Token":"{token}"}`, Enabled: true, SortOrder: 2,
	})
	if err != nil {
		t.Fatalf("CreateAPI: %v", err)
	}
	if created.Method != http.MethodPost || created.HeadersJSON != `{"X-Token":"{token}"}` {
		t.Fatalf("创建结果不符: %+v", created)
	}

	updated, err := UpdateAPI(p.Name, "identity", APIInput{
		DisplayName: "身份信息改", Purpose: "身份", Method: http.MethodPut,
		Path: "/sys/user/info/v2", Enabled: false, SortOrder: 3,
	})
	if err != nil {
		t.Fatalf("UpdateAPI: %v", err)
	}
	if updated.Method != http.MethodPut || updated.Enabled || updated.SortOrder != 3 {
		t.Fatalf("更新结果不符: %+v", updated)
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
	if _, err := InvokeAPI(context.Background(), p, PortalAPI{Method: http.MethodGet, Path: "http://evil.example/{token}"}, "aaa.bbb.ccc"); err == nil {
		t.Fatal("绝对地址接口应被拒绝")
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
