package catalog

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Admin review of restaurants (E04-S03, doc 05 §2.4, doc 10 §4): the onboarding queue, approve,
// request changes, reject, suspend and reinstate. Ops and super admins only, within their city
// scope. Approve, suspend and reinstate need a recent step-up. Every decision is audited in the
// same transaction as the change.

// Reason codes for reject and suspend (doc 05 §2.4). OTHER needs a note.
var (
	rejectReasons  = []string{"FSSAI_INVALID", "DOCUMENTS_UNCLEAR", "OUTSIDE_SERVICE_AREA", "DUPLICATE", "RESTRICTED_ITEMS", "OTHER"}
	suspendReasons = []string{"FSSAI_EXPIRED", "FOOD_SAFETY", "FRAUD", "POLICY_VIOLATION", "QUALITY", "OTHER"}
)

// reviewRoles may review and act on restaurants.
var reviewRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps}

// AdminRestaurant is the admin view of a restaurant or application.
type AdminRestaurant struct {
	ID                 uuid.UUID         `json:"id"`
	Name               string            `json:"name"`
	NameI18n           map[string]string `json:"nameI18n"`
	Slug               string            `json:"slug"`
	Status             string            `json:"status"`
	StatusReason       *string           `json:"statusReason"`
	ReviewNote         *string           `json:"reviewNote"`
	CityID             uuid.UUID         `json:"cityId"`
	ZoneID             *uuid.UUID        `json:"zoneId"`
	DietType           string            `json:"dietType"`
	CuisineCodes       []string          `json:"cuisineCodes"`
	LegalName          *string           `json:"legalName"`
	Phone              string            `json:"phone"`
	AddressLine        string            `json:"addressLine"`
	PinCode            string            `json:"pinCode"`
	FSSAILicenseNo     *string           `json:"fssaiLicenseNo"`
	FSSAIValidUntil    *string           `json:"fssaiValidUntil"`
	AgreementVersion   *string           `json:"agreementVersion"`
	SubmittedAt        *time.Time        `json:"submittedAt"`
	ApprovedAt         *time.Time        `json:"approvedAt"`
	AcceptingOrders    bool              `json:"acceptingOrders"`
	MaxDeliveryRadiusM int               `json:"maxDeliveryRadiusM"`
	MenuItems          int               `json:"menuItems"`
	Owner              *OwnerRef         `json:"owner"`
	Version            int               `json:"version"`
	CreatedAt          time.Time         `json:"createdAt"`
	Logo               *files.Image      `json:"logo"`
	Cover              *files.Image      `json:"cover"`
	// KYCDocuments is filled on the detail view only.
	KYCDocuments []KYCDocument `json:"kycDocuments,omitempty"`

	logoID, coverID *uuid.UUID
}

// OwnerRef names a restaurant's owner for ops.
type OwnerRef struct {
	UserID uuid.UUID `json:"userId"`
	Name   *string   `json:"name"`
	Phone  *string   `json:"phone"`
}

// AdminPage is a cursor page of restaurants.
type AdminPage struct {
	Items      []AdminRestaurant
	NextOffset int // -1 when there are no more
}

// AdminFilter narrows the admin list.
type AdminFilter struct {
	Statuses []string
	Query    string
	Offset   int
	Limit    int
}

// AdminPatch is adminUpdateRestaurant's body.
type AdminPatch struct {
	MaxDeliveryRadiusM *int       `json:"maxDeliveryRadiusM"`
	ZoneID             *uuid.UUID `json:"zoneId"`
}

