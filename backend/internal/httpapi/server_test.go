package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-tab/whotoken/backend/internal/auth"
	"github.com/go-tab/whotoken/backend/internal/logging"
	"github.com/go-tab/whotoken/backend/internal/portal"
)

func setupAPIEnv(t *testing.T) {
	t.Helper()
	t.Setenv("WHOTOKEN_CONFIG", t.TempDir())
	t.Setenv("WHOTOKEN_DB", filepath.Join(t.TempDir(), "whotoken.db"))
}

// withAdminCookie 用默认管理员登录，给测试请求补上会话 cookie。
func withAdminCookie(t *testing.T, handler http.Handler) http.Handler {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/auth/login", strings.NewReader(`{"username":"admin","password":"admin9986"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("默认管理员登录失败: status=%d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("登录响应缺少会话 cookie")
	}
	cookie := cookies[0]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(cookie)
		handler.ServeHTTP(w, r)
	})
}

func TestNewServesWebDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>whotoken web</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	handler := withAdminCookie(t, New(nil, dir))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /whotoken/ status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); body != "<h1>whotoken web</h1>" {
		t.Fatalf("GET /whotoken/ body = %q", body)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("GET / status = %d, want 302", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/whotoken/" {
		t.Fatalf("GET / Location = %q, want /whotoken/", got)
	}

	// 实例配置 / 接口配置 / 调试台三个独立页面都要回退到单页入口。
	for _, path := range []string{
		"/whotoken/portals/jeecg-3.8.3-dataportal",
		"/whotoken/portals/jeecg-3.8.3-dataportal/instance",
		"/whotoken/portals/jeecg-3.8.3-dataportal/apis",
		"/whotoken/portals/jeecg-3.8.3-dataportal/debug",
	} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "<h1>whotoken web</h1>" {
			t.Fatalf("详情子路由 %s 应回退到 index.html: status=%d body=%q", path, rec.Code, rec.Body.String())
		}
	}
}

func writeTestWebDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>whotoken web</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

type sessionEnvelope struct {
	Code int `json:"code"`
	Data struct {
		Authenticated    bool   `json:"authenticated"`
		Username         string `json:"username"`
		WebLoginRequired bool   `json:"web_login_required"`
	} `json:"data"`
}

func sessionCookieFrom(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == auth.SessionCookie {
			return cookie
		}
	}
	return nil
}

// 两种模式下服务端行为一致：未登录访问 Web 都跳登录页，绝不静默种 cookie。
// 差异只体现在 session 的 web_login_required：前端据此决定是否预填并自动提交。
func TestWebAlwaysRedirectsToLoginPageWhenUnauthenticated(t *testing.T) {
	for _, mode := range []string{"0", "1"} {
		t.Run("mode="+mode, func(t *testing.T) {
			setupAPIEnv(t)
			t.Setenv("WHOTOKEN_WEB_LOGIN_REQUIRED", mode)
			handler := New(nil, writeTestWebDir(t))

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/", nil))
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/whotoken/login" {
				t.Fatalf("未登录首页应跳登录页: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
			}
			if sessionCookieFrom(t, rec) != nil {
				t.Fatal("服务端不应静默建立会话")
			}

			loginPage := httptest.NewRecorder()
			handler.ServeHTTP(loginPage, httptest.NewRequest(http.MethodGet, "/whotoken/login", nil))
			if loginPage.Code != http.StatusOK || !strings.Contains(loginPage.Body.String(), "whotoken web") {
				t.Fatalf("登录页应免登录可达: status=%d body=%q", loginPage.Code, loginPage.Body.String())
			}

			sessionRec := httptest.NewRecorder()
			handler.ServeHTTP(sessionRec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/auth/session", nil))
			var envelope sessionEnvelope
			if err := json.Unmarshal(sessionRec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("解析 session 失败: %v, body=%s", err, sessionRec.Body.String())
			}
			if envelope.Data.Authenticated {
				t.Fatalf("未登录时 session 不应为 authenticated: %+v", envelope)
			}
			if want := mode == "1"; envelope.Data.WebLoginRequired != want {
				t.Fatalf("web_login_required=%v, want %v: %+v", envelope.Data.WebLoginRequired, want, envelope)
			}
		})
	}
}

// 裸 API 不因自动登录开关关闭而放行。
func TestWebLoginSwitchDoesNotOpenAPIs(t *testing.T) {
	setupAPIEnv(t)
	t.Setenv("WHOTOKEN_WEB_LOGIN_REQUIRED", "0")
	handler := New(nil, writeTestWebDir(t))

	api := httptest.NewRecorder()
	handler.ServeHTTP(api, httptest.NewRequest(http.MethodGet, "/whotoken/v1/users", nil))
	if api.Code != http.StatusUnauthorized {
		t.Fatalf("裸 API 调用应仍返回 401, got %d: %s", api.Code, api.Body.String())
	}
}

// 默认账户改密后自动提交会失败，但用户可以手工接管；登录成功仍报告当前模式。
func TestDefaultAdminPasswordChangeCanBeTakenOverManually(t *testing.T) {
	setupAPIEnv(t)
	t.Setenv("WHOTOKEN_WEB_LOGIN_REQUIRED", "0")
	if _, err := auth.UpdateUser(auth.DefaultAdminUsername, auth.UpdateInput{Password: "changed9986"}); err != nil {
		t.Fatalf("修改默认管理员密码: %v", err)
	}
	handler := New(nil, writeTestWebDir(t))

	bad := doJSON(t, handler, http.MethodPost, "/whotoken/v1/auth/login", `{"username":"admin","password":"admin9986"}`, nil)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("旧密码应登录失败: status=%d body=%s", bad.Code, bad.Body.String())
	}

	good := doJSON(t, handler, http.MethodPost, "/whotoken/v1/auth/login", `{"username":"admin","password":"changed9986"}`, nil)
	if good.Code != http.StatusOK {
		t.Fatalf("新密码应登录成功: status=%d body=%s", good.Code, good.Body.String())
	}
	cookie := sessionCookieFrom(t, good)
	if cookie == nil {
		t.Fatal("登录成功响应缺少会话 cookie")
	}

	sessionRec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/whotoken/v1/auth/session", nil)
	req.AddCookie(cookie)
	handler.ServeHTTP(sessionRec, req)
	var envelope sessionEnvelope
	if err := json.Unmarshal(sessionRec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析 session 失败: %v", err)
	}
	if !envelope.Data.Authenticated || envelope.Data.WebLoginRequired {
		t.Fatalf("手工接管后应登录成功且仍为自动模式: %+v", envelope)
	}
}

