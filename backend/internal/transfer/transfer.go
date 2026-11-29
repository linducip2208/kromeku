// Package transfer implements bulk product import and export pipelines.
package transfer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/catalog"
	"universalscraper/internal/domain"
	"universalscraper/internal/ids"
	"universalscraper/internal/products"
	"universalscraper/internal/storage"
)

type Service struct {
	db       *sql.DB
	products *products.Service
	billing  *billing.Service
	store    *storage.Store
	log      *slog.Logger
}

func NewService(db *sql.DB, productSvc *products.Service, billingSvc *billing.Service, store *storage.Store, log *slog.Logger) *Service {
	return &Service{db: db, products: productSvc, billing: billingSvc, store: store, log: log}
}

type Import struct {
	ID         string     `json:"id"`
	Format     string     `json:"format"`
	Status     string     `json:"status"`
	FileName   string     `json:"file_name"`
	TotalRows  int        `json:"total_rows"`
	Imported   int        `json:"imported"`
	Skipped    int        `json:"skipped"`
	Failed     int        `json:"failed"`
	Errors     []RowError `json:"errors,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type RowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type Export struct {
	ID         string     `json:"id"`
	Format     string     `json:"format"`
	Status     string     `json:"status"`
	RowCount   int        `json:"row_count"`
	FileSize   int64      `json:"file_size"`
	Filters    any        `json:"filters,omitempty"`
	Error      string     `json:"error,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// CreateImport stores the uploaded payload and records the import.
func (s *Service) CreateImport(ctx context.Context, tenantID, userID, format, fileName string, content []byte) (*Import, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "csv" && format != "json" {
		return nil, apperr.InvalidField("format", "format must be csv or json")
	}
	if len(content) == 0 {
		return nil, apperr.InvalidField("content", "file content is required")
	}
	if len(content) > 10<<20 {
		return nil, apperr.ErrPayloadTooLarge
	}
	rows, err := parseRows(format, content)
	if err != nil {
		return nil, apperr.InvalidField("content", err.Error())
	}
	if len(rows) == 0 {
		return nil, apperr.InvalidField("content", "no product rows found")
	}
	if len(rows) > 10000 {
		return nil, apperr.InvalidField("content", "at most 10,000 rows per import")
	}
	id := ids.New()
	ext := "csv"
	if format == "json" {
		ext = "json"
	}
	path, _, err := s.store.Save(tenantID, "imports", id+"."+ext, bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO imports (id, tenant_id, user_id, format, status, file_name, total_rows, created_at)
		VALUES (?,?,?,?,'queued',?,?,UTC_TIMESTAMP(3))`, id, tenantID, userID, format, truncate(fileName, 255), len(rows))
	if err != nil {
		_ = s.store.Delete(path)
		return nil, err
	}
	// The caller enqueues the job with this identifier.
	return &Import{ID: id, Format: format, Status: "queued", FileName: fileName, TotalRows: len(rows), CreatedAt: time.Now().UTC()}, nil
}

func (s *Service) ImportPath(tenantID, importID, format string) string {
	ext := "csv"
	if format == "json" {
		ext = "json"
	}
	return tenantID + "/imports/" + importID + "." + ext
}

type importRow map[string]string

func parseRows(format string, content []byte) ([]importRow, error) {
	switch format {
	case "csv":
		return parseCSV(content)
	case "json":
		return parseJSONRows(content)
	default:
		return nil, errors.New("unsupported format")
	}
}

func parseCSV(content []byte) ([]importRow, error) {
	r := csv.NewReader(bytes.NewReader(content))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("could not read CSV header: %w", err)
	}
	keys := make([]string, len(header))
	for i, h := range header {
		keys[i] = normalizeKey(h)
	}
	if !containsKey(keys, "title") || !containsKey(keys, "url") {
		return nil, errors.New("CSV must contain title and url columns")
	}
	var out []importRow
	line := 1
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", line+1, err)
		}
		line++
		if isBlank(rec) {
			continue
		}
		row := importRow{}
		for i, v := range rec {
			if i < len(keys) {
				row[keys[i]] = strings.TrimSpace(v)
			}
		}
		row["_row"] = strconv.Itoa(line)
		out = append(out, row)
	}
	return out, nil
}

func parseJSONRows(content []byte) ([]importRow, error) {
	var raw any
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	var arr []any
	switch t := raw.(type) {
	case []any:
		arr = t
	case map[string]any:
		if p, ok := t["products"].([]any); ok {
			arr = p
		} else {
			arr = []any{t}
		}
	default:
		return nil, errors.New("JSON must be an array of products or an object with a products array")
	}
	out := make([]importRow, 0, len(arr))
	for i, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		row := importRow{"_row": strconv.Itoa(i + 1)}
		for k, v := range m {
			row[normalizeKey(k)] = jsonScalar(v)
		}
		out = append(out, row)
	}
	return out, nil
}

func jsonScalar(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func normalizeKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	k = strings.ReplaceAll(k, " ", "_")
	k = strings.ReplaceAll(k, "-", "_")
	return k
}

func containsKey(keys []string, want string) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}

func isBlank(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// ProcessImport ingests every row and records per-row outcomes.
func (s *Service) ProcessImport(ctx context.Context, tenantID, importID, path string) error {
	var format string
	var filename string
	if err := s.db.QueryRowContext(ctx, `SELECT format, file_name FROM imports WHERE tenant_id=? AND id=?`, tenantID, importID).Scan(&format, &filename); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE imports SET status='running' WHERE id=?`, importID)
	f, err := s.store.Open(path)
	if err != nil {
		s.finishImport(ctx, tenantID, importID, "failed", 0, 0, 0, []RowError{{Row: 0, Message: "stored file is missing"}})
		return err
	}
	content, err := io.ReadAll(io.LimitReader(f, 10<<20))
	_ = f.Close()
	if err != nil {
		s.finishImport(ctx, tenantID, importID, "failed", 0, 0, 0, []RowError{{Row: 0, Message: "could not read stored file"}})
		return err
	}
	rows, err := parseRows(format, content)
	if err != nil {
		s.finishImport(ctx, tenantID, importID, "failed", 0, 0, 0, []RowError{{Row: 0, Message: err.Error()}})
		return err
	}
	imported, skipped, failed := 0, 0, 0
	var rowErrors []RowError
	for _, row := range rows {
		prod, srcID, perr := s.rowToProduct(row)
		if perr != nil {
			failed++
			if len(rowErrors) < 100 {
				n, _ := strconv.Atoi(row["_row"])
				rowErrors = append(rowErrors, RowError{Row: n, Message: perr.Error()})
			}
			continue
		}
		_, _, ierr := s.products.Ingest(ctx, tenantID, srcID, products.Actor{Type: "import"}, prod, false)
		if ierr != nil {
			failed++
			if len(rowErrors) < 100 {
				n, _ := strconv.Atoi(row["_row"])
				rowErrors = append(rowErrors, RowError{Row: n, Message: truncate(ierr.Error(), 240)})
			}
			continue
		}
		imported++
	}
	status := "completed"
	if failed > 0 && imported > 0 {
		status = "partial"
	} else if imported == 0 && failed > 0 {
		status = "failed"
	} else if skipped > 0 && imported == 0 {
		status = "partial"
	}
	s.finishImport(ctx, tenantID, importID, status, imported, skipped, failed, rowErrors)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'import','Import finished',? ,?,UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, fmt.Sprintf("%d imported, %d failed.", imported, failed), levelFor(status))
	return nil
}

