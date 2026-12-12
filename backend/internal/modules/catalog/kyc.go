// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

// Restaurant KYC documents (E04-S02, 05 §2, 12 §6.2). The owner uploads each document as an image
// (POST /kyc/uploads, re-encoded on completion) and attaches it to the application. Ops review
// each document; viewing one needs a fresh step-up and is audited. Document numbers are stored
// encrypted with only the last four characters in clear.

// KYC document types (restaurant_kyc_documents.doc_type).
const (
	DocFSSAILicense = "FSSAI_LICENSE"
	DocPANCard      = "PAN_CARD"
	DocBankProof    = "BANK_PROOF"
	DocOutletPhoto  = "OUTLET_PHOTO"
)

var kycDocTypes = []string{DocFSSAILicense, "GST_CERTIFICATE", DocPANCard, DocBankProof, "SHOP_ESTABLISHMENT",
	"OWNER_ID_PROOF", "TRADE_LICENSE", "MENU_CARD", DocOutletPhoto}

// requiredKYCDocs must be on file before submit, and approved before ops approve the restaurant:
// FSSAI licence, PAN, bank or UPI proof, and a shop photo (E04-S02). GSTIN and the rest are optional.
var requiredKYCDocs = []string{DocFSSAILicense, DocPANCard, DocBankProof, DocOutletPhoto}

// KYC document statuses.
const (
	KYCPending    = "PENDING"
	KYCApproved   = "APPROVED"
	KYCRejected   = "REJECTED"
	KYCSuperseded = "SUPERSEDED"
)

// KYCDocument is one document as the owner and ops see it. The file itself is never linked; ops
// open it through the audited view.
type KYCDocument struct {
	ID              uuid.UUID  `json:"id"`
	RestaurantID    uuid.UUID  `json:"restaurantId"`
	DocType         string     `json:"docType"`
	FileID          uuid.UUID  `json:"fileId"`
	DocNumberLast4  *string    `json:"docNumberLast4"`
	ValidUntil      *string    `json:"validUntil"`
	Status          string     `json:"status"`
	RejectionReason *string    `json:"rejectionReason"`
	ReviewedAt      *time.Time `json:"reviewedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// KYCInput is the body of an attach request.
type KYCInput struct {
	DocType    string    `json:"docType"`
	FileID     uuid.UUID `json:"fileId"`
	DocNumber  *string   `json:"docNumber"`
	ValidUntil *string   `json:"validUntil"`
}

// KYCDecision is the body of an admin decision.
type KYCDecision struct {
	Decision string  `json:"decision"`
	Reason   *string `json:"reason"`
}

const kycColumns = `id, restaurant_id, doc_type, file_id, doc_number_last4, valid_until, status, rejection_reason,
	reviewed_at, created_at`

func scanKYC(row scanner) (KYCDocument, error) {
	var (
		d     KYCDocument
		until *time.Time
	)
	err := row.Scan(&d.ID, &d.RestaurantID, &d.DocType, &d.FileID, &d.DocNumberLast4, &until, &d.Status,
		&d.RejectionReason, &d.ReviewedAt, &d.CreatedAt)
	if until != nil {
		v := until.Format(time.DateOnly)
		d.ValidUntil = &v
	}
	return d, err
}

// kycDocs lists a restaurant's current documents (superseded ones are history and left out).
func kycDocs(ctx context.Context, q db.Querier, restaurantID uuid.UUID) ([]KYCDocument, error) {
	rows, err := q.Query(ctx, `SELECT `+kycColumns+` FROM restaurant_kyc_documents
		WHERE restaurant_id = $1 AND status <> 'SUPERSEDED' ORDER BY doc_type, created_at DESC`, restaurantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KYCDocument{}
	for rows.Next() {
		d, err := scanKYC(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// missingDocs returns DOC_<TYPE> for each required document without a document in one of the
// given statuses.
func missingDocs(ctx context.Context, q db.Querier, restaurantID uuid.UUID, statuses ...string) ([]string, error) {
	var have []string
	if err := q.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT doc_type), '{}') FROM restaurant_kyc_documents
		WHERE restaurant_id = $1 AND status = ANY($2)`, restaurantID, statuses).Scan(&have); err != nil {
		return nil, err
	}
	var missing []string
	for _, t := range requiredKYCDocs {
		if !slices.Contains(have, t) {
			missing = append(missing, "DOC_"+t)
		}
	}
	return missing, nil
}

func kycAAD(docID uuid.UUID) []byte {
	return []byte("restaurant_kyc_documents.doc_number:" + docID.String())
}

