package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewServesWebDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>whotoken web</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	handler := New(nil, "test-token", nil, dir)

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
