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
}

func TestPortalsAPIWithoutAuthAndCRUD(t *testing.T) {
	setupAPIEnv(t)
	handler := New(nil, "")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/portals", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/portals status = %d, want 200", rec.Code)
	}

	createBody := `{"name":"p1","display_name":"演示","enabled":true,"kind":"jeecg","base_url":"http://127.0.0.1:8080/ctx","introspect_path":"/x/{token}"}`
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
	if created.Data["source"] != "sqlite" {
		t.Fatalf("created source = %v, want sqlite", created.Data["source"])
	}

	updateBody := `{"name":"p1","display_name":"演示改","enabled":false,"kind":"jeecg","base_url":"http://127.0.0.1:8081/ctx","introspect_path":"/x/{token}"}`
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/portals/p1", strings.NewReader(updateBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/portals/p1 status = %d, want 200: %s", rec.Code, rec.Body.String())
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
	if len(listed.Data.Portals) != 1 || listed.Data.Portals[0]["display_name"] != "演示改" {
		t.Fatalf("更新后列表不符: %+v", listed.Data.Portals)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/portals/p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /v1/portals/p1 status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}
