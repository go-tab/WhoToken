package portal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
