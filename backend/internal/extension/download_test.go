package extension

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/config"
)

func buildZip(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "universal-scraper-1.0.0.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`{"manifest_version":3,"version":"1.0.0"}`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDownloadExtension(t *testing.T) {
	path := buildZip(t, t.TempDir())
	h := &Handler{cfg: &config.Config{ExtensionZipPath: path}}
	r := chi.NewRouter()
	h.DownloadRoute(r)

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/extension/download", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d", resp.Code)
	}
	if ct := resp.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content-type = %q", ct)
	}
	if cd := resp.Header().Get("Content-Disposition"); !strings.Contains(cd, "universal-scraper-1.0.0.zip") {
		t.Fatalf("content-disposition = %q", cd)
	}
	if _, err := zip.NewReader(strings.NewReader(resp.Body.String()), int64(resp.Body.Len())); err != nil {
		t.Fatalf("body is not a zip: %v", err)
	}
}

func TestDownloadExtensionMissing(t *testing.T) {
	h := &Handler{cfg: &config.Config{ExtensionZipPath: filepath.Join(t.TempDir(), "missing.zip")}}
	r := chi.NewRouter()
	h.DownloadRoute(r)

	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/extension/download", nil))
	if resp.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.Code)
	}
}
