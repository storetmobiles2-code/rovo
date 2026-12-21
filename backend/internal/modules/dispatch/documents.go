package dispatch

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
)

// Rider documents (doc 06 §2, 12 §6.2). An applicant uploads each document as a photo
// (POST /kyc/uploads on the rider host, re-encoded on completion) and files it on their
// application while it is APPLIED or CHANGES_REQUESTED. Submitting needs every required document
// on file; ops approve or reject each one, and approving the rider needs them all approved. Ops
// can send an application under review back for changes with a reason the rider sees. Viewing a
// document needs a fresh step-up and is audited. Aadhaar is never collected (R38).

// Rider document types (rider_kyc_documents.doc_type), as /kyc/uploads accepts them.
const (
	DocDrivingLicense = "DRIVING_LICENSE"
	DocVehicleRC      = "VEHICLE_RC"
	DocPANCard        = "PAN_CARD"
	DocOtherOVD       = "OTHER_OVD"
	DocBankProof      = "BANK_PROOF"
	DocSelfie         = "SELFIE"
)

var riderDocTypes = []string{DocDrivingLicense, DocVehicleRC, DocPANCard, DocOtherOVD, DocBankProof, DocSelfie,
	"VEHICLE_INSURANCE", "POLICE_VERIFICATION"}

// Document statuses.
const (
	DocPending    = "PENDING"
	DocApproved   = "APPROVED"
	DocRejected   = "REJECTED"
	DocSuperseded = "SUPERSEDED"
	DocMissing    = "MISSING"
)

// Requirement is one document an applicant must provide. Any of DocTypes meets it. Status is the
// best of the current documents for it: APPROVED, then PENDING, then REJECTED, else MISSING.
type Requirement struct {
	Code     string   `json:"code"`
	DocTypes []string `json:"docTypes"`
	Status   string   `json:"status"`
}

// requirements lists what a rider on vehicleType must provide: a photo of themselves, and for a
// motor vehicle the driving licence and registration certificate, or for a bicycle a photo ID.
func requirements(vehicleType string) []Requirement {
	out := []Requirement{{Code: DocSelfie, DocTypes: []string{DocSelfie}}}
	if slices.Contains(pedalVehicles, vehicleType) {
		return append(out, Requirement{Code: "ID_PROOF", DocTypes: []string{DocPANCard, DocOtherOVD}})
	}
	return append(out,
		Requirement{Code: DocDrivingLicense, DocTypes: []string{DocDrivingLicense}},
		Requirement{Code: DocVehicleRC, DocTypes: []string{DocVehicleRC}})
}

var docRank = map[string]int{DocApproved: 3, DocPending: 2, DocRejected: 1}

// withStatus fills each requirement's status from docs.
func withStatus(reqs []Requirement, docs []RiderDocument) []Requirement {
	for i := range reqs {
		best := DocMissing
		for _, d := range docs {
			if slices.Contains(reqs[i].DocTypes, d.DocType) && docRank[d.Status] > docRank[best] {
				best = d.Status
			}
		}
		reqs[i].Status = best
	}
	return reqs
}

// unmet returns DOC_<CODE> for each requirement not in one of statuses.
func unmet(reqs []Requirement, statuses ...string) []string {
	var out []string
	for _, r := range reqs {
		if !slices.Contains(statuses, r.Status) {
			out = append(out, "DOC_"+r.Code)
		}
	}
	return out
}

