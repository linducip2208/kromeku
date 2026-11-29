package worker

import (
	"context"
	"encoding/json"
	"errors"

	"universalscraper/internal/queue"
)

var (
	errWooDisabled       = errors.New("woocommerce publishing is not configured")
	errInvalidWooPayload = errors.New("woocommerce payload missing store_id or product_id")
)

// handleWooPublish publishes one product to one WooCommerce store. The job is
// idempotent: repeat runs update the already mapped remote product instead of
// creating a duplicate.
func (w *Worker) handleWooPublish(ctx context.Context, job *queue.Job) (any, error) {
	if w.woo == nil {
		return nil, errWooDisabled
	}
	var payload struct {
		StoreID   string `json:"store_id"`
		ProductID string `json:"product_id"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, errInvalidWooPayload
	}
	if payload.StoreID == "" || payload.ProductID == "" {
		return nil, errInvalidWooPayload
	}
	res, err := w.woo.Publish(ctx, job.TenantID, payload.StoreID, payload.ProductID, payload.Status)
	if err != nil {
		return nil, err
	}
	return res, nil
}
