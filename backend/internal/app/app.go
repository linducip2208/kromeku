// Package app wires configuration, storage, services and HTTP routes.
package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/analytics"
	"universalscraper/internal/apikeys"
	"universalscraper/internal/apperr"
	"universalscraper/internal/auth"
	"universalscraper/internal/billing"
	"universalscraper/internal/commerce"
	"universalscraper/internal/config"
	"universalscraper/internal/connectors"
	"universalscraper/internal/database"
	"universalscraper/internal/extension"
	"universalscraper/internal/extraction"
	"universalscraper/internal/httpapi"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	"universalscraper/internal/images"
	"universalscraper/internal/legal"
	"universalscraper/internal/mail"
	"universalscraper/internal/metrics"
	"universalscraper/internal/notifications"
	"universalscraper/internal/planning"
	"universalscraper/internal/platform"
	"universalscraper/internal/products"
	"universalscraper/internal/queue"
	"universalscraper/internal/ratelimit"
	"universalscraper/internal/security"
	"universalscraper/internal/settings"
	"universalscraper/internal/sources"
	"universalscraper/internal/storage"
	"universalscraper/internal/stores"
	"universalscraper/internal/taxonomy"
	"universalscraper/internal/transfer"
	"universalscraper/internal/watchlist"
	"universalscraper/internal/woocommerce"
	"universalscraper/internal/worker"
)

type App struct {
	Cfg      *config.Config
	Log      *slog.Logger
	DB       *sql.DB
	Queue    *queue.Queue
	Auth     *auth.Service
	Billing  *billing.Service
	Products *products.Service
	Extract  *extraction.Service
	Registry *connectors.Registry
	Worker   *worker.Worker
	Transfer *transfer.Service
	Store    *storage.Store
	Commerce *commerce.Service
	Woo      *woocommerce.Service
	Watch    *watchlist.Service
	Planning *planning.Service
	handler  http.Handler
}