// RiderDocument is one document as the rider and ops see it. The file itself is never linked; ops
// open it through the audited view.
type RiderDocument struct {
	ID              uuid.UUID  `json:"id"`
	RiderID         uuid.UUID  `json:"riderId"`
	DocType         string     `json:"docType"`
	FileID          uuid.UUID  `json:"fileId"`
	DocNumberLast4  *string    `json:"docNumberLast4"`
	ValidUntil      *string    `json:"validUntil"`
	Status          string     `json:"status"`
	RejectionReason *string    `json:"rejectionReason"`
	ReviewedAt      *time.Time `json:"reviewedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// Documents is a rider's current documents with what is still needed.
type Documents struct {
	Items        []RiderDocument `json:"items"`
	Requirements []Requirement   `json:"requirements"`
}

// DocumentInput is the body of a file request.
type DocumentInput struct {
	DocType    string    `json:"docType"`
	FileID     uuid.UUID `json:"fileId"`
	DocNumber  *string   `json:"docNumber"`
	ValidUntil *string   `json:"validUntil"`
}

// DocumentDecision is the body of an admin decision.
type DocumentDecision struct {
	Decision string  `json:"decision"`
	Reason   *string `json:"reason"`
}

const docColumns = `id, rider_id, doc_type, file_id, doc_number_last4, valid_until, status, rejection_reason,
	reviewed_at, created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDoc(row rowScanner, extra ...any) (RiderDocument, error) {
	var (
		d     RiderDocument
		until *time.Time
	)
	dest := append([]any{&d.ID, &d.RiderID, &d.DocType, &d.FileID, &d.DocNumberLast4, &until, &d.Status,
		&d.RejectionReason, &d.ReviewedAt, &d.CreatedAt}, extra...)
	err := row.Scan(dest...)
	if until != nil {
		v := until.Format(time.DateOnly)
		d.ValidUntil = &v
	}
	return d, err
}

// documentsOf lists a rider's current documents (superseded ones are history and left out) with
// the requirements for their vehicle.
func documentsOf(ctx context.Context, q db.Querier, riderID uuid.UUID, vehicleType string) (Documents, error) {
	rows, err := q.Query(ctx, `SELECT `+docColumns+` FROM rider_kyc_documents
		WHERE rider_id = $1 AND status <> 'SUPERSEDED' ORDER BY doc_type, created_at DESC`, riderID)
	if err != nil {
		return Documents{}, err
	}
	defer rows.Close()
	out := Documents{Items: []RiderDocument{}}
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return Documents{}, err
		}
		out.Items = append(out.Items, d)
	}
	if err := rows.Err(); err != nil {
		return Documents{}, err
	}
	out.Requirements = withStatus(requirements(vehicleType), out.Items)
	return out, nil
}

func docAAD(docID uuid.UUID) []byte {
	return []byte("rider_kyc_documents.doc_number:" + docID.String())
}

// MyDocuments lists the caller's documents.
func (s *service) MyDocuments(ctx context.Context, userID uuid.UUID) (Documents, error) {
	r, err := s.riderOf(ctx, s.deps.Pool, userID)
	if err != nil {
		return Documents{}, err
	}
	return documentsOf(ctx, s.deps.Pool, r.ID, r.VehicleType)
}