// AttachKYC files an uploaded image as one of the application's KYC documents. A new document
// replaces the pending or approved one of the same type (outlet photos can be several).
func (s *service) AttachKYC(ctx context.Context, userID, restaurantID uuid.UUID, in KYCInput) (KYCDocument, error) {
	now := s.deps.Clock.Now()
	if !slices.Contains(kycDocTypes, in.DocType) {
		return KYCDocument{}, fieldErr("docType", "INVALID_VALUE", "not a restaurant KYC document type")
	}
	if in.FileID == uuid.Nil {
		return KYCDocument{}, fieldErr("fileId", "REQUIRED", "upload the image first")
	}
	var number, last4 *string
	if in.DocNumber != nil {
		n := strings.ToUpper(strings.Join(strings.Fields(*in.DocNumber), ""))
		if n != "" {
			if utf8.RuneCountInString(n) < 4 || len(n) > 40 {
				return KYCDocument{}, fieldErr("docNumber", "OUT_OF_RANGE", "must be 4 to 40 characters")
			}
			l := n[len(n)-4:]
			number, last4 = &n, &l
		}
	}
	var until *time.Time
	if in.ValidUntil != nil && *in.ValidUntil != "" {
		t, err := time.Parse(time.DateOnly, *in.ValidUntil)
		if err != nil {
			return KYCDocument{}, fieldErr("validUntil", "INVALID_DATE", "use YYYY-MM-DD")
		}
		if !t.After(now) {
			return KYCDocument{}, fieldErr("validUntil", "EXPIRED", "this document has already expired")
		}
		until = &t
	}

	fs := files.New(s.deps)
	var out KYCDocument
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if _, err := s.editableApplication(ctx, tx, userID, restaurantID, true); err != nil {
			return err
		}
		f, err := fs.Owned(ctx, tx, userID, in.FileID)
		if err != nil {
			return fieldErr("fileId", "NOT_FOUND", "no such upload")
		}
		if f.Purpose != files.PurposeKYCDoc || f.Status != files.StatusReady {
			return fieldErr("fileId", "NOT_READY", "complete a KYC upload first")
		}
		id := s.deps.IDs.NewID()
		var enc []byte
		var keyID *string
		if number != nil {
			ct, kid, err := s.deps.Fields.Encrypt([]byte(*number), kycAAD(id))
			if err != nil {
				return err
			}
			enc, keyID = ct, &kid
		}
		if in.DocType != DocOutletPhoto {
			if _, err := tx.Exec(ctx, `UPDATE restaurant_kyc_documents SET status = 'SUPERSEDED'
				WHERE restaurant_id = $1 AND doc_type = $2 AND status IN ('PENDING','APPROVED')`, restaurantID, in.DocType); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO restaurant_kyc_documents (id, restaurant_id, doc_type, file_id,
			doc_number_enc, doc_number_last4, pii_key_id, valid_until, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9)`,
			id, restaurantID, in.DocType, in.FileID, enc, last4, keyID, until, now)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "This upload is already filed as a document.")
		}
		if err != nil {
			return err
		}
		out, err = scanKYC(tx.QueryRow(ctx, `SELECT `+kycColumns+` FROM restaurant_kyc_documents WHERE id = $1`, id))
		return err
	})
	return out, err
}

// PartnerKYC lists the owner's documents for a restaurant they own, in any status.
func (s *service) PartnerKYC(ctx context.Context, userID, restaurantID uuid.UUID) ([]KYCDocument, error) {
	m, err := s.member(ctx, s.deps.Pool, userID, restaurantID, false)
	if err != nil {
		return nil, err
	}
	if err := requireOwner(m); err != nil {
		return nil, err
	}
	return kycDocs(ctx, s.deps.Pool, restaurantID)
}

// kycViewer reports whether p may see documents of docType: ops (city-scoped) and super admins
// see all, finance only bank proof, support none (12 §6.2).
func kycViewer(p *auth.Principal, docType string) bool {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return false
	}
	if p.HasRole(auth.RoleAdminSuper, auth.RoleAdminOps) {
		return true
	}
	return docType == DocBankProof && p.HasRole(auth.RoleAdminFinance)
}

// adminKYC loads a document with its restaurant's city; out of scope reads as not found.
func (s *service) adminKYC(ctx context.Context, q db.Querier, p *auth.Principal, docID uuid.UUID, lock bool) (KYCDocument, uuid.UUID, error) {
	sql := `SELECT ` + kycColumns + `, (SELECT city_id FROM restaurants WHERE id = restaurant_id)
		FROM restaurant_kyc_documents WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var (
		d     KYCDocument
		until *time.Time
		city  uuid.UUID
	)
	err := q.QueryRow(ctx, sql, docID).Scan(&d.ID, &d.RestaurantID, &d.DocType, &d.FileID, &d.DocNumberLast4, &until,
		&d.Status, &d.RejectionReason, &d.ReviewedAt, &d.CreatedAt, &city)
	if db.IsNoRows(err) || (err == nil && (!p.InCityScope(city) || !kycViewer(p, d.DocType))) {
		return KYCDocument{}, uuid.Nil, apperr.NotFound("Document not found.")
	}
	if until != nil {
		v := until.Format(time.DateOnly)
		d.ValidUntil = &v
	}
	return d, city, err
}

// KYCFile is an open document stream for the audited view.
type KYCFile struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

// ViewKYC opens a document image for an admin after a fresh step-up, writing the audit entry
// before any byte is sent.
func (s *service) ViewKYC(ctx context.Context, p *auth.Principal, docID uuid.UUID) (KYCFile, error) {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return KYCFile{}, apperr.Forbidden(apperr.CodeForbidden, "Only ops can view KYC documents.")
	}
	ident, err := s.identity()
	if err != nil {
		return KYCFile{}, err
	}
	if err := ident.RequireStepUp(ctx, p); err != nil {
		return KYCFile{}, err
	}
	fs := files.New(s.deps)
	var f files.File
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, city, err := s.adminKYC(ctx, tx, p, docID, false)
		if err != nil {
			return err
		}
		if f, err = fs.Get(ctx, tx, d.FileID); err != nil {
			return err
		}
		return s.auditKYC(ctx, tx, p, city, d, "kyc.view", "", nil)
	})
	if err != nil {
		return KYCFile{}, err
	}
	body, err := fs.Open(ctx, f)
	if err != nil {
		return KYCFile{}, err
	}
	return KYCFile{Body: body, ContentType: f.ContentType, Size: f.SizeBytes}, nil
}

