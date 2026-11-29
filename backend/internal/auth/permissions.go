package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"universalscraper/internal/apperr"
)

// Permission keys are the single authorization vocabulary used by interactive
// sessions, API keys and extension tokens. They intentionally reuse the scope
// names that the product handlers already enforce.
const (
	PermProductsRead    = "products:read"
	PermProductsWrite   = "products:write"
	PermExtractionsRead = "extractions:read"
	PermExtractionsWrit = "extractions:write"
	PermSourcesRead     = "sources:read"
	PermSourcesWrite    = "sources:write"
	PermAnalyticsRead   = "analytics:read"
	PermImportsRead     = "imports:read"
	PermImportsWrite    = "imports:write"
	PermExportsRead     = "exports:read"
	PermExportsWrite    = "exports:write"
	PermCommerceRead    = "commerce:read"
	PermCommerceWrite   = "commerce:write"
	PermPublishExecute  = "publish:execute"
	PermPublishApprove  = "publish:approve"
	PermStoresManage    = "stores:manage"
	PermUsersManage     = "users:manage"
	PermBillingManage   = "billing:manage"
	PermAPIKeysManage   = "api_keys:manage"
	PermSettingsManage  = "settings:manage"
	PermAuditRead       = "audit:read"
	PermPlanningRead    = "planning:read"
	PermPlanningWrite   = "planning:write"
	PermExtensionBeat   = "extension:heartbeat"
)

