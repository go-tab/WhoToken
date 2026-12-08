package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func doJSON(t *testing.T, handler http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func loginCookie(t *testing.T, handler http.Handler, username, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	rec := doJSON(t, handler, http.MethodPost, "/whotoken/v1/auth/login", string(body), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("登录 %s 失败: status=%d body=%s", username, rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("登录响应缺少会话 cookie")
	}
	return cookies[0]
}

func TestAuthLoginSessionUserManagementAndRoleBoundary(t *testing.T) {
	setupAPIEnv(t)
	handler := New(nil, "")

	wrong := doJSON(t, handler, http.MethodPost, "/whotoken/v1/auth/login",
		`{"username":"admin","password":"wrong"}`, nil)
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("错误密码应 401, got %d: %s", wrong.Code, wrong.Body.String())
	}

	admin := loginCookie(t, handler, "admin", "admin9986")
	session := doJSON(t, handler, http.MethodGet, "/whotoken/v1/auth/session", "", admin)
	if session.Code != http.StatusOK || !strings.Contains(session.Body.String(), `"role":"admin"`) {
		t.Fatalf("管理员会话不符: status=%d body=%s", session.Code, session.Body.String())
	}

	created := doJSON(t, handler, http.MethodPost, "/whotoken/v1/users",
		`{"username":"alice","password":"secret123","role":"user"}`, admin)
	if created.Code != http.StatusCreated {
		t.Fatalf("新增账户失败: status=%d body=%s", created.Code, created.Body.String())
	}
	alice := loginCookie(t, handler, "alice", "secret123")

	forbidden := doJSON(t, handler, http.MethodGet, "/whotoken/v1/users", "", alice)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("普通用户不应列出账户: status=%d body=%s", forbidden.Code, forbidden.Body.String())
	}
	allowed := doJSON(t, handler, http.MethodGet, "/whotoken/v1/portals", "", alice)
	if allowed.Code != http.StatusOK {
		t.Fatalf("普通用户应能看配置清单: status=%d body=%s", allowed.Code, allowed.Body.String())
	}

	disabled := doJSON(t, handler, http.MethodPut, "/whotoken/v1/users/alice", `{"enabled":false}`, admin)
	if disabled.Code != http.StatusOK {
		t.Fatalf("停用账户失败: status=%d body=%s", disabled.Code, disabled.Body.String())
	}
	stale := doJSON(t, handler, http.MethodGet, "/whotoken/v1/auth/session", "", alice)
	if stale.Code != http.StatusOK || !strings.Contains(stale.Body.String(), `"authenticated":false`) {
		t.Fatalf("停用后旧会话应失效: status=%d body=%s", stale.Code, stale.Body.String())
	}

	deleted := doJSON(t, handler, http.MethodDelete, "/whotoken/v1/users/alice", "", admin)
	if deleted.Code != http.StatusOK {
		t.Fatalf("删除账户失败: status=%d body=%s", deleted.Code, deleted.Body.String())
	}
}

func TestHostEndpointsRemainOpenWithoutLogin(t *testing.T) {
	setupAPIEnv(t)
	handler := New(nil, "")

	for _, path := range []string{"/whotoken/v1/portals", "/whotoken/healthz"} {
		rec := doJSON(t, handler, http.MethodGet, path, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 应无需登录: status=%d body=%s", path, rec.Code, rec.Body.String())
		}
	}
	rec := doJSON(t, handler, http.MethodPost, "/whotoken/v1/introspect", `{"portal":"missing","token":"x"}`, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("宿主 introspect 不应被登录拦截: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, handler, http.MethodPost, "/whotoken/v1/aggregate", `{"portal":"missing","token":"x"}`, nil)
	if rec.Code == http.StatusUnauthorized {
		t.Fatalf("宿主 aggregate 不应被登录拦截: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebRequiresLoginButLoginPageAndAssetsArePublic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>login</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, dir)

	rec := doJSON(t, handler, http.MethodGet, "/whotoken/", "", nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/whotoken/login" {
		t.Fatalf("未登录访问首页应跳转登录: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = doJSON(t, handler, http.MethodGet, "/whotoken/login", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "<h1>login</h1>" {
		t.Fatalf("登录页应免登录可达: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, handler, http.MethodGet, "/whotoken/assets/app.js", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Fatalf("登录页静态资源应免登录可达: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, handler, http.MethodPost, "/whotoken/v1/portals", `{}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("写接口应要求登录: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
