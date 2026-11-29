// Package legal exposes the operator identity used by the public Terms and
// Privacy pages. It contains no tenant data and is safe to serve unauthenticated.
package legal

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/config"
	"universalscraper/internal/httpx"
)

type Handler struct{ cfg *config.Config }

func NewHandler(cfg *config.Config) *Handler { return &Handler{cfg: cfg} }

type Info struct {
	ProductName   string `json:"product_name"`
	EntityName    string `json:"entity_name"`
	Address       string `json:"address"`
	ContactEmail  string `json:"contact_email"`
	Jurisdiction  string `json:"jurisdiction"`
	RetentionDays int    `json:"retention_days"`
}

// Routes mounts the public endpoint. The operator fills these values with
// environment variables; empty values fall back to visible placeholders in the
// dashboard so a missing configuration is never presented as a legal entity.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/legal", func(w http.ResponseWriter, req *http.Request) {
		info := Info{
			ProductName:   "Universal Scraper",
			EntityName:    h.cfg.LegalEntityName,
			Address:       h.cfg.LegalEntityAddress,
			ContactEmail:  h.cfg.LegalContactEmail,
			Jurisdiction:  h.cfg.LegalJurisdiction,
			RetentionDays: h.cfg.LegalRetentionDays,
		}
		if info.RetentionDays <= 0 {
			info.RetentionDays = 30
		}
		httpx.OK(w, req, info, nil)
	})
}