// Permission describes one entry in the permission catalogue shown in the UI.
type Permission struct {
	Key         string `json:"key"`
	Group       string `json:"group"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// PermissionCatalog is the complete list a tenant may grant to a role.
func PermissionCatalog() []Permission {
	return []Permission{
		{PermProductsRead, "Catalog", "View products", "Read the normalized catalog, prices and history."},
		{PermProductsWrite, "Catalog", "Edit products", "Create, edit, merge and delete products."},
		{PermExtractionsRead, "Scraping", "View jobs", "Read extraction jobs, sessions and results."},
		{PermExtractionsWrit, "Scraping", "Run extraction", "Start and cancel scraping jobs."},
		{PermSourcesRead, "Scraping", "View sources", "Read marketplace sources and extractors."},
		{PermSourcesWrite, "Scraping", "Manage sources", "Create and edit sources and extractors."},
		{PermImportsRead, "Data", "View imports", "Read import history and validation results."},
		{PermImportsWrite, "Data", "Run imports", "Upload CSV/JSON files and import products."},
		{PermExportsRead, "Data", "View exports", "Read and download prepared exports."},
		{PermExportsWrite, "Data", "Create exports", "Prepare new CSV/JSON exports."},
		{PermAnalyticsRead, "Insights", "View analytics", "Read analytics, trends and profit reports."},
		{PermCommerceRead, "Commerce", "View commerce", "Read stores, orders, sales and inventory."},
		{PermCommerceWrite, "Commerce", "Edit commerce", "Create and edit commerce records."},
		{PermPublishExecute, "WooCommerce", "Publish products", "Run preflight and publish products to WooCommerce."},
		{PermPublishApprove, "WooCommerce", "Approve publishing", "Approve publish or price changes prepared by another member."},
		{PermStoresManage, "WooCommerce", "Manage stores", "Add, edit, test and remove WooCommerce stores."},
		{PermPlanningRead, "Planning", "View planning", "Read campaigns, schedules, tasks and pricing rules."},
		{PermPlanningWrite, "Planning", "Edit planning", "Create and edit campaigns, schedules and tasks."},
		{PermUsersManage, "Administration", "Manage members", "Invite, edit and disable workspace members."},
		{PermBillingManage, "Administration", "Manage billing", "Change the plan, pay invoices and cancel renewal."},
		{PermAPIKeysManage, "Administration", "Manage API keys", "Create and revoke API credentials."},
		{PermSettingsManage, "Administration", "Manage settings", "Edit organization profile and workspace settings."},
		{PermAuditRead, "Administration", "View audit log", "Read the workspace audit trail."},
		{PermExtensionBeat, "Extension", "Extension heartbeat", "Use the browser extension with this account."},
	}
}

// DefaultRolePermissions are used when a tenant has not customised a role.
// Admin is explicit (rather than "*") so a tenant can deliberately narrow it.
// Owner is always "*" and cannot be edited.
var DefaultRolePermissions = map[string][]string{
	RoleOwner: {"*"},
	RoleAdmin: {
		PermProductsRead, PermProductsWrite, PermExtractionsRead, PermExtractionsWrit,
		PermSourcesRead, PermSourcesWrite, PermImportsRead, PermImportsWrite,
		PermExportsRead, PermExportsWrite, PermAnalyticsRead, PermCommerceRead, PermCommerceWrite,
		PermPublishExecute, PermPublishApprove, PermStoresManage, PermPlanningRead, PermPlanningWrite,
		PermUsersManage, PermBillingManage, PermAPIKeysManage, PermSettingsManage, PermAuditRead,
		PermExtensionBeat,
	},
	RoleManager: {
		PermProductsRead, PermProductsWrite, PermExtractionsRead, PermExtractionsWrit,
		PermSourcesRead, PermSourcesWrite, PermImportsRead, PermImportsWrite,
		PermExportsRead, PermExportsWrite, PermAnalyticsRead, PermCommerceRead, PermCommerceWrite,
		PermPlanningRead, PermPlanningWrite, PermExtensionBeat,
	},
	RoleAnalyst: {
		PermProductsRead, PermExtractionsRead, PermExtractionsWrit, PermSourcesRead,
		PermImportsRead, PermExportsRead, PermExportsWrite, PermAnalyticsRead,
		PermCommerceRead, PermPlanningRead, PermExtensionBeat,
	},
	RoleViewer: {
		PermProductsRead, PermExtractionsRead, PermSourcesRead, PermExportsRead,
		PermAnalyticsRead, PermCommerceRead, PermPlanningRead, PermExtensionBeat,
	},
}

var permissionKeys = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range PermissionCatalog() {
		m[p.Key] = true
	}
	return m
}()

// RoleView is the role row rendered by the access-control screen.
type RoleView struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	IsSystem    bool     `json:"is_system"`
	Editable    bool     `json:"editable"`
	Members     int      `json:"members"`
}

var roleLabels = map[string]string{
	RoleOwner:   "Owner",
	RoleAdmin:   "Admin",
	RoleManager: "Manager",
	RoleAnalyst: "Analyst",
	RoleViewer:  "Viewer",
}

var roleDescriptions = map[string]string{
	RoleOwner:   "Full access. Exactly one owner; transfer ownership instead of editing this role.",
	RoleAdmin:   "Runs the workspace day to day, including billing and members by default.",
	RoleManager: "Operates catalog, scraping and publishing without billing or member access.",
	RoleAnalyst: "Researches and prepares products, review queues and exports.",
	RoleViewer:  "Read-only access to catalog, analytics and commerce data.",
}

type permCacheEntry struct {
	perms []string
	at    time.Time
}

func permCacheKey(tenantID, role string) string { return tenantID + "|" + role }

// RolePermissions resolves the effective permissions for a role. It is cached
// for 30 seconds; callers editing a role invalidate the cache immediately.
func (s *Service) RolePermissions(ctx context.Context, tenantID, role string) ([]string, error) {
	if role == RoleOwner || role == RolePlatformAdmin || tenantID == "" {
		return []string{"*"}, nil
	}
	key := permCacheKey(tenantID, role)
	s.permMu.RLock()
	if e, ok := s.permCache[key]; ok && time.Since(e.at) < 30*time.Second {
		s.permMu.RUnlock()
		return e.perms, nil
	}
	s.permMu.RUnlock()

	perms := defaultPermissions(role)
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT permissions FROM tenant_roles WHERE tenant_id=? AND role_key=?`, tenantID, role).Scan(&raw)
	switch {
	case err == nil:
		var stored []string
		if json.Unmarshal(raw, &stored) == nil {
			perms = sanitizePermissions(stored)
		}
	case errors.Is(err, sql.ErrNoRows):
		// Defaults apply.
	default:
		return nil, err
	}
	s.permMu.Lock()
	s.permCache[key] = permCacheEntry{perms: perms, at: time.Now()}
	s.permMu.Unlock()
	return perms, nil
}