// DecideKYC approves or rejects a pending document (ops and super admins; audited).
func (s *service) DecideKYC(ctx context.Context, p *auth.Principal, docID uuid.UUID, in KYCDecision) (KYCDocument, error) {
	if err := reviewer(p); err != nil {
		return KYCDocument{}, err
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
	}
	switch in.Decision {
	case KYCApproved:
	case KYCRejected:
		if utf8.RuneCountInString(reason) < 5 {
			return KYCDocument{}, fieldErr("reason", "REQUIRED", "say what is wrong so the owner can fix it")
		}
	default:
		return KYCDocument{}, fieldErr("decision", "INVALID_VALUE", "must be APPROVED or REJECTED")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return KYCDocument{}, fieldErr("reason", "TOO_LONG", "at most 500 characters")
	}
	now := s.deps.Clock.Now()
	var out KYCDocument
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, city, err := s.adminKYC(ctx, tx, p, docID, true)
		if err != nil {
			return err
		}
		if d.Status != KYCPending {
			return apperr.Conflict(apperr.CodeConflict, "This document is "+strings.ToLower(d.Status)+".").With("currentStatus", d.Status)
		}
		var rejection *string
		if in.Decision == KYCRejected {
			rejection = &reason
		}
		if _, err := tx.Exec(ctx, `UPDATE restaurant_kyc_documents SET status = $2, reviewed_by = $3, reviewed_at = $4,
			rejection_reason = $5 WHERE id = $1`, docID, in.Decision, p.UserID, now, rejection); err != nil {
			return err
		}
		if out, err = scanKYC(tx.QueryRow(ctx, `SELECT `+kycColumns+` FROM restaurant_kyc_documents WHERE id = $1`, docID)); err != nil {
			return err
		}
		action := "kyc.approve"
		if in.Decision == KYCRejected {
			action = "kyc.reject"
		}
		return s.auditKYC(ctx, tx, p, city, out, action, reason,
			map[string]any{"status": map[string]string{"from": d.Status, "to": out.Status}})
	})
	return out, err
}

func (s *service) auditKYC(ctx context.Context, tx pgx.Tx, p *auth.Principal, city uuid.UUID, d KYCDocument,
	action, reason string, changes map[string]any) error {
	audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return apperr.Unavailable(apperr.CodeServiceUnavailable, "The audit log is not available.")
	}
	roles := make([]string, len(p.Roles))
	for i, r := range p.Roles {
		roles[i] = string(r)
	}
	if changes == nil {
		changes = map[string]any{}
	}
	changes["docType"] = d.DocType
	changes["restaurantId"] = d.RestaurantID
	return audit.Record(ctx, tx, adminaudit.Entry{
		OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
		SessionID: p.SessionID, RequestID: obs.RequestID(ctx), CityID: city, Action: action,
		ResourceType: "restaurant_kyc_document", ResourceID: d.ID, Outcome: adminaudit.OutcomeSuccess, Reason: reason,
		Changes: jsonRaw(changes), RetentionClass: adminaudit.RetentionSecurity1Y,
	})
}