func levelFor(status string) string {
	if status == "completed" {
		return "success"
	}
	return "warning"
}

func (s *Service) finishImport(ctx context.Context, tenantID, importID, status string, imported, skipped, failed int, errs []RowError) {
	raw, _ := json.Marshal(errs)
	_, _ = s.db.ExecContext(ctx, `UPDATE imports SET status=?, imported=?, skipped=?, failed=?, errors=?,
		finished_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`,
		status, imported, skipped, failed, string(raw), tenantID, importID)
}

func (s *Service) rowToProduct(row importRow) (*domain.Product, *string, error) {
	title := strings.TrimSpace(row["title"])
	rawURL := strings.TrimSpace(row["url"])
	if title == "" {
		return nil, nil, errors.New("missing title")
	}
	if rawURL == "" {
		return nil, nil, errors.New("missing url")
	}
	p := &domain.Product{Title: title, URL: rawURL, Connector: "import", Method: "import",
		Description: row["description"], SKU: row["sku"], ExternalID: row["external_id"],
		Brand: row["brand"], Category: row["category"], SellerName: row["seller"],
		Currency: strings.ToUpper(row["currency"]), StockStatus: row["stock_status"],
		ExtractedAt: time.Now().UTC()}
	if v := row["price"]; v != "" {
		if f, cur, ok := catalog.ParsePrice(v); ok {
			p.Price = &f
			if p.Currency == "" {
				p.Currency = cur
			}
		}
	}
	if v := row["original_price"]; v != "" {
		if f, _, ok := catalog.ParsePrice(v); ok {
			p.OriginalPrice = &f
		}
	}
	if v := row["stock"]; v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			p.Stock = &n
		}
	}
	if v := row["images"]; v != "" {
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '|' || r == ';' || r == '\n' }) {
			if u := strings.TrimSpace(part); u != "" {
				p.Images = append(p.Images, domain.Image{URL: u})
			}
		}
	}
	var sourceID *string
	if v := strings.TrimSpace(row["source_id"]); v != "" {
		sourceID = &v
	}
	return p, sourceID, nil
}