func New(ctx context.Context, cfg *config.Config, log *slog.Logger) (*App, error) {
	db, err := database.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if cfg.AutoMigrate {
		if err := database.Migrate(ctx, db, log); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	registry := connectors.Builtin()
	fetcher := security.NewFetcher(security.FetcherConfig{
		Timeout: cfg.FetchTimeout, MaxBytes: cfg.FetchMaxByte, MaxRedirects: cfg.FetchMaxRedir,
	})
	queueSvc := queue.New(db)
	billingSvc := billing.NewService(db, log, cfg)
	tm := security.NewTokenManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.AccessTTL)
	cipher, err := security.NewCipher(cfg.EncryptionKey)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	mailer := mail.New(mail.Config{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUser,
		Password: cfg.SMTPPass, From: cfg.SMTPFrom, FromName: cfg.SMTPFromName,
	})
	billingSvc.SetMailer(mailer)
	authSvc := auth.NewService(db, tm, billingSvc, cfg, log, cipher, mailer)
	authSvc.SetSharedLimiters(
		ratelimit.New(db, "auth-login", cfg.LoginPerMin, time.Minute),
		ratelimit.New(db, "auth-recovery", 5, time.Minute),
	)
	productSvc := products.NewService(db, billingSvc, log)
	extractSvc := extraction.NewService(db, fetcher, registry, productSvc, billingSvc, queueSvc, log)
	store, err := storage.New(cfg.StorageDir)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	transferSvc := transfer.NewService(db, productSvc, billingSvc, store, log)
	commerceSvc := commerce.NewService(db, cipher)
	imageSvc := images.NewService(db, fetcher, store, billingSvc, log)
	wooSvc := woocommerce.NewService(db, cipher, billingSvc, queueSvc)
	watchSvc := watchlist.NewService(db)
	productSvc.SetChangeHook(func(ctx context.Context, tenantID, productID string, change *products.UpsertResult) {
		watchSvc.NotifyChange(ctx, tenantID, productID, change)
		if change == nil || change.Created || (!change.PriceChanged && !change.StockChanged) {
			return
		}
		if _, err := wooSvc.EnqueueAutoSync(ctx, tenantID, productID); err != nil {
			log.Warn("enqueue auto sync", "error", err, "tenant", tenantID, "product", productID)
		}
	})
	planningSvc := planning.NewService(db, billingSvc, func(ctx context.Context, tenantID string, storeIDs, productIDs []string, status string) (int, error) {
		queued, _, err := wooSvc.EnqueuePublish(ctx, tenantID, storeIDs, productIDs, status)
		return queued, err
	})
	wrk := worker.New(queueSvc, extractSvc, billingSvc, transferSvc, imageSvc, wooSvc, watchSvc, planningSvc, db, log, cfg.WorkerCount)
	productSvc.SetImageHook(func(ctx context.Context, tenantID, productID string, urls []string) {
		var raw []byte
		if err := db.QueryRowContext(ctx, `SELECT setting_value FROM settings WHERE tenant_id=? AND setting_key='image_mirroring'`, tenantID).Scan(&raw); err != nil {
			return
		}
		var enabled bool
		if json.Unmarshal(raw, &enabled) != nil || !enabled {
			return
		}
		if ok, err := billingSvc.HasFeature(ctx, tenantID, "image_mirroring"); err != nil || !ok {
			return
		}
		for i, u := range urls {
			if i >= 10 {
				break
			}
			sum := sha256.Sum256([]byte(u))
			if _, _, err := queueSvc.Enqueue(ctx, queue.EnqueueInput{
				TenantID: tenantID, Queue: "images", Type: "image.mirror",
				Payload: map[string]any{"product_id": productID, "url": u}, MaxAttempts: 3,
				IdempotencyKey: "img:" + productID + ":" + hex.EncodeToString(sum[:]),
			}); err != nil {
				log.Warn("enqueue image mirror", "error", err, "tenant", tenantID)
			}
		}
	})

	if err := authSvc.EnsurePlatformAdmin(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := authSvc.EnsureSystemTenant(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	a := &App{Cfg: cfg, Log: log, DB: db, Queue: queueSvc, Auth: authSvc, Billing: billingSvc,
		Products: productSvc, Extract: extractSvc, Registry: registry, Worker: wrk, Transfer: transferSvc,
		Store: store, Commerce: commerceSvc, Woo: wooSvc, Watch: watchSvc, Planning: planningSvc}
	a.handler = a.buildRouter()
	return a, nil
}

func (a *App) Handler() http.Handler { return a.handler }

func (a *App) Close() error {
	if a.DB != nil {
		return a.DB.Close()
	}
	return nil
}

// RunWorker blocks until ctx is cancelled.
func (a *App) RunWorker(ctx context.Context) error { return a.Worker.Run(ctx) }

func (a *App) buildRouter() http.Handler {
	cfg := a.Cfg
	ipLimiter := httpapi.NewRateLimiter(cfg.RateRPS, cfg.RateBurst)
	tenantLimiter := httpapi.NewRateLimiter(cfg.RateRPS, cfg.RateBurst)
	httpapi.SetPlanRateProvider(func(r *http.Request, p *identity.Principal) (float64, float64) {
		return a.Billing.RateFor(r.Context(), p.TenantID)
	})
	access := a.Billing

	authHandler := auth.NewHandler(a.Auth, a.DB)
	productHandler := products.NewHandler(a.Products, a.DB)
	extractHandler := extraction.NewHandler(a.Extract, a.DB)
	jobsHandler := extraction.NewJobsHandler(a.Queue, a.DB)
	sourceHandler := sources.NewHandler(sources.NewService(a.DB, a.Billing, a.Registry, a.Fetcher()), a.DB)
	taxonomyHandler := taxonomy.NewHandler(a.DB)
	storeHandler := stores.NewHandler(a.DB)
	extHandler := extension.NewHandler(a.Auth, a.Billing, a.DB, a.Registry, cfg)
	wooHandler := woocommerce.NewHandler(a.Woo, a.DB)
	watchHandler := watchlist.NewHandler(a.Watch)
	planningHandler := planning.NewHandler(a.Planning, a.DB)
	billingHandler := billing.NewHandler(a.Billing, a.DB)
	platformHandler := platform.NewHandler(a.DB, a.Billing, a.Queue)
	notifHandler := notifications.NewHandler(a.DB)
	settingsHandler := settings.NewHandler(a.DB)
	analyticsHandler := analytics.NewHandler(a.DB)
	adminHandler := adminRoutes{db: a.DB, log: a.Log, queue: a.Queue, cfg: cfg}
	apiKeyHandler := apikeys.NewHandler(a.DB, a.Billing)
	transferHandler := transfer.NewHandler(a.Transfer, a.Queue, a.DB)
	commerceHandler := commerce.NewHandler(a.Commerce, a.DB)

	metricsHandler := metrics.New(a.DB, cfg.MetricsToken, cfg.IsProd())
	r := chi.NewRouter()
	r.Use(metricsHandler.Middleware())
	r.Use(httpapi.RequestID())
	r.Use(httpapi.Logger())
	r.Use(httpapi.Recoverer(a.Log))
	r.Use(httpapi.SecurityHeaders())
	r.Use(httpapi.CORS(httpapi.CORSConfig{AllowedOrigins: cfg.CORSOrigins, MaxAge: 10 * time.Minute}))
	r.Use(httpapi.BodyLimit(int64(cfg.MaxUploadMB) << 20))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.OK(w, r, map[string]any{"status": "ok", "time": time.Now().UTC()}, nil)
	})
	r.Method(http.MethodGet, "/metrics", metricsHandler)
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.DB.PingContext(ctx); err != nil {
			httpx.Fail(w, r, apperr.New(http.StatusServiceUnavailable, "not_ready", "Database is unavailable"))
			return
		}
		httpx.OK(w, r, map[string]any{"status": "ready"}, nil)
	})

	api := chi.NewRouter()
	api.Use(ipLimiter.Middleware())

	// Public endpoints: no session required, still rate limited.
	api.Group(func(pub chi.Router) {
		authHandler.RegisterPublic(pub)
		extHandler.PublicRoutes(pub)
		billingHandler.PublicRoutes(pub)
		legal.NewHandler(cfg).Routes(pub)
	})

	// Authenticated endpoints.
	api.Group(func(pr chi.Router) {
		pr.Use(httpapi.Auth(a.Auth, access, false))
		pr.Use(tenantLimiter.TenantMiddleware())
		pr.Use(httpapi.Idempotent(&idemStore{db: a.DB}))
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.UserActorOnly())
			authHandler.Routes(g)
			billingHandler.Routes(g)
			notifHandler.Routes(g)
			settingsHandler.Routes(g)
			apiKeyHandler.Routes(g)
			extHandler.DownloadRoute(g)
			wooHandler.Routes(g)
			watchHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("products:read", "products:write"))
			productHandler.Routes(g)
			taxonomyHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("extractions:read", "extractions:write"))
			extractHandler.Routes(g)
			jobsHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("sources:read", "sources:write"))
			sourceHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("commerce:read", "commerce:write"))
			storeHandler.Routes(g)
			commerceHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("imports:read", "imports:write"))
			transferHandler.ImportRoutes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("exports:read", "exports:write"))
			transferHandler.ExportRoutes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("planning:read", "planning:write"))
			planningHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.RequireScopeForMethod("analytics:read", "analytics:read"))
			analyticsHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.UserOrExtensionOnly(), httpapi.RequireScopeForMethod("extension:heartbeat", "extension:heartbeat"))
			extHandler.Routes(g)
		})
		pr.Group(func(g chi.Router) {
			g.Use(httpapi.UserActorOnly(), httpapi.RequireRole("admin"))
			adminHandler.Routes(g)
		})
		pr.Group(func(admin chi.Router) {
			admin.Use(httpapi.RequirePlatformAdmin())
			platformHandler.Routes(admin)
		})
	})

	r.Mount("/api/v1", api)
	r.Get("/api/v1", func(w http.ResponseWriter, r *http.Request) {
		httpx.OK(w, r, map[string]any{"name": "Kromeku API", "version": "v1",
			"docs": "/docs/API_REFERENCE.md"}, nil)
	})

	if cfg.ServeWeb {
		a.mountWeb(r)
	} else {
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			httpx.Fail(w, r, apperr.New(http.StatusNotFound, "not_found", "Resource not found"))
		})
	}
	return r
}