func TestPortalAPIsEndpoints(t *testing.T) {
	setupAPIEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","category":"jeecgboot","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/x/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("接口清单 status=%d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Data struct {
			Portal     map[string]any   `json:"portal"`
			TokenParam string           `json:"token_param"`
			APIs       []map[string]any `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data.APIs) != 1 || listed.Data.APIs[0]["name"] != "introspect" {
		t.Fatalf("起始接口不符: %+v", listed.Data.APIs)
	}
	if listed.Data.TokenParam != "jeecgtoken" {
		t.Fatalf("约定令牌参数不符: %q", listed.Data.TokenParam)
	}
	if listed.Data.APIs[0]["request_script"] == "" || listed.Data.APIs[0]["response_script"] == "" {
		t.Fatalf("起始接口应带默认两段脚本: %+v", listed.Data.APIs[0])
	}
	if listed.Data.Portal["base_url"] != upstream.URL {
		t.Fatalf("实例信息未返回: %+v", listed.Data.Portal)
	}

	newAPI := `{"name":"identity","display_name":"身份信息","purpose":"身份","method":"GET","path":"/y","enabled":true,"sort_order":2}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(newAPI)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("新增接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	updateAPI := `{"display_name":"身份信息改","purpose":"身份","method":"PUT","path":"/y/v2","enabled":false,"sort_order":3}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/whotoken/v1/portals/demo/apis/identity", strings.NewReader(updateAPI)))
	if rec.Code != http.StatusOK {
		t.Fatalf("更新接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis/introspect/debug", strings.NewReader(`{"token":"aaa.bbb.ccc"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("调试接口 status=%d: %s", rec.Code, rec.Body.String())
	}
	var debugged struct {
		Data struct {
			Status          int               `json:"status"`
			RequestPreview  string            `json:"request_preview"`
			RequestMethod   string            `json:"request_method"`
			RequestURL      string            `json:"request_url"`
			RequestHeaders  map[string]string `json:"request_headers"`
			ResponseHeaders map[string]string `json:"response_headers"`
			Body            string            `json:"body"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &debugged); err != nil {
		t.Fatal(err)
	}
	if debugged.Data.Status != http.StatusOK || debugged.Data.Body != `{"ok":true}` || strings.Contains(debugged.Data.RequestPreview, "aaa.bbb.ccc") {
		t.Fatalf("调试结果不符: %+v", debugged.Data)
	}
	// 调试台四个结果 tab 依赖的字段必须存在，且不含令牌明文。
	if debugged.Data.RequestMethod != http.MethodGet || !strings.Contains(debugged.Data.RequestURL, "<JWT>") {
		t.Fatalf("结构化请求信息缺失: %+v", debugged.Data)
	}
	if debugged.Data.RequestHeaders == nil || debugged.Data.ResponseHeaders == nil {
		t.Fatalf("请求头 / 响应头应是对象: %+v", debugged.Data)
	}
	if strings.Contains(rec.Body.String(), "aaa.bbb.ccc") {
		t.Fatalf("调试响应泄漏令牌明文: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/whotoken/v1/portals/demo/apis/identity", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("删除接口 status=%d: %s", rec.Code, rec.Body.String())
	}
}

// 聚合链路：portal 直接命中实例 → 按 sort_order 顺序逐条请求 → 结果列表原样交给 B。
func TestAggregateRunsInterfacesInOrder(t *testing.T) {
	setupAPIEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/i/aaa.bbb.ccc":
			_, _ = w.Write([]byte(`{"success":true,"code":200,"result":{"token":"aaa.bbb.ccc","userInfo":{"username":"admin","realname":"管理员","orgCode":"A01","departIds":"1,2"}}}`))
		case "/profile":
			_, _ = w.Write([]byte(`{"result":{"sysOrgName":"总部"}}`))
		case "/perm":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"message":"权限不足"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","category":"jeecgboot","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/i/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("初始化接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	buildScript := `function build(request, ctx) { return { token: (request.query||{}).jeecgtoken, method: ctx.method, path: ctx.path, headers: ctx.headers, body: ctx.body }; }`
	for _, item := range []map[string]any{
		{
			"name": "profile", "display_name": "补充组织", "purpose": "身份", "targets": []string{"org_name"},
			"method": "GET", "path": "/profile", "enabled": true, "sort_order": 2,
			"request_script":  buildScript,
			"response_script": `function handle(response, ctx) { var r=(response.parsed&&response.parsed.result)||{}; return {org_name:r.sysOrgName||''}; }`,
		},
		{
			"name": "perm", "display_name": "权限", "purpose": "权限", "targets": []string{"permissions"},
			"method": "GET", "path": "/perm", "enabled": true, "sort_order": 3,
			"request_script":  buildScript,
			"response_script": `function handle(response, ctx) { return {permissions:['p:read']}; }`,
		},
	} {
		body, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(string(body))))
		if rec.Code != http.StatusCreated {
			t.Fatalf("登记接口 status=%d: %s", rec.Code, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/aggregate", strings.NewReader(`{"request":{"method":"GET","url":"/?portal=demo&jeecgtoken=aaa.bbb.ccc","path":"/","query":{"portal":"demo","jeecgtoken":"aaa.bbb.ccc"},"headers":{},"cookies":{}}}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("聚合 status=%d: %s", rec.Code, rec.Body.String())
	}
	var aggregated struct {
		Data struct {
			Portal struct {
				Name string `json:"name"`
			} `json:"portal"`
			TokenSource string         `json:"token_source"`
			StripQuery  []string       `json:"strip_query"`
			Identity    map[string]any `json:"identity"`
			APIs        []struct {
				Name           string         `json:"name"`
				Targets        []string       `json:"targets"`
				Status         int            `json:"status"`
				Output         map[string]any `json:"output"`
				RequestPreview string         `json:"request_preview"`
				Error          string         `json:"error"`
			} `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &aggregated); err != nil {
		t.Fatal(err)
	}
	if aggregated.Data.Portal.Name != "demo" || aggregated.Data.TokenSource != "query:jeecgtoken" {
		t.Fatalf("直连实例信息不符: %+v", aggregated.Data)
	}
	if len(aggregated.Data.StripQuery) != 2 || aggregated.Data.StripQuery[0] != "portal" || aggregated.Data.StripQuery[1] != "jeecgtoken" {
		t.Fatalf("strip_query 不符: %+v", aggregated.Data.StripQuery)
	}
	if len(aggregated.Data.APIs) != 3 {
		t.Fatalf("应按接口顺序返回 3 条结果: %+v", aggregated.Data.APIs)
	}
	names := []string{aggregated.Data.APIs[0].Name, aggregated.Data.APIs[1].Name, aggregated.Data.APIs[2].Name}
	if strings.Join(names, ",") != "introspect,profile,perm" {
		t.Fatalf("执行顺序不符: %v", names)
	}
	if aggregated.Data.APIs[0].Output["username"] != "admin" || aggregated.Data.APIs[0].Output["valid"] != true {
		t.Fatalf("验真结果脚本输出不符: %+v", aggregated.Data.APIs[0].Output)
	}
	if aggregated.Data.APIs[1].Output["org_name"] != "总部" {
		t.Fatalf("自定义结果脚本输出不符: %+v", aggregated.Data.APIs[1].Output)
	}
	if aggregated.Data.APIs[2].Status != http.StatusUnauthorized || !strings.Contains(aggregated.Data.APIs[2].Error, "HTTP 401") {
		t.Fatalf("失败接口应保留状态与原因: %+v", aggregated.Data.APIs[2])
	}
	identity := aggregated.Data.Identity
	if identity["valid"] != true || identity["username"] != "admin" || identity["org_name"] != "总部" {
		t.Fatalf("identity 汇总不符: %+v", identity)
	}
	if _, exists := identity["permissions"]; exists {
		t.Fatalf("失败接口不应写入 identity: %+v", identity)
	}
	if strings.Contains(rec.Body.String(), "aaa.bbb.ccc") {
		t.Fatal("聚合响应不得包含令牌明文")
	}
	if !strings.Contains(aggregated.Data.APIs[0].RequestPreview, "<JWT>") {
		t.Fatalf("请求预览应打码: %q", aggregated.Data.APIs[0].RequestPreview)
	}

	for _, payload := range []string{
		`{"request":{"query":{"portal":"missing","jeecgtoken":"aaa.bbb.ccc"}}}`,
		`{"request":{"query":{"portal":"demo"}}}`,
		`{"request":{"query":{"jeecgtoken":"aaa.bbb.ccc"}}}`,
	} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/aggregate", strings.NewReader(payload)))
		if rec.Code != http.StatusOK {
			t.Fatalf("解析失败仍应返回 200, status=%d: %s", rec.Code, rec.Body.String())
		}
		var unresolved struct {
			Data struct {
				Identity map[string]any `json:"identity"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &unresolved); err != nil {
			t.Fatal(err)
		}
		if unresolved.Data.Identity["valid"] != false || unresolved.Data.Identity["reason"] == "" {
			t.Fatalf("无效身份响应不符: %+v", unresolved.Data.Identity)
		}
	}
}

func TestAggregatePrevAndIdentityOverride(t *testing.T) {
	setupAPIEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/i/"):
			_, _ = w.Write([]byte(`{"success":true,"code":200,"result":{"token":"aaa.bbb.ccc","userInfo":{"username":"admin","realname":"管理员","orgCode":"A01","departIds":""}}}`))
		case r.URL.Path == "/depart":
			if got := r.URL.Query().Get("username"); got != "admin" {
				t.Errorf("部门查询 username = %q, want admin", got)
				http.Error(w, "bad username", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"result":["D1","D2"],"token":"aaa.bbb.ccc"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/i/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("初始化接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	department := map[string]any{
		"name": "department", "display_name": "部门 ID", "purpose": "组织",
		"targets": []string{"depart_ids"}, "method": http.MethodGet,
		"path": "/depart", "headers_json": `{"X-Access-Token":"{token}"}`,
		"enabled": true, "sort_order": 10,
		"request_script": `function build(request, ctx) {
			var intro = ctx.prev.introspect || {};
			if (!intro.username) throw new Error('prev 缺少验真输出');
			if (intro.token || intro.headers || intro.request || intro.body) throw new Error('prev 含敏感字段');
			var username = intro.username;
			ctx.prev.introspect.username = 'mutated';
			return {
				token: ctx.token, method: ctx.method,
				path: '/depart?username=' + encodeURIComponent(username),
				headers: ctx.headers, body: ctx.body
			};
		}`,
		"response_script": `function handle(response, ctx) {
			var intro = ctx.prev.introspect || {};
			if (intro.username !== 'admin') throw new Error('prev 副本被污染');
			if (ctx.prev.department) throw new Error('prev 含当前接口');
			var ids = (response.parsed && Array.isArray(response.parsed.result)) ? response.parsed.result : [];
			var joined = ids.join(',');
			return { username: 'ignored', depart_ids: joined, _identity: { depart_ids: joined } };
		}`,
	}
	body, err := json.Marshal(department)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(string(body))))
	if rec.Code != http.StatusCreated {
		t.Fatalf("登记部门接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/aggregate", strings.NewReader(`{"request":{"method":"GET","url":"/?portal=demo&jeecgtoken=aaa.bbb.ccc","path":"/","query":{"portal":"demo","jeecgtoken":"aaa.bbb.ccc"},"headers":{},"cookies":{}}}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("聚合 status=%d: %s", rec.Code, rec.Body.String())
	}
	var aggregated struct {
		Data struct {
			Identity map[string]any `json:"identity"`
			APIs     []struct {
				Name   string         `json:"name"`
				Output map[string]any `json:"output"`
				Error  string         `json:"error"`
			} `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &aggregated); err != nil {
		t.Fatal(err)
	}
	if len(aggregated.Data.APIs) != 2 {
		t.Fatalf("应有验真与部门两条结果: %+v", aggregated.Data.APIs)
	}
	if aggregated.Data.APIs[1].Error != "" {
		t.Fatalf("部门接口不应失败: %q", aggregated.Data.APIs[1].Error)
	}
	if aggregated.Data.APIs[1].Output["depart_ids"] != "D1,D2" {
		t.Fatalf("部门接口 output 不符: %+v", aggregated.Data.APIs[1].Output)
	}
	if _, exists := aggregated.Data.APIs[1].Output["_identity"]; exists {
		t.Fatalf("_identity 不应出现在接口 output: %+v", aggregated.Data.APIs[1].Output)
	}
	identity := aggregated.Data.Identity
	if identity["valid"] != true || identity["username"] != "admin" || identity["depart_ids"] != "D1,D2" {
		t.Fatalf("identity 显式覆盖不符: %+v", identity)
	}
	if strings.Contains(rec.Body.String(), "aaa.bbb.ccc") {
		t.Fatal("聚合响应不得包含令牌明文")
	}
}

func TestPortalsAPIWithAdminAndCRUD(t *testing.T) {
	setupAPIEnv(t)
	handler := withAdminCookie(t, New(nil, ""))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /whotoken/v1/portals status = %d, want 200", rec.Code)
	}

	createBody := `{"name":"jeecg-3.8.3-demo","display_name":"JeecgBoot 演示","category":"jeecgboot","enabled":true,"kind":"jeecg","base_url":"http://127.0.0.1:8080/ctx","introspect_path":"/x/{token}"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(createBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /whotoken/v1/portals status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data["source"] != "sqlite" || created.Data["category"] != "jeecgboot" {
		t.Fatalf("created source/category 不符: %+v", created.Data)
	}

	updateBody := `{"name":"jeecg-3.8.3-demo","display_name":"JeecgBoot 演示改","category":"jeecgboot","enabled":false,"kind":"jeecg","base_url":"http://127.0.0.1:8081/ctx","introspect_path":"/x/{token}"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/whotoken/v1/portals/jeecg-3.8.3-demo", strings.NewReader(updateBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /whotoken/v1/portals/jeecg-3.8.3-demo status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals", nil))
	var listed struct {
		Data struct {
			Portals []map[string]any `json:"portals"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data.Portals) != 1 || listed.Data.Portals[0]["display_name"] != "JeecgBoot 演示改" {
		t.Fatalf("更新后列表不符: %+v", listed.Data.Portals)
	}
	if listed.Data.Portals[0]["category"] != "jeecgboot" {
		t.Fatalf("分类标签未返回: %+v", listed.Data.Portals[0])
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/whotoken/v1/portals/jeecg-3.8.3-demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /whotoken/v1/portals/jeecg-3.8.3-demo status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

// 脚本校验、模板套用与坏脚本拒绝。
func TestScriptsValidateAndTemplate(t *testing.T) {
	setupAPIEnv(t)
	handler := withAdminCookie(t, New(nil, ""))
	create := `{"name":"demo","display_name":"演示","enabled":true,"kind":"jeecg","base_url":"http://127.0.0.1:8080/ctx","introspect_path":"/i/{token}"}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}

	invalid := `{"request_script":"function wrong() {}","response_script":""}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/scripts/validate", strings.NewReader(invalid)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "SCRIPT_INVALID") {
		t.Fatalf("非法脚本应校验失败: status=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := `{"request_script":` + mustJSON(t, `function build(request, ctx) { return { path: '/x', token: 't' }; }`) + `,"response_script":` + mustJSON(t, `function handle(response, ctx) { return response.parsed; }`) + `}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/scripts/validate", strings.NewReader(valid)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"valid":true`) {
		t.Fatalf("合法脚本应通过: status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis/template", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("套用模板 status=%d: %s", rec.Code, rec.Body.String())
	}
	var templated struct {
		Data struct {
			APIs []struct {
				Name           string `json:"name"`
				RequestScript  string `json:"request_script"`
				ResponseScript string `json:"response_script"`
				SortOrder      int    `json:"sort_order"`
			} `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &templated); err != nil {
		t.Fatal(err)
	}
	if len(templated.Data.APIs) != 3 {
		t.Fatalf("jeecg 模板应有 3 条接口: %+v", templated.Data.APIs)
	}
	for i, item := range templated.Data.APIs {
		if item.RequestScript == "" || item.ResponseScript == "" || item.SortOrder != i*10 {
			t.Fatalf("模板接口应带两段脚本与顺序: %+v", item)
		}
	}

	badAPI := `{"name":"bad","method":"GET","path":"/x","enabled":true,"response_script":"function nope() {}"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(badAPI)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "SCRIPT_INVALID") {
		t.Fatalf("坏脚本接口应被拒绝: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// 单接口调试同样走「请求脚本 → HTTP → 结果脚本」两个环节。
func TestDebugAPIRunsBothScripts(t *testing.T) {
	setupAPIEnv(t)
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"value":"from-custom"}`))
	}))
	defer upstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/i/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}

	body := `{"name":"custom","display_name":"自定义","method":"GET","path":"/unused","enabled":true,
		"request_script":` + mustJSON(t, `function build(request, ctx) { return { token: (request.query||{}).jeecgtoken, method: 'GET', path: '/custom/{token}', headers: {}, body: '' }; }`) + `,
		"response_script":` + mustJSON(t, `function handle(response, ctx) { return { custom_value: (response.parsed||{}).value || '' }; }`) + `}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("登记接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis/custom/debug", strings.NewReader(`{"token":"aaa.bbb.ccc"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("调试 status=%d: %s", rec.Code, rec.Body.String())
	}
	var debugged struct {
		Data struct {
			Status         int            `json:"status"`
			Output         map[string]any `json:"output"`
			RequestPreview string         `json:"request_preview"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &debugged); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/custom/aaa.bbb.ccc" || debugged.Data.Output["custom_value"] != "from-custom" {
		t.Fatalf("两段脚本未生效: path=%q output=%+v", gotPath, debugged.Data.Output)
	}
	if !strings.Contains(debugged.Data.RequestPreview, "<JWT>") || strings.Contains(rec.Body.String(), "aaa.bbb.ccc") {
		t.Fatalf("调试响应应打码: preview=%q", debugged.Data.RequestPreview)
	}
}

// 旧的全局 plan 规则端点已彻底移除。
func TestRuleEndpointsRemoved(t *testing.T) {
	setupAPIEnv(t)
	handler := withAdminCookie(t, New(nil, ""))
	for _, path := range []string{"/whotoken/v1/rules", "/whotoken/v1/rules/aggregate", "/whotoken/v1/aggregate/catalog"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s 应已移除, status=%d", path, rec.Code)
		}
	}
}

// 对标接口 / 实际接口双层定义：模板路径保留、现场可改名并逐条覆盖 host；
// 带请求脚本时脚本未指定 base_url 也不能抹掉接口登记的 host 覆盖。
func TestAPIReferenceAndActualInterface(t *testing.T) {
	setupAPIEnv(t)
	var instanceHits, overrideHits int
	var lastPath string
	instanceUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		instanceHits++
		lastPath = r.URL.Path
		_, _ = w.Write([]byte(`{"from":"instance"}`))
	}))
	defer instanceUpstream.Close()
	overrideUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overrideHits++
		lastPath = r.URL.Path
		_, _ = w.Write([]byte(`{"from":"override"}`))
	}))
	defer overrideUpstream.Close()
	handler := withAdminCookie(t, New(nil, ""))

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/i/{token}"}`, instanceUpstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}

	// 起始接口由实例验真配置派生，对标接口就是它的实际路径，host 跟随实例。
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	var starter struct {
		Data struct {
			APIs []map[string]any `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &starter); err != nil {
		t.Fatal(err)
	}
	if len(starter.Data.APIs) != 1 {
		t.Fatalf("起始接口应只有 1 条: %+v", starter.Data.APIs)
	}
	if starter.Data.APIs[0]["reference_path"] != "/i/{token}" || starter.Data.APIs[0]["base_url"] != "" {
		t.Fatalf("起始接口双层定义不符: %+v", starter.Data.APIs[0])
	}

	buildScript := mustJSON(t, `function build(request, ctx) { return { token: (request.query||{}).jeecgtoken, method: ctx.method, path: ctx.path, headers: ctx.headers, body: ctx.body }; }`)
	responseScript := mustJSON(t, `function handle(response, ctx) { return { valid: true }; }`)
	custom := fmt.Sprintf(`{"name":"renamed","display_name":"现场改名","method":"GET","path":"/renamed/{token}",
		"reference_path":"/standard/{token}","base_url":%q,"enabled":true,
		"request_script":%s,"response_script":%s}`, overrideUpstream.URL, buildScript, responseScript)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(custom)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("登记自定义实际接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	var listed struct {
		Data struct {
			APIs []map[string]any `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var item map[string]any
	for _, api := range listed.Data.APIs {
		if api["name"] == "renamed" {
			item = api
		}
	}
	if item == nil || item["reference_path"] != "/standard/{token}" || item["path"] != "/renamed/{token}" || item["base_url"] != overrideUpstream.URL {
		t.Fatalf("对标/实际双层字段未保存: %+v", listed.Data.APIs)
	}

	debug := func() {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis/renamed/debug", strings.NewReader(`{"token":"aaa.bbb.ccc"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("调试 status=%d: %s", rec.Code, rec.Body.String())
		}
	}
	debug()
	if instanceHits != 0 || overrideHits != 1 || lastPath != "/renamed/aaa.bbb.ccc" {
		t.Fatalf("实际接口应命中接口级 host + 现场路径: instance=%d override=%d path=%q", instanceHits, overrideHits, lastPath)
	}

	// 恢复对标接口模式：实际路径回到对标路径，host 重新跟随实例。
	referenceMode := fmt.Sprintf(`{"name":"renamed","display_name":"现场改名","method":"GET","path":"/standard/{token}",
		"reference_path":"/standard/{token}","base_url":"","enabled":true,
		"request_script":%s,"response_script":%s}`, buildScript, responseScript)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/whotoken/v1/portals/demo/apis/renamed", strings.NewReader(referenceMode)))
	if rec.Code != http.StatusOK {
		t.Fatalf("恢复对标模式 status=%d: %s", rec.Code, rec.Body.String())
	}
	debug()
	if instanceHits != 1 || overrideHits != 1 || lastPath != "/standard/aaa.bbb.ccc" {
		t.Fatalf("对标模式应命中实例 host + 对标路径: instance=%d override=%d path=%q", instanceHits, overrideHits, lastPath)
	}

	// 非法 host 覆盖必须拒绝，避免脚本把请求带去任意绝对地址。
	badHost := `{"name":"bad","method":"GET","path":"/x","reference_path":"/x","base_url":"ftp://example.com","enabled":true}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals/demo/apis", strings.NewReader(badHost)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 host 应被拒绝: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRequestIDAndDebugAccessLog(t *testing.T) {
	t.Run("合法 ID 原样回写并记访问日志", func(t *testing.T) {
		t.Setenv("WHOTOKEN_DEBUG", "1")
		var buf bytes.Buffer
		restore := logging.SwapAccessWriter(&buf)
		defer restore()

		handler := withAdminCookie(t, New(nil, ""))
		req := httptest.NewRequest(http.MethodGet, "/whotoken/healthz", nil)
		req.Header.Set(portal.RequestIDHeader, "abc-12345678")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Header().Get(portal.RequestIDHeader) != "abc-12345678" {
			t.Fatalf("响应头应回写同一个链路 ID: %q", rec.Header().Get(portal.RequestIDHeader))
		}
		if got := buf.String(); !strings.Contains(got, "request_id=abc-12345678 event=http_access method=GET path=/whotoken/healthz status=200") {
			t.Fatalf("debug 访问日志不符: %s", got)
		}
	})

	t.Run("非法 ID 换成生成值", func(t *testing.T) {
		t.Setenv("WHOTOKEN_DEBUG", "1")
		handler := withAdminCookie(t, New(nil, ""))
		req := httptest.NewRequest(http.MethodGet, "/whotoken/healthz", nil)
		req.Header.Set(portal.RequestIDHeader, "bad")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		id := rec.Header().Get(portal.RequestIDHeader)
		if id == "bad" || len(id) != 16 || strings.Trim(id, "0123456789abcdef") != "" {
			t.Fatalf("非法链路 ID 应被替换为 16 位 hex: %q", id)
		}
	})

	t.Run("会话链路 ID 原样回写并进日志", func(t *testing.T) {
		t.Setenv("WHOTOKEN_DEBUG", "1")
		var buf bytes.Buffer
		restore := logging.SwapAccessWriter(&buf)
		defer restore()

		handler := withAdminCookie(t, New(nil, ""))
		req := httptest.NewRequest(http.MethodGet, "/whotoken/healthz", nil)
		req.Header.Set(portal.RequestIDHeader, "abc-12345678")
		req.Header.Set(portal.GTabTraceIDHeader, "gtab-0123456789abcdef")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Header().Get(portal.GTabTraceIDHeader) != "gtab-0123456789abcdef" {
			t.Fatalf("响应头应回写会话链路 ID: %q", rec.Header().Get(portal.GTabTraceIDHeader))
		}
		if got := buf.String(); !strings.Contains(got, "request_id=abc-12345678 gtab_trace_id=gtab-0123456789abcdef event=http_access") {
			t.Fatalf("debug 访问日志应同时含两个链路 ID: %s", got)
		}
	})

	t.Run("非法会话 ID 被忽略", func(t *testing.T) {
		handler := withAdminCookie(t, New(nil, ""))
		req := httptest.NewRequest(http.MethodGet, "/whotoken/healthz", nil)
		req.Header.Set(portal.GTabTraceIDHeader, "bad id")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got := rec.Header().Get(portal.GTabTraceIDHeader); got != "" {
			t.Fatalf("非法会话 ID 不应回写: %q", got)
		}
	})

	t.Run("默认关闭时零额外日志", func(t *testing.T) {
		t.Setenv("WHOTOKEN_DEBUG", "0")
		var buf bytes.Buffer
		restore := logging.SwapAccessWriter(&buf)
		defer restore()

		handler := withAdminCookie(t, New(nil, ""))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/healthz", nil))
		if strings.Contains(buf.String(), "event=http_access") {
			t.Fatalf("默认不应输出访问日志: %s", buf.String())
		}
		if rec.Header().Get(portal.RequestIDHeader) == "" {
			t.Fatal("默认也应回写链路 ID")
		}
	})
}

func TestAggregateDebugChainAndUpstreamRequestID(t *testing.T) {
	setupAPIEnv(t)
	t.Setenv("WHOTOKEN_DEBUG", "1")
	var upstreamIDs []string
	var upstreamGTabIDs []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamIDs = append(upstreamIDs, r.Header.Get(portal.RequestIDHeader))
		upstreamGTabIDs = append(upstreamGTabIDs, r.Header.Get(portal.GTabTraceIDHeader))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"code":200,"result":{"userInfo":{"username":"admin"}}}`))
	}))
	defer upstream.Close()

	var buf bytes.Buffer
	restoreAccess := logging.SwapAccessWriter(&buf)
	defer restoreAccess()
	restoreDebug := logging.SwapDebugWriter(&buf)
	defer restoreDebug()

	handler := withAdminCookie(t, New(nil, ""))
	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/i/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/whotoken/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/v1/portals/demo/apis", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("初始化起始接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	const chainID = "chain-0000001"
	const gtabID = "gtab-abcdef0123456789"
	const token = "aaa.bbb.ccc"
	payload := fmt.Sprintf(`{"request":{"method":"GET","url":"/?portal=demo&jeecgtoken=%s","path":"/","query":{"portal":"demo","jeecgtoken":"%s"},"headers":{},"cookies":{}}}`, token, token)
	req := httptest.NewRequest(http.MethodPost, "/whotoken/v1/aggregate", strings.NewReader(payload))
	req.Header.Set(portal.RequestIDHeader, chainID)
	req.Header.Set(portal.GTabTraceIDHeader, gtabID)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("聚合 status=%d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get(portal.RequestIDHeader) != chainID {
		t.Fatalf("聚合响应应回写同一个链路 ID: %q", rec.Header().Get(portal.RequestIDHeader))
	}
	if rec.Header().Get(portal.GTabTraceIDHeader) != gtabID {
		t.Fatalf("聚合响应应回写会话链路 ID: %q", rec.Header().Get(portal.GTabTraceIDHeader))
	}
	if len(upstreamIDs) == 0 || upstreamIDs[0] != chainID {
		t.Fatalf("上游没收到同一个链路 ID: %v", upstreamIDs)
	}
	if len(upstreamGTabIDs) == 0 || upstreamGTabIDs[0] != gtabID {
		t.Fatalf("上游没收到会话链路 ID: %v", upstreamGTabIDs)
	}

	var result struct {
		Data struct {
			APIs []struct {
				RequestURL     string            `json:"request_url"`
				RequestHeaders map[string]string `json:"request_headers"`
			} `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Data.APIs) != 1 || result.Data.APIs[0].RequestHeaders[portal.RequestIDHeader] != chainID ||
		result.Data.APIs[0].RequestHeaders[portal.GTabTraceIDHeader] != gtabID {
		t.Fatalf("请求头快照应含两个链路 ID: %+v", result.Data.APIs)
	}
	if !strings.Contains(result.Data.APIs[0].RequestURL, "<JWT>") || strings.Contains(rec.Body.String(), token) {
		t.Fatal("聚合响应仍须打码令牌")
	}

	logs := buf.String()
	for _, want := range []string{
		"request_id=" + chainID, "gtab_trace_id=" + gtabID,
		"event=aggregate_resolved", "event=api_call",
		"event=aggregate_done", "event=http_access", "token_fp=",
	} {
		if !strings.Contains(logs, want) {
			t.Fatalf("debug 日志缺 %q: %s", want, logs)
		}
	}
	if strings.Contains(logs, token) {
		t.Fatalf("日志泄漏令牌明文: %s", logs)
	}
}

func mustJSON(t *testing.T, value string) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}