const adminColumns = `r.id, r.name, r.slug, r.status, r.status_reason, r.review_note, r.city_id, r.zone_id, r.diet_type,
	coalesce((SELECT array_agg(c.code ORDER BY rc.is_primary DESC, c.code) FROM restaurant_cuisines rc
	            JOIN cuisines c ON c.id = rc.cuisine_id WHERE rc.restaurant_id = r.id), '{}'),
	r.legal_name, coalesce(r.phone_e164, ''), r.address_line, r.pin_code, r.fssai_license_no, r.fssai_valid_until,
	r.agreement_version, r.submitted_at, r.approved_at, r.accepting_orders, r.max_delivery_radius_m,
	(SELECT count(*) FROM menu_items mi WHERE mi.restaurant_id = r.id AND mi.archived_at IS NULL),
	o.user_id, u.full_name, u.phone_e164, r.version, r.created_at, r.name_i18n, r.logo_file_id, r.cover_file_id`

const adminFrom = ` FROM restaurants r
	LEFT JOIN LATERAL (SELECT user_id FROM restaurant_users WHERE restaurant_id = r.id AND role = 'RESTAURANT_OWNER'
	                    AND status = 'ACTIVE' ORDER BY created_at LIMIT 1) o ON true
	LEFT JOIN users u ON u.id = o.user_id`

func scanAdmin(row scanner) (AdminRestaurant, error) {
	var (
		a          AdminRestaurant
		i18n       []byte
		validUntil *time.Time
		ownerID    *uuid.UUID
		ownerName  *string
		ownerPhone *string
	)
	err := row.Scan(&a.ID, &a.Name, &a.Slug, &a.Status, &a.StatusReason, &a.ReviewNote, &a.CityID, &a.ZoneID, &a.DietType,
		&a.CuisineCodes, &a.LegalName, &a.Phone, &a.AddressLine, &a.PinCode, &a.FSSAILicenseNo, &validUntil,
		&a.AgreementVersion, &a.SubmittedAt, &a.ApprovedAt, &a.AcceptingOrders, &a.MaxDeliveryRadiusM, &a.MenuItems,
		&ownerID, &ownerName, &ownerPhone, &a.Version, &a.CreatedAt, &i18n, &a.logoID, &a.coverID)
	if err != nil {
		return a, err
	}
	a.NameI18n = i18nMap(i18n)
	if validUntil != nil {
		v := validUntil.Format(time.DateOnly)
		a.FSSAIValidUntil = &v
	}
	if ownerID != nil {
		a.Owner = &OwnerRef{UserID: *ownerID, Name: ownerName, Phone: ownerPhone}
	}
	return a, nil
}

func reviewer(p *auth.Principal) error {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(reviewRoles...) {
		return apperr.Forbidden(apperr.CodeForbidden, "Only ops can review restaurants.")
	}
	return nil
}

// AdminList returns restaurants by status, oldest submission first, within the admin's cities.
func (s *service) AdminList(ctx context.Context, p *auth.Principal, f AdminFilter) (AdminPage, error) {
	if err := reviewer(p); err != nil {
		return AdminPage{}, err
	}
	for _, st := range f.Statuses {
		if !slices.Contains([]string{StatusDraft, StatusSubmitted, StatusChangesRequested, StatusRejected, StatusActive,
			StatusSuspended, StatusOffboarded}, st) {
			return AdminPage{}, fieldErr("status", "INVALID_ENUM", st+" is not a restaurant status")
		}
	}
	var scopes []uuid.UUID
	if len(p.CityScopes) > 0 {
		scopes = p.CityScopes
	}
	q := strings.TrimSpace(f.Query)
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+adminColumns+adminFrom+`
		WHERE ($1::text[] IS NULL OR r.status = ANY($1))
		  AND ($2::uuid[] IS NULL OR r.city_id = ANY($2))
		  AND ($3 = '' OR lower(r.name) LIKE '%' || lower($3) || '%' OR r.phone_e164 = $3)
		ORDER BY r.submitted_at NULLS LAST, r.created_at, r.id OFFSET $4 LIMIT $5`,
		nilIfEmpty(f.Statuses), scopes, q, f.Offset, f.Limit+1)
	if err != nil {
		return AdminPage{}, err
	}
	defer rows.Close()
	page := AdminPage{Items: []AdminRestaurant{}, NextOffset: -1}
	for rows.Next() {
		a, err := scanAdmin(rows)
		if err != nil {
			return AdminPage{}, err
		}
		page.Items = append(page.Items, a)
	}
	if err := rows.Err(); err != nil {
		return AdminPage{}, err
	}
	if len(page.Items) > f.Limit {
		page.Items = page.Items[:f.Limit]
		page.NextOffset = f.Offset + f.Limit
	}
	rows.Close()
	return page, s.adminImages(ctx, page.Items)
}