// Fetcher exposes the SSRF-hardened fetcher for source testing.
func (a *App) Fetcher() *security.Fetcher {
	return security.NewFetcher(security.FetcherConfig{
		Timeout: a.Cfg.FetchTimeout, MaxBytes: a.Cfg.FetchMaxByte, MaxRedirects: a.Cfg.FetchMaxRedir,
	})
}

func (a *App) mountWeb(r chi.Router) {
	dir := a.Cfg.WebDir
	abs, _ := filepath.Abs(dir)
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		a.Log.Warn("web build not found; dashboard not served", "dir", abs)
		r.Get("/", func(w http.ResponseWriter, req *http.Request) {
			httpx.OK(w, req, map[string]any{"status": "api-only",
				"message": "Build the dashboard with `npm run build` in web/ or run the Vite dev server."}, nil)
		})
		return
	}
	fileServer := http.FileServer(http.Dir(abs))
	r.Get("/*", func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			httpx.Fail(w, req, errors.New("not found"))
			return
		}
		path := filepath.Join(abs, filepath.Clean("/"+req.URL.Path))
		if strings.Contains(req.URL.Path, "..") ||
			(path != abs && !strings.HasPrefix(path, abs+string(os.PathSeparator))) {
			http.NotFound(w, req)
			return
		}
		if st, err := os.Stat(path); err == nil && !st.IsDir() { // #nosec G703 -- path is contained within abs above
			w.Header().Set("Cache-Control", "public, max-age=3600")
			fileServer.ServeHTTP(w, req)
			return
		}
		if req.URL.Path != "/" && filepath.Ext(req.URL.Path) != "" {
			http.NotFound(w, req)
			return
		}
		index := filepath.Join(abs, "index.html")
		if _, err := os.Stat(index); err != nil {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self' https:; frame-ancestors 'none'; base-uri 'self'")
		http.ServeFile(w, req, index)
	})
}