func (s *Service) GetImport(ctx context.Context, tenantID, id string) (*Import, error) {
	var im Import
	var errs []byte
	var finished sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, format, status, file_name, total_rows, imported, skipped, failed, errors, created_at, finished_at
		FROM imports WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&im.ID, &im.Format, &im.Status, &im.FileName, &im.TotalRows, &im.Imported, &im.Skipped, &im.Failed, &errs, &im.CreatedAt, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("import")
	}
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		_ = json.Unmarshal(errs, &im.Errors)
	}
	if finished.Valid {
		t := finished.Time
		im.FinishedAt = &t
	}
	return &im, nil
}

func (s *Service) ListImports(ctx context.Context, tenantID string, limit, offset int) ([]Import, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports WHERE tenant_id=?`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, format, status, file_name, total_rows, imported, skipped, failed, created_at, finished_at
		FROM imports WHERE tenant_id=? ORDER BY created_at DESC LIMIT ? OFFSET ?`, tenantID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Import{}
	for rows.Next() {
		var im Import
		var finished sql.NullTime
		if err := rows.Scan(&im.ID, &im.Format, &im.Status, &im.FileName, &im.TotalRows, &im.Imported, &im.Skipped, &im.Failed, &im.CreatedAt, &finished); err != nil {
			return nil, 0, err
		}
		if finished.Valid {
			t := finished.Time
			im.FinishedAt = &t
		}
		out = append(out, im)
	}
	return out, total, rows.Err()
}

// ---------------------------------------------------------------- exports ---

func (s *Service) CreateExport(ctx context.Context, tenantID, userID, format string, filters products.ListFilter) (*Export, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		return nil, apperr.InvalidField("format", "format must be csv or json")
	}
	filters.Page = 1
	filters.PerPage = 100
	filters.IncludeDeleted = false
	raw, _ := json.Marshal(filters)
	id := ids.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO exports (id, tenant_id, user_id, format, status, filters, created_at)
		VALUES (?,?,?,?,'queued',?,UTC_TIMESTAMP(3))`, id, tenantID, userID, format, string(raw))
	if err != nil {
		return nil, err
	}
	return &Export{ID: id, Format: format, Status: "queued", Filters: filters, CreatedAt: time.Now().UTC()}, nil
}

func (s *Service) RunExport(ctx context.Context, tenantID, exportID string) error {
	var format, rawFilters string
	if err := s.db.QueryRowContext(ctx, `SELECT format, COALESCE(filters,'{}') FROM exports WHERE tenant_id=? AND id=?`, tenantID, exportID).
		Scan(&format, &rawFilters); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE exports SET status='running' WHERE id=?`, exportID)
	var f products.ListFilter
	_ = json.Unmarshal([]byte(rawFilters), &f)
	f.Page = 1
	f.PerPage = 100
	f.IncludeDeleted = false
	var out bytes.Buffer
	rows := 0
	if format == "csv" {
		w := csv.NewWriter(&out)
		_ = w.Write([]string{"id", "title", "sku", "external_id", "source_url", "price", "original_price", "discount_pct",
			"currency", "stock", "stock_status", "brand", "category", "seller", "quality_score", "connector", "images", "created_at"})
		for page := 1; page <= 200; page++ {
			list, total, err := s.products.List(ctx, tenantID, f)
			if err != nil {
				return err
			}
			for _, p := range list {
				imgs := make([]string, 0, len(p.Images))
				for _, img := range p.Images {
					imgs = append(imgs, img.URL)
				}
				_ = w.Write([]string{p.ID, p.Title, p.SKU, p.ExternalProductID, p.SourceURL,
					fmtFloat(p.Price), fmtFloat(p.OriginalPrice), fmtFloat(p.DiscountPct), p.Currency,
					fmtInt(p.Stock), p.StockStatus, p.BrandName, p.CategoryName, p.SellerName,
					strconv.Itoa(p.QualityScore), p.ConnectorKey, strings.Join(imgs, "|"), p.CreatedAt.Format(time.RFC3339)})
				rows++
			}
			if page*f.PerPage >= total || len(list) == 0 {
				break
			}
			f.Page++
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
	} else {
		out.WriteString("[")
		first := true
		for page := 1; page <= 200; page++ {
			list, total, err := s.products.List(ctx, tenantID, f)
			if err != nil {
				return err
			}
			for _, p := range list {
				if !first {
					out.WriteString(",")
				}
				first = false
				b, _ := json.Marshal(p)
				out.Write(b)
				rows++
			}
			if page*f.PerPage >= total || len(list) == 0 {
				break
			}
			f.Page++
		}
		out.WriteString("]")
	}
	ext := "csv"
	if format == "json" {
		ext = "json"
	}
	path, size, err := s.store.Save(tenantID, "exports", exportID+"."+ext, bytes.NewReader(out.Bytes()))
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE exports SET status='failed', error=?, finished_at=UTC_TIMESTAMP(3) WHERE id=?`, truncate(err.Error(), 500), exportID)
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE exports SET status='completed', row_count=?, file_path=?, file_size=?,
		expires_at=DATE_ADD(UTC_TIMESTAMP(3), INTERVAL 7 DAY), finished_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`,
		rows, path, size, tenantID, exportID)
	if err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'export','Export ready',?, 'success', UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, fmt.Sprintf("%d products exported to %s.", rows, format))
	return nil
}

