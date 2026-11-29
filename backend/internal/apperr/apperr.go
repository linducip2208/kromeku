// Package apperr defines transport-agnostic application errors.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
	Details any    `json:"details,omitempty"`
	Err     error  `json:"-"`
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Err }

func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func WithDetails(e *Error, details any) *Error {
	e.Details = details
	return e
}

func Wrap(err error, status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message, Err: err}
}

var (
	ErrUnauthorized    = New(http.StatusUnauthorized, "unauthorized", "Authentication required")
	ErrForbidden       = New(http.StatusForbidden, "forbidden", "You do not have permission to perform this action")
	ErrNotFound        = New(http.StatusNotFound, "not_found", "Resource not found")
	ErrConflict        = New(http.StatusConflict, "conflict", "Resource already exists")
	ErrRateLimited     = New(http.StatusTooManyRequests, "rate_limited", "Too many requests")
	ErrQuotaExceeded   = New(http.StatusPaymentRequired, "quota_exceeded", "Plan quota exceeded")
	ErrPayloadTooLarge = New(http.StatusRequestEntityTooLarge, "payload_too_large", "Request payload is too large")
)

// NotFound builds a 404 for a domain entity.
func NotFound(entity string) *Error {
	return New(http.StatusNotFound, "not_found", entity+" not found")
}

func Validation(fields map[string]string) *Error {
	return &Error{
		Status:  http.StatusUnprocessableEntity,
		Code:    "validation_error",
		Message: "One or more fields are invalid",
		Details: fields,
	}
}

func InvalidField(field, message string) *Error {
	return Validation(map[string]string{field: message})
}

// As extracts an *Error from err.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}
