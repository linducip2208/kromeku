// Package httpx contains JSON transport helpers shared by all handlers.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"universalscraper/internal/apperr"
)

type Meta struct {
	RequestID  string      `json:"request_id,omitempty"`
	Pagination *Pagination `json:"pagination,omitempty"`
}

type Pagination struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
}

type envelope struct {
	Data  any      `json:"data"`
	Meta  *Meta    `json:"meta,omitempty"`
	Error *errBody `json:"error,omitempty"`
}

type errBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

type ctxKeyRequestID struct{}

// WithRequestID attaches a request id to the context.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKeyRequestID{}, id)
}

func RequestID(r *http.Request) string {
	if v, ok := r.Context().Value(ctxKeyRequestID{}).(string); ok {
		return v
	}
	return ""
}

func OK(w http.ResponseWriter, r *http.Request, data any, meta *Meta) {
	writeJSON(w, http.StatusOK, envelope{Data: data, Meta: withRID(meta, r)})
}

func Created(w http.ResponseWriter, r *http.Request, data any) {
	writeJSON(w, http.StatusCreated, envelope{Data: data, Meta: withRID(nil, r)})
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

func Fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg, details := http.StatusInternalServerError, "internal_error", "An unexpected error occurred", any(nil)
	if e, ok := apperr.As(err); ok {
		status = e.Status
		code = e.Code
		msg = e.Message
		details = e.Details
	}
	writeJSON(w, status, envelope{Error: &errBody{Code: code, Message: msg, Details: details, RequestID: RequestID(r)}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if status == http.StatusNoContent {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(body)
}

func withRID(m *Meta, r *http.Request) *Meta {
	rid := RequestID(r)
	if m == nil {
		if rid == "" {
			return nil
		}
		return &Meta{RequestID: rid}
	}
	if m.RequestID == "" {
		m.RequestID = rid
	}
	return m
}

func NewPagination(page, perPage, total int) *Pagination {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 25
	}
	tp := 0
	if total > 0 {
		tp = int(math.Ceil(float64(total) / float64(perPage)))
	}
	return &Pagination{Page: page, PerPage: perPage, Total: total, TotalPages: tp}
}

// ParsePagination reads page/per_page with bounds (1..100).
func ParsePagination(q url.Values) (page, perPage, offset int) {
	page, _ = strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	perPage, _ = strconv.Atoi(q.Get("per_page"))
	if perPage < 1 {
		perPage = 25
	}
	if perPage > 100 {
		perPage = 100
	}
	return page, perPage, (page - 1) * perPage
}

// DecodeJSON strictly decodes a single JSON object with a size limit.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return apperr.New(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return apperr.ErrPayloadTooLarge
		}
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			return apperr.New(http.StatusBadRequest, "invalid_json", "Malformed JSON body")
		}
		if errors.Is(err, io.EOF) {
			return apperr.New(http.StatusBadRequest, "invalid_json", "Request body is required")
		}
		return apperr.New(http.StatusBadRequest, "invalid_json", fmt.Sprintf("Invalid JSON: %v", err))
	}
	if dec.More() {
		return apperr.New(http.StatusBadRequest, "invalid_json", "Request body must contain a single JSON object")
	}
	return nil
}

func QueryInt(q url.Values, key string, def int) int {
	if v := q.Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func QueryFloat(q url.Values, key string) *float64 {
	if v := strings.TrimSpace(q.Get(key)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return &f
		}
	}
	return nil
}

func HasQuery(q url.Values, key string) bool {
	_, ok := q[key]
	return ok
}