// adminImages fills the logo and cover of each restaurant.
func (s *service) adminImages(ctx context.Context, items []AdminRestaurant) error {
	var ids []uuid.UUID
	for _, a := range items {
		ids = appendID(appendID(ids, a.logoID), a.coverID)
	}
	images, err := s.publicImages(ctx, ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].Logo, items[i].Cover = files.Ref(images, items[i].logoID), files.Ref(images, items[i].coverID)
	}
	return nil
}

func nilIfEmpty(v []string) []string {
	if len(v) == 0 {
		return nil
	}
	return v
}

// AdminGet returns one restaurant in the admin's city scope.
func (s *service) AdminGet(ctx context.Context, p *auth.Principal, id uuid.UUID) (AdminRestaurant, error) {
	if err := reviewer(p); err != nil {
		return AdminRestaurant{}, err
	}
	a, err := s.adminLoad(ctx, s.deps.Pool, p, id)
	if err != nil {
		return a, err
	}
	one := []AdminRestaurant{a}
	if err := s.adminImages(ctx, one); err != nil {
		return a, err
	}
	a = one[0]
	a.KYCDocuments, err = kycDocs(ctx, s.deps.Pool, id)
	return a, err
}

func (s *service) adminLoad(ctx context.Context, q db.Querier, p *auth.Principal, id uuid.UUID) (AdminRestaurant, error) {
	a, err := scanAdmin(q.QueryRow(ctx, `SELECT `+adminColumns+adminFrom+` WHERE r.id = $1`, id))
	if db.IsNoRows(err) || (err == nil && !p.InCityScope(a.CityID)) {
		return AdminRestaurant{}, apperr.NotFound("Restaurant not found.")
	}
	return a, err
}

// adminAction runs one review decision: it locks the restaurant, checks scope and the allowed
// starting statuses, applies change and audits it, then returns the updated restaurant.
func (s *service) adminAction(ctx context.Context, p *auth.Principal, id uuid.UUID, action string, stepUp bool, from []string,
	reason string, change func(tx pgx.Tx, a AdminRestaurant) error) (AdminRestaurant, error) {
	if err := reviewer(p); err != nil {
		return AdminRestaurant{}, err
	}
	if stepUp {
		ident, err := s.identity()
		if err != nil {
			return AdminRestaurant{}, err
		}
		if err := ident.RequireStepUp(ctx, p); err != nil {
			return AdminRestaurant{}, err
		}
	}
	var out AdminRestaurant
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM restaurants WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		a, err := s.adminLoad(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if !slices.Contains(from, a.Status) {
			return apperr.Conflict(apperr.CodeConflict, "This restaurant is "+strings.ToLower(a.Status)+".").With("currentStatus", a.Status)
		}
		if err := change(tx, a); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE restaurants SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		after, err := s.adminLoad(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service); ok {
			roles := make([]string, len(p.Roles))
			for i, r := range p.Roles {
				roles[i] = string(r)
			}
			if err := audit.Record(ctx, tx, adminaudit.Entry{
				OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
				SessionID: p.SessionID, RequestID: obs.RequestID(ctx), CityID: a.CityID, Action: action,
				ResourceType: "restaurant", ResourceID: id, Outcome: adminaudit.OutcomeSuccess, Reason: reason,
				Changes:        jsonRaw(map[string]any{"status": map[string]string{"from": a.Status, "to": after.Status}}),
				RetentionClass: adminaudit.RetentionOps2Y,
			}); err != nil {
				return err
			}
		}
		out = after
		return nil
	})
	if err != nil {
		return out, err
	}
	one := []AdminRestaurant{out}
	err = s.adminImages(ctx, one)
	return one[0], err
}