// ----------------------------------------------------------------- idempotency

type idemStore struct{ db *sql.DB }

func (s *idemStore) GetIdempotent(ctx context.Context, tenantID, key, method, path string) (int, []byte, string, error) {
	var status int
	var response, hash string
	err := s.db.QueryRowContext(ctx, `SELECT status, COALESCE(response,''), request_hash FROM idempotency_keys
		WHERE tenant_id=? AND idem_key=? AND method=? AND path=? AND expires_at > UTC_TIMESTAMP(3)`,
		tenantID, key, method, path).Scan(&status, &response, &hash)
	return status, []byte(response), hash, err
}

func (s *idemStore) SaveIdempotent(ctx context.Context, tenantID, key, method, path, reqHash string, status int, body []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO idempotency_keys
		(id, tenant_id, idem_key, method, path, request_hash, status, response, created_at, expires_at)
		VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3), DATE_ADD(UTC_TIMESTAMP(3), INTERVAL 24 HOUR))
		ON DUPLICATE KEY UPDATE status=VALUES(status), response=VALUES(response)`,
		ids.New(), tenantID, key, method, path, reqHash, status, string(body))
	return err
}

// ------------------------------------------------------------------- admin ---

type adminRoutes struct {
	db    *sql.DB
	log   *slog.Logger
	queue *queue.Queue
	cfg   *config.Config
}

func (h adminRoutes) Routes(r chi.Router) {
	r.Get("/audit-logs", h.auditLogs)
}

func (h adminRoutes) auditLogs(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	entries, total, err := auditList(r.Context(), h.db, p.TenantID, r.URL.Query().Get("entity_type"), r.URL.Query().Get("action"), perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, entries, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func auditList(ctx context.Context, db *sql.DB, tenantID, entityType, action string, limit, offset int) ([]map[string]any, int, error) {
	where := "tenant_id=?"
	args := []any{tenantID}
	if entityType != "" {
		where += " AND entity_type=?"
		args = append(args, entityType)
	}
	if action != "" {
		where += " AND action=?"
		args = append(args, action)
	}
	var total int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(user_id,''), actor_type, action, entity_type, entity_id,
		ip, COALESCE(meta,''), created_at FROM audit_logs WHERE `+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, userID, actor, act, entity, entityID, ip, meta string
		var at time.Time
		if err := rows.Scan(&id, &userID, &actor, &act, &entity, &entityID, &ip, &meta, &at); err != nil {
			return nil, 0, err
		}
		m := map[string]any{"id": id, "user_id": userID, "actor_type": actor, "action": act,
			"entity_type": entity, "entity_id": entityID, "ip": ip, "created_at": at}
		if meta != "" {
			var raw any
			if json.Unmarshal([]byte(meta), &raw) == nil {
				m["meta"] = raw
			}
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

func (h adminRoutes) listKeys(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	rows, err := h.db.QueryContext(r.Context(), `SELECT id, name, prefix, scopes, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys WHERE tenant_id=? ORDER BY created_at DESC`, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, prefix string
		var scopes []byte
		var lastUsed, expires, revoked sql.NullTime
		var created time.Time
		if err := rows.Scan(&id, &name, &prefix, &scopes, &lastUsed, &expires, &revoked, &created); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		m := map[string]any{"id": id, "name": name, "prefix": prefix, "created_at": created}
		var sc []string
		_ = json.Unmarshal(scopes, &sc)
		m["scopes"] = sc
		if lastUsed.Valid {
			m["last_used_at"] = lastUsed.Time
		}
		if expires.Valid {
			m["expires_at"] = expires.Time
		}
		if revoked.Valid {
			m["revoked_at"] = revoked.Time
		}
		out = append(out, m)
	}
	httpx.OK(w, r, out, nil)
}