// FileDocument files an uploaded photo as one of the caller's documents. A new document replaces
// the pending or approved one of the same type.
func (s *service) FileDocument(ctx context.Context, userID uuid.UUID, in DocumentInput) (RiderDocument, error) {
	now := s.deps.Clock.Now()
	if !slices.Contains(riderDocTypes, in.DocType) {
		return RiderDocument{}, fieldErr("docType", "INVALID_ENUM", "not a rider document type")
	}
	if in.FileID == uuid.Nil {
		return RiderDocument{}, fieldErr("fileId", "REQUIRED", "upload the photo first")
	}
	var number, last4 *string
	if in.DocNumber != nil && in.DocType != DocSelfie {
		n := strings.ToUpper(strings.Join(strings.Fields(*in.DocNumber), ""))
		if n != "" {
			if utf8.RuneCountInString(n) < 4 || len(n) > 40 {
				return RiderDocument{}, fieldErr("docNumber", "OUT_OF_RANGE", "must be 4 to 40 characters")
			}
			l := n[len(n)-4:]
			number, last4 = &n, &l
		}
	}
	var until *time.Time
	if in.ValidUntil != nil && *in.ValidUntil != "" {
		t, err := time.Parse(time.DateOnly, *in.ValidUntil)
		if err != nil {
			return RiderDocument{}, fieldErr("validUntil", "INVALID_DATE", "use YYYY-MM-DD")
		}
		if !t.After(now) {
			return RiderDocument{}, fieldErr("validUntil", "EXPIRED", "this document has already expired")
		}
		until = &t
	}

	fs := files.New(s.deps)
	var out RiderDocument
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		r, err := s.riderOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM riders WHERE id = $1 FOR UPDATE`, r.ID); err != nil {
			return err
		}
		if r.Status != RiderApplied && r.Status != RiderChangesRequested {
			return apperr.Conflict(apperr.CodeConflict, "Your application is "+humanStatus(r.Status)+", so documents cannot change now.").
				With("riderStatus", r.Status)
		}
		f, err := fs.Owned(ctx, tx, userID, in.FileID)
		if err != nil {
			return fieldErr("fileId", "NOT_FOUND", "no such upload")
		}
		if f.Purpose != files.PurposeKYCDoc || f.Status != files.StatusReady {
			return fieldErr("fileId", "NOT_READY", "complete a document upload first")
		}
		id := s.deps.IDs.NewID()
		var enc []byte
		var keyID *string
		if number != nil {
			ct, kid, err := s.deps.Fields.Encrypt([]byte(*number), docAAD(id))
			if err != nil {
				return err
			}
			enc, keyID = ct, &kid
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_kyc_documents SET status = 'SUPERSEDED'
			WHERE rider_id = $1 AND doc_type = $2 AND status IN ('PENDING','APPROVED')`, r.ID, in.DocType); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO rider_kyc_documents (id, rider_id, doc_type, file_id, doc_number_enc,
			doc_number_last4, pii_key_id, valid_until, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9)`,
			id, r.ID, in.DocType, in.FileID, enc, last4, keyID, until, now)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict(apperr.CodeDuplicate, "This upload is already filed as a document.")
		}
		if err != nil {
			return err
		}
		out, err = scanDoc(tx.QueryRow(ctx, `SELECT `+docColumns+` FROM rider_kyc_documents WHERE id = $1`, id))
		return err
	})
	return out, err
}

// docViewer reports whether p may see documents of docType: ops (city-scoped) and super admins
// see all, finance only bank proof, support none (12 §6.2).
func docViewer(p *auth.Principal, docType string) bool {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return false
	}
	if p.HasRole(opsRoles...) {
		return true
	}
	return docType == DocBankProof && p.HasRole(auth.RoleAdminFinance)
}

// adminDoc loads a document with its rider's city; out of scope reads as not found.
func (s *service) adminDoc(ctx context.Context, q db.Querier, p *auth.Principal, docID uuid.UUID, lock bool) (RiderDocument, uuid.UUID, error) {
	sql := `SELECT ` + docColumns + `, (SELECT city_id FROM riders WHERE id = rider_id)
		FROM rider_kyc_documents WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var city uuid.UUID
	d, err := scanDoc(q.QueryRow(ctx, sql, docID), &city)
	if db.IsNoRows(err) || (err == nil && (!p.InCityScope(city) || !docViewer(p, d.DocType))) {
		return RiderDocument{}, uuid.Nil, apperr.NotFound("Document not found.")
	}
	return d, city, err
}

// DocumentFile is an open document stream for the audited view.
type DocumentFile struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