// Approve makes a submitted restaurant live and gives its owner the owner role (doc 12 §2.3).
// The outlet still opens for orders only once the owner meets the go-live checklist.
func (s *service) Approve(ctx context.Context, p *auth.Principal, id uuid.UUID) (AdminRestaurant, error) {
	now := s.deps.Clock.Now()
	return s.adminAction(ctx, p, id, "restaurant.approve", true, []string{StatusSubmitted}, "",
		func(tx pgx.Tx, a AdminRestaurant) error {
			var missing []string
			if a.FSSAILicenseNo == nil {
				missing = append(missing, "FSSAI_LICENSE_NO")
			}
			if a.FSSAIValidUntil == nil || *a.FSSAIValidUntil <= now.Format(time.DateOnly) {
				missing = append(missing, "FSSAI_VALID_UNTIL")
			}
			if a.ZoneID == nil {
				missing = append(missing, "ZONE")
			}
			if a.Owner == nil {
				missing = append(missing, "OWNER")
			}
			docs, err := missingDocs(ctx, tx, id, KYCApproved)
			if err != nil {
				return err
			}
			missing = append(missing, docs...)
			if len(missing) > 0 {
				return apperr.Unprocessable(apperr.CodeKYCIncomplete, "This application is not ready to approve.").With("missing", missing)
			}
			ident, err := s.identity()
			if err != nil {
				return err
			}
			roleID, err := ident.GrantRestaurantRole(ctx, tx, a.Owner.UserID, id, auth.RoleRestaurantOwner, p.UserID)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE restaurant_users SET user_role_id = $3
				WHERE restaurant_id = $1 AND user_id = $2 AND status = 'ACTIVE'`, id, a.Owner.UserID, roleID); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE restaurants SET status = 'ACTIVE', approved_at = $2, approved_by = $3,
				status_reason = NULL, review_note = NULL, accepting_orders = false WHERE id = $1`, id, now, p.UserID)
			return err
		})
}

func checkNote(field, note string, min int) (string, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < min || n > 500 {
		if min == 0 {
			return "", fieldErr(field, "TOO_LONG", "use at most 500 characters")
		}
		return "", fieldErr(field, "OUT_OF_RANGE", "use 3 to 500 characters")
	}
	return note, nil
}

func checkReason(code, note string, allowed []string) (string, error) {
	if !slices.Contains(allowed, code) {
		return "", fieldErr("reasonCode", "INVALID_ENUM", "must be one of "+strings.Join(allowed, ", "))
	}
	note, err := checkNote("note", note, 0)
	if err != nil {
		return "", err
	}
	if code == "OTHER" && note == "" {
		return "", fieldErr("note", "REQUIRED", "explain the reason")
	}
	return note, nil
}

