package extension

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/httpx"
)

// DownloadRoute sits inside the dashboard user-only group. End users can
// download the packaged extension; there is no build page and no metadata
// endpoint exposing repository or store URLs.
func (h *Handler) DownloadRoute(r chi.Router) {
	r.Get("/extension/download", h.download)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	path := h.cfg.ExtensionZipPath
	if path == "" {
		httpx.Fail(w, r, apperr.NotFound("extension package"))
		return
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		httpx.Fail(w, r, apperr.NotFound("extension package"))
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}
