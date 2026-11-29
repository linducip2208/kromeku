package release

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/config"
)

func writeZip(t *testing.T, dir, version string) string {
	t.Helper()
	path := filepath.Join(dir, "universal-scraper-"+version+".zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]string{"manifest_version": "3", "version": version})
	if _, err := w.Write(manifest); err != nil {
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

func routerFor(cfg *config.Config) http.Handler {
	r := chi.NewRouter()
	NewHandler(cfg).Routes(r)
	return r
}

func TestReleaseInfoAndDownload(t *testing.T) {
	dir := t.TempDir()
	path := writeZip(t, dir, "9.9.9")
	h := routerFor(&config.Config{ExtensionZipPath: path, ChromeStoreURL: "https://chromewebstore.google.com/detail/example"})

	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/release/extension", nil))
	if resp.Code != 200 {
		t.Fatalf("info status = %d", resp.Code)
	}
	var envelope struct {
		Data Info `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Data.Available || envelope.Data.Version != "9.9.9" {
		t.Fatalf("unexpected info: %+v", envelope.Data)
	}
	if len(envelope.Data.SHA256) != 64 {
		t.Fatalf("sha256 = %q", envelope.Data.SHA256)
	}
	if envelope.Data.StoreURL == "" {
		t.Fatal("store url missing")
	}

	resp = httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/release/extension.zip", nil))
	if resp.Code != 200 {
		t.Fatalf("download status = %d", resp.Code)
	}
	if got := resp.Header().Get("Content-Disposition"); !strings.Contains(got, "9.9.9") {
		t.Fatalf("content-disposition = %q", got)
	}
	zr, err := zip.NewReader(bytes.NewReader(resp.Body.Bytes()), int64(resp.Body.Len()))
	if err != nil {
		t.Fatalf("served bytes are not a zip: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "manifest.json" {
		t.Fatalf("unexpected zip entries: %+v", zr.File)
	}
}

func TestReleaseUnavailable(t *testing.T) {
	h := routerFor(&config.Config{ExtensionZipPath: filepath.Join(t.TempDir(), "missing.zip")})

	resp := httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/release/extension", nil))
	var envelope struct {
		Data Info `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Available {
		t.Fatal("missing file reported as available")
	}

	resp = httptest.NewRecorder()
	h.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/release/extension.zip", nil))
	if resp.Code != http.StatusNotFound {
		t.Fatalf("download status = %d, want 404", resp.Code)
	}
	if body, _ := io.ReadAll(resp.Body); bytes.Contains(body, []byte("PK")) {
		t.Fatal("404 body contains zip bytes")
	}
}
