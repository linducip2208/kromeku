package billing

import (
	"io"
	"net/http"

	"universalscraper/internal/apperr"
)

func readLimited(r *http.Request, max int64) ([]byte, error) {
	if r.Body == nil {
		return nil, apperr.New(http.StatusBadRequest, "invalid_webhook", "Request body is required")
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		return nil, apperr.New(http.StatusBadRequest, "invalid_webhook", "Could not read request body")
	}
	if int64(len(b)) > max {
		return nil, apperr.ErrPayloadTooLarge
	}
	return b, nil
}