func defaultPermissions(role string) []string {
	if p, ok := DefaultRolePermissions[role]; ok {
		return append([]string{}, p...)
	}
	return []string{}
}

func sanitizePermissions(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "*" || permissionKeys[p] {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// InvalidatePermissions drops cached permissions for one tenant (or all when
// tenantID is empty).
func (s *Service) InvalidatePermissions(tenantID string) {
	s.permMu.Lock()
	defer s.permMu.Unlock()
	if tenantID == "" {
		s.permCache = map[string]permCacheEntry{}
		return
	}
	for k := range s.permCache {
		if strings.HasPrefix(k, tenantID+"|") {
			delete(s.permCache, k)
		}
	}
}

// Roles lists the five built-in roles with effective permissions and member
// counts. Uncustomised roles report the compiled defaults.
func (s *Service) Roles(ctx context.Context, tenantID string) ([]RoleView, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT role_key, name, description, permissions FROM tenant_roles WHERE tenant_id=?`, tenantID)
	if err != nil {
		return nil, err
	}
	type override struct {
		name, description string
		perms             []string
	}
	overrides := map[string]override{}
	for rows.Next() {
		var key, name, desc string
		var raw []byte
		if err := rows.Scan(&key, &name, &desc, &raw); err != nil {
			_ = rows.Close()
			return nil, err
		}
		var perms []string
		_ = json.Unmarshal(raw, &perms)
		overrides[key] = override{name: name, description: desc, perms: sanitizePermissions(perms)}
	}
	_ = rows.Close()

	counts := map[string]int{}
	crows, err := s.db.QueryContext(ctx, `SELECT role, COUNT(*) FROM users WHERE tenant_id=? AND status='active' GROUP BY role`, tenantID)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var role string
		var n int
		if err := crows.Scan(&role, &n); err == nil {
			counts[role] = n
		}
	}
	_ = crows.Close()

	order := []string{RoleOwner, RoleAdmin, RoleManager, RoleAnalyst, RoleViewer}
	out := make([]RoleView, 0, len(order))
	for _, role := range order {
		view := RoleView{
			Key: role, Name: roleLabels[role], Description: roleDescriptions[role],
			Permissions: defaultPermissions(role), IsSystem: true,
			Editable: role != RoleOwner, Members: counts[role],
		}
		if role == RoleOwner {
			view.Permissions = []string{"*"}
		}
		if o, ok := overrides[role]; ok && role != RoleOwner {
			if strings.TrimSpace(o.name) != "" {
				view.Name = o.name
			}
			if strings.TrimSpace(o.description) != "" {
				view.Description = o.description
			}
			view.Permissions = o.perms
		}
		out = append(out, view)
	}
	return out, nil
}

// SetRolePermissions stores a tenant override for one built-in role.
func (s *Service) SetRolePermissions(ctx context.Context, tenantID, role, actorID string, perms []string) (*RoleView, error) {
	if role == RoleOwner || role == RolePlatformAdmin {
		return nil, apperr.New(http.StatusConflict, "role_immutable", "The owner role always has full access and cannot be edited")
	}
	if _, ok := DefaultRolePermissions[role]; !ok {
		return nil, apperr.InvalidField("role", "unknown role")
	}
	clean := sanitizePermissions(perms)
	if len(clean) == 0 {
		return nil, apperr.InvalidField("permissions", "a role needs at least one permission")
	}
	for _, p := range clean {
		if !permissionKeys[p] {
			return nil, apperr.InvalidField("permissions", fmt.Sprintf("unknown permission %q", p))
		}
	}
	raw, _ := json.Marshal(clean)
	_, err := s.db.ExecContext(ctx, `INSERT INTO tenant_roles
		(tenant_id, role_key, name, description, permissions, updated_by, updated_at)
		VALUES (?,?,?,?,?,?,UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE permissions=VALUES(permissions), updated_by=VALUES(updated_by), updated_at=UTC_TIMESTAMP(3)`,
		tenantID, role, roleLabels[role], roleDescriptions[role], string(raw), nullString(actorID))
	if err != nil {
		return nil, err
	}
	s.InvalidatePermissions(tenantID)

	roles, err := s.Roles(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range roles {
		if roles[i].Key == role {
			return &roles[i], nil
		}
	}
	return nil, apperr.NotFound("role")
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