// ViewDocument opens a document photo for an admin after a fresh step-up, writing the audit
// entry before any byte is sent.
func (s *service) ViewDocument(ctx context.Context, p *auth.Principal, docID uuid.UUID) (DocumentFile, error) {
	if p == nil || p.Audience != auth.AudienceAdmin {
		return DocumentFile{}, apperr.Forbidden(apperr.CodeForbidden, "Only ops can view rider documents.")
	}
	ident, err := s.identity()
	if err != nil {
		return DocumentFile{}, err
	}
	if err := ident.RequireStepUp(ctx, p); err != nil {
		return DocumentFile{}, err
	}
	if _, ok := s.audit(); !ok {
		return DocumentFile{}, apperr.Unavailable(apperr.CodeServiceUnavailable, "The audit log is not available.")
	}
	fs := files.New(s.deps)
	var f files.File
	err = db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, city, err := s.adminDoc(ctx, tx, p, docID, false)
		if err != nil {
			return err
		}
		if f, err = fs.Get(ctx, tx, d.FileID); err != nil {
			return err
		}
		return s.record(ctx, tx, p, city, "rider_kyc.view", "rider_kyc_document", d.ID, "",
			map[string]any{"docType": d.DocType, "riderId": d.RiderID})
	})
	if err != nil {
		return DocumentFile{}, err
	}
	body, err := fs.Open(ctx, f)
	if err != nil {
		return DocumentFile{}, err
	}
	return DocumentFile{Body: body, ContentType: f.ContentType, Size: f.SizeBytes}, nil
}

// DecideDocument approves or rejects a pending document (ops and super admins; audited).
func (s *service) DecideDocument(ctx context.Context, p *auth.Principal, docID uuid.UUID, in DocumentDecision) (RiderDocument, error) {
	if err := opsOnly(p); err != nil {
		return RiderDocument{}, err
	}
	reason := ""
	if in.Reason != nil {
		reason = strings.TrimSpace(*in.Reason)
	}
	switch in.Decision {
	case DocApproved:
	case DocRejected:
		if utf8.RuneCountInString(reason) < 5 {
			return RiderDocument{}, fieldErr("reason", "REQUIRED", "say what is wrong so the rider can fix it")
		}
	default:
		return RiderDocument{}, fieldErr("decision", "INVALID_ENUM", "must be APPROVED or REJECTED")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return RiderDocument{}, fieldErr("reason", "TOO_LONG", "at most 500 characters")
	}
	now := s.deps.Clock.Now()
	var out RiderDocument
	err := db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		d, city, err := s.adminDoc(ctx, tx, p, docID, true)
		if err != nil {
			return err
		}
		if d.Status != DocPending {
			return apperr.Conflict(apperr.CodeConflict, "This document is "+strings.ToLower(d.Status)+".").With("currentStatus", d.Status)
		}
		var rejection *string
		if in.Decision == DocRejected {
			rejection = &reason
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_kyc_documents SET status = $2, reviewed_by = $3, reviewed_at = $4,
			rejection_reason = $5 WHERE id = $1`, docID, in.Decision, p.UserID, now, rejection); err != nil {
			return err
		}
		if out, err = scanDoc(tx.QueryRow(ctx, `SELECT `+docColumns+` FROM rider_kyc_documents WHERE id = $1`, docID)); err != nil {
			return err
		}
		action := "rider_kyc.approve"
		if in.Decision == DocRejected {
			action = "rider_kyc.reject"
		}
		return s.record(ctx, tx, p, city, action, "rider_kyc_document", d.ID, reason, map[string]any{
			"docType": d.DocType, "riderId": d.RiderID,
			"status": map[string]string{"from": d.Status, "to": out.Status},
		})
	})
	return out, err
}

// RequestChanges sends an application under review back to the rider with what to fix. They can
// edit it and file new documents, then submit again.
func (s *service) RequestChanges(ctx context.Context, p *auth.Principal, id uuid.UUID, reason string) (Rider, error) {
	reason, err := trimLen("reason", reason, 5, 500)
	if err != nil {
		return Rider{}, err
	}
	return s.riderAction(ctx, p, id, "rider.request_changes", false, []string{RiderUnderReview}, reason,
		func(tx pgx.Tx, _ Rider) (map[string]any, error) {
			_, err := tx.Exec(ctx, `UPDATE riders SET status = 'CHANGES_REQUESTED', status_reason = $2,
				kyc_status = 'NOT_SUBMITTED' WHERE id = $1`, id, reason)
			return nil, err
		})
}
