package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupAPIEnv(t *testing.T) {
	t.Helper()
	t.Setenv("WHOTOKEN_CONFIG", t.TempDir())
	t.Setenv("WHOTOKEN_DB", filepath.Join(t.TempDir(), "whotoken.db"))
}

func TestNewServesWebDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>whotoken web</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	handler := New(nil, dir)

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

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whotoken/portals/jeecg-3.8.3-dataportal", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<h1>whotoken web</h1>" {
		t.Fatalf("详情页路由应回退到 index.html: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestPortalAPIsEndpoints(t *testing.T) {
	setupAPIEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()
	handler := New(nil, "")

	create := fmt.Sprintf(`{"name":"demo","display_name":"演示","category":"jeecgboot","enabled":true,"kind":"jeecg","base_url":%q,"introspect_path":"/x/{token}"}`, upstream.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/portals", strings.NewReader(create)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("创建实例 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/portals/demo/apis", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("接口清单 status=%d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Data struct {
			Portal map[string]any   `json:"portal"`
			APIs   []map[string]any `json:"apis"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data.APIs) != 1 || listed.Data.APIs[0]["name"] != "introspect" {
		t.Fatalf("起始接口不符: %+v", listed.Data.APIs)
	}
	if listed.Data.Portal["base_url"] != upstream.URL {
		t.Fatalf("实例信息未返回: %+v", listed.Data.Portal)
	}

	newAPI := `{"name":"identity","display_name":"身份信息","purpose":"身份","method":"GET","path":"/y","enabled":true,"sort_order":2}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/portals/demo/apis", strings.NewReader(newAPI)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("新增接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	updateAPI := `{"display_name":"身份信息改","purpose":"身份","method":"PUT","path":"/y/v2","enabled":false,"sort_order":3}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/portals/demo/apis/identity", strings.NewReader(updateAPI)))
	if rec.Code != http.StatusOK {
		t.Fatalf("更新接口 status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/portals/demo/apis/introspect/debug", strings.NewReader(`{"token":"aaa.bbb.ccc"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("调试接口 status=%d: %s", rec.Code, rec.Body.String())
	}
	var debugged struct {
		Data struct {
			Status         int    `json:"status"`
			RequestPreview string `json:"request_preview"`
			Body           string `json:"body"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &debugged); err != nil {
		t.Fatal(err)
	}
	if debugged.Data.Status != http.StatusOK || debugged.Data.Body != `{"ok":true}` || strings.Contains(debugged.Data.RequestPreview, "aaa.bbb.ccc") {
		t.Fatalf("调试结果不符: %+v", debugged.Data)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/portals/demo/apis/identity", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("删除接口 status=%d: %s", rec.Code, rec.Body.String())
	}
}

func TestPortalsAPIWithoutAuthAndCRUD(t *testing.T) {
	setupAPIEnv(t)
	handler := New(nil, "")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/portals", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/portals status = %d, want 200", rec.Code)
	}

	createBody := `{"name":"jeecg-3.8.3-demo","display_name":"JeecgBoot 演示","category":"jeecgboot","enabled":true,"kind":"jeecg","base_url":"http://127.0.0.1:8080/ctx","introspect_path":"/x/{token}"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/portals", strings.NewReader(createBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/portals status = %d, want 201: %s", rec.Code, rec.Body.String())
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
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/portals/jeecg-3.8.3-demo", strings.NewReader(updateBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/portals/jeecg-3.8.3-demo status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/portals", nil))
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
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/portals/jeecg-3.8.3-demo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /v1/portals/jeecg-3.8.3-demo status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}
