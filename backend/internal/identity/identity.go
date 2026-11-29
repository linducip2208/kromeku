// Package identity carries the authenticated principal through request contexts.
package identity

import (
	"context"

	"universalscraper/internal/apperr"
)

type Principal struct {
	UserID    string   `json:"user_id"`
	TenantID  string   `json:"tenant_id"`
	Email     string   `json:"email"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Scopes    []string `json:"scopes"`
	ActorType string   `json:"actor_type"` // user | api_key | extension
	TokenID   string   `json:"-"`
}

type ctxKey struct{}

func With(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func From(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(*Principal)
	return p, ok && p != nil
}

func Must(ctx context.Context) *Principal {
	if p, ok := From(ctx); ok {
		return p
	}
	panic("identity: no principal in context")
}

// Tenant returns the tenant id, or an error when unauthenticated.
func Tenant(ctx context.Context) (string, error) {
	p, ok := From(ctx)
	if !ok || p.TenantID == "" {
		return "", apperr.ErrUnauthorized
	}
	return p.TenantID, nil
}

func Actor(ctx context.Context) (userID, tenantID, actorType string) {
	if p, ok := From(ctx); ok {
		return p.UserID, p.TenantID, p.ActorType
	}
	return "", "", ""
}

// HasScope reports whether the principal holds scope. Users (interactive
// sessions) always hold "*"; API keys and extension tokens are restricted.
func HasScope(ctx context.Context, scope string) bool {
	p, ok := From(ctx)
	if !ok {
		return false
	}
	for _, s := range p.Scopes {
		if s == "*" || s == scope {
			return true
		}
	}
	return false
}

func HasRole(ctx context.Context, roles ...string) bool {
	p, ok := From(ctx)
	if !ok {
		return false
	}
	for _, r := range roles {
		if p.Role == r || p.Role == "owner" || p.Role == "platform_admin" {
			return true
		}
	}
	return false
}