func nilIfBlank(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// RequestChanges sends a submitted application back to the applicant with a note.
func (s *service) RequestChanges(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (AdminRestaurant, error) {
	note, err := checkNote("reason", reason, 3)
	if err != nil {
		return AdminRestaurant{}, err
	}
	return s.adminAction(ctx, p, id, "restaurant.request_changes", false, []string{StatusSubmitted}, note,
		func(tx pgx.Tx, _ AdminRestaurant) error {
			_, err := tx.Exec(ctx, `UPDATE restaurants SET status = 'CHANGES_REQUESTED', review_note = $2 WHERE id = $1`, id, note)
			return err
		})
}

// Reject closes an application for good.
func (s *service) Reject(ctx context.Context, p *auth.Principal, id uuid.UUID, code, note string) (AdminRestaurant, error) {
	note, err := checkReason(code, note, rejectReasons)
	if err != nil {
		return AdminRestaurant{}, err
	}
	return s.adminAction(ctx, p, id, "restaurant.reject", false, []string{StatusSubmitted, StatusChangesRequested}, code,
		func(tx pgx.Tx, _ AdminRestaurant) error {
			_, err := tx.Exec(ctx, `UPDATE restaurants SET status = 'REJECTED', status_reason = $2, review_note = $3 WHERE id = $1`,
				id, code, nilIfBlank(note))
			return err
		})
}

// Suspend stops a live restaurant: it takes no orders and its owner cannot reopen it.
func (s *service) Suspend(ctx context.Context, p *auth.Principal, id uuid.UUID, code, note string) (AdminRestaurant, error) {
	note, err := checkReason(code, note, suspendReasons)
	if err != nil {
		return AdminRestaurant{}, err
	}
	return s.adminAction(ctx, p, id, "restaurant.suspend", true, []string{StatusActive}, code,
		func(tx pgx.Tx, _ AdminRestaurant) error {
			_, err := tx.Exec(ctx, `UPDATE restaurants SET status = 'SUSPENDED', status_reason = $2, review_note = $3,
				accepting_orders = false, paused_until = NULL WHERE id = $1`, id, code, nilIfBlank(note))
			return err
		})
}

// Reinstate brings a suspended restaurant back. It stays closed until its owner opens it.
func (s *service) Reinstate(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (AdminRestaurant, error) {
	note, err := checkNote("reason", reason, 3)
	if err != nil {
		return AdminRestaurant{}, err
	}
	now := s.deps.Clock.Now()
	return s.adminAction(ctx, p, id, "restaurant.reinstate", true, []string{StatusSuspended}, note,
		func(tx pgx.Tx, a AdminRestaurant) error {
			if a.FSSAIValidUntil == nil || *a.FSSAIValidUntil <= now.Format(time.DateOnly) {
				return apperr.Unprocessable(apperr.CodeKYCIncomplete, "The FSSAI licence has expired.").With("missing", []string{"FSSAI_VALID_UNTIL"})
			}
			_, err := tx.Exec(ctx, `UPDATE restaurants SET status = 'ACTIVE', status_reason = NULL, review_note = NULL WHERE id = $1`, id)
			return err
		})
}

// AdminUpdate sets the admin-only fields: the delivery radius cap and the zone (If-Match).
func (s *service) AdminUpdate(ctx context.Context, p *auth.Principal, id uuid.UUID, ifMatch int, patch AdminPatch) (AdminRestaurant, error) {
	if patch.MaxDeliveryRadiusM == nil && patch.ZoneID == nil {
		return AdminRestaurant{}, fieldErr("body", "EMPTY_PATCH", "change at least one field")
	}
	if r := patch.MaxDeliveryRadiusM; r != nil && (*r < 500 || *r > 15000) {
		return AdminRestaurant{}, fieldErr("maxDeliveryRadiusM", "OUT_OF_RANGE", "must be 500 to 15000 metres")
	}
	all := []string{StatusDraft, StatusSubmitted, StatusChangesRequested, StatusActive, StatusSuspended}
	return s.adminAction(ctx, p, id, "restaurant.update", false, all, "",
		func(tx pgx.Tx, a AdminRestaurant) error {
			if a.Version != ifMatch {
				return apperr.PreconditionFailed(a.Version)
			}
			if patch.ZoneID != nil {
				var ok bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM zones WHERE id = $1 AND city_id = $2 AND status = 'ACTIVE')`,
					*patch.ZoneID, a.CityID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return fieldErr("zoneId", "UNKNOWN_ZONE", "pick an active zone in the restaurant's city")
				}
			}
			_, err := tx.Exec(ctx, `UPDATE restaurants SET max_delivery_radius_m = coalesce($2, max_delivery_radius_m),
				zone_id = coalesce($3, zone_id) WHERE id = $1`, id, patch.MaxDeliveryRadiusM, patch.ZoneID)
			return err
		})
}
