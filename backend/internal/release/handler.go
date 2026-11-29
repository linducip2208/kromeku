// Package release publishes the built extension package for download. The ZIP
// path comes from trusted configuration, never from request input.
package release

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/config"
	"universalscraper/internal/httpx"
)

type Handler struct{ cfg *config.Config }

func NewHandler(cfg *config.Config) *Handler { return &Handler{cfg: cfg} }

// Info describes the downloadable package. Available is false when the ZIP has
// not been built, so the dashboard can hide the button instead of linking to a
// 404.
type Info struct {
	Version     string `json:"version"`
	Available   bool   `json:"available"`
	Size        int64  `json:"size,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	DownloadURL string `json:"download_url"`
	StoreURL    string `json:"store_url,omitempty"`
	RepoURL     string `json:"repo_url,omitempty"`
}

func (h *Handler) Routes(r chi.Router) {
	r.Get("/release/extension", h.info)
	r.Head("/release/extension", h.info)
	r.Get("/release/extension.zip", h.download)
	r.Head("/release/extension.zip", h.download)
}

func (h *Handler) inspect() (Info, error) {
	info := Info{
		DownloadURL: "/api/v1/release/extension.zip",
		StoreURL:    strings.TrimSpace(h.cfg.ChromeStoreURL),
		RepoURL:     strings.TrimSpace(h.cfg.ExtensionRepoURL),
	}
	path := strings.TrimSpace(h.cfg.ExtensionZipPath)
	if path == "" {
		return info, os.ErrNotExist
	}
	f, err := os.Open(path) // #nosec G304 -- operator-configured release artifact, not user input
	if err != nil {
		return info, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return info, err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return info, err
	}
	info.Available = true
	info.Size = st.Size()
	info.SHA256 = hex.EncodeToString(sum.Sum(nil))
	info.Version = zipVersion(path)
	if info.Version == "" {
		info.Version = "unknown"
	}
	return info, nil
}

func zipVersion(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, entry := range zr.File {
		if entry.Name != "manifest.json" {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		var manifest struct {
			Version string `json:"version"`
		}
		if err := json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&manifest); err != nil {
			return ""
		}
		return manifest.Version
	}
	return ""
}

func (h *Handler) info(w http.ResponseWriter, r *http.Request) {
	info, err := h.inspect()
	if err != nil {
		info.Available = false
	}
	httpx.OK(w, r, info, nil)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	info, err := h.inspect()
	if err != nil || !info.Available {
		httpx.Fail(w, r, apperr.NotFound("extension package"))
		return
	}
	name := "universal-scraper-" + info.Version + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(name)+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size, 10))
	w.Header().Set("X-Content-SHA256", info.SHA256)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, h.cfg.ExtensionZipPath)
}