func (s *Service) GetExport(ctx context.Context, tenantID, id string) (*Export, error) {
	var e Export
	var rawFilters []byte
	var errText sql.NullString
	var expires, finished sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, format, status, row_count, file_size, filters, error, expires_at, created_at, finished_at
		FROM exports WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&e.ID, &e.Format, &e.Status, &e.RowCount, &e.FileSize, &rawFilters, &errText, &expires, &e.CreatedAt, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("export")
	}
	if err != nil {
		return nil, err
	}
	e.Error = errText.String
	if len(rawFilters) > 0 {
		var v any
		if json.Unmarshal(rawFilters, &v) == nil {
			e.Filters = v
		}
	}
	if expires.Valid {
		t := expires.Time
		e.ExpiresAt = &t
	}
	if finished.Valid {
		t := finished.Time
		e.FinishedAt = &t
	}
	return &e, nil
}

func (s *Service) ExportFile(ctx context.Context, tenantID, id string) (*Export, *storage.File, error) {
	e, err := s.GetExport(ctx, tenantID, id)
	if err != nil {
		return nil, nil, err
	}
	if e.Status != "completed" {
		return nil, nil, apperr.New(409, "export_not_ready", "Export is not ready for download")
	}
	var path string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(file_path,'') FROM exports WHERE tenant_id=? AND id=?`, tenantID, id).Scan(&path); err != nil {
		return nil, nil, err
	}
	f, err := s.store.Open(path)
	if err != nil {
		return nil, nil, apperr.New(410, "export_expired", "Export file is no longer available")
	}
	info, _ := f.Stat()
	return e, &storage.File{File: f, Name: filepathBase(path), Size: info.Size(), ModTime: info.ModTime()}, nil
}

func (s *Service) ListExports(ctx context.Context, tenantID string, limit, offset int) ([]Export, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exports WHERE tenant_id=?`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, format, status, row_count, file_size, error, expires_at, created_at, finished_at
		FROM exports WHERE tenant_id=? ORDER BY created_at DESC LIMIT ? OFFSET ?`, tenantID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Export{}
	for rows.Next() {
		var e Export
		var errText sql.NullString
		var expires, finished sql.NullTime
		if err := rows.Scan(&e.ID, &e.Format, &e.Status, &e.RowCount, &e.FileSize, &errText, &expires, &e.CreatedAt, &finished); err != nil {
			return nil, 0, err
		}
		e.Error = errText.String
		if expires.Valid {
			t := expires.Time
			e.ExpiresAt = &t
		}
		if finished.Valid {
			t := finished.Time
			e.FinishedAt = &t
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (s *Service) DeleteExport(ctx context.Context, tenantID, id string) error {
	var path string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(file_path,'') FROM exports WHERE tenant_id=? AND id=?`, tenantID, id).Scan(&path); err != nil {
		return apperr.NotFound("export")
	}
	if path != "" {
		_ = s.store.Delete(path)
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM exports WHERE tenant_id=? AND id=?`, tenantID, id)
	return err
}

// ---------------------------------------------------------------- helpers ---

func fmtFloat(f *float64) string {
	if f == nil {
		return ""
	}
	return strconv.FormatFloat(*f, 'f', -1, 64)
}

func fmtInt(i *int) string {
	if i == nil {
		return ""
	}
	return strconv.Itoa(*i)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func filepathBase(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}
