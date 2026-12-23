// SPDX-License-Identifier: Apache-2.0

// Package files runs direct-to-storage uploads over the shared file_objects registry (DB-D13,
// E15-S01, 11 §2.3, 12 §6.2). A client asks for an upload, PUTs the bytes straight to object
// storage with the presigned URL, then completes the upload; completion checks what arrived
// against what was declared and only then marks the file READY.
//
// Public images (menu photos, logos, covers) go to the media bucket and are checked but kept as
// uploaded: the client resizes them (08 §6.5, no server image pipeline in V1). KYC documents go
// to a staging key in the private KYC bucket and are re-encoded into their final key, which strips
// EXIF/GPS and anything hidden after the image data.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/idgen"
)

// Purpose is what a file is for (file_objects.purpose).
type Purpose string

// Purposes handled here. The schema lists more (ticket attachments, COD proofs, CSV imports);
// they arrive with the features that use them.
const (
	PurposeMenuImage       Purpose = "MENU_IMAGE"
	PurposeRestaurantLogo  Purpose = "RESTAURANT_LOGO"
	PurposeRestaurantCover Purpose = "RESTAURANT_COVER"
	PurposeKYCDoc          Purpose = "KYC_DOC"
)

// Statuses (file_objects.status).
const (
	StatusPending  = "PENDING_UPLOAD"
	StatusReady    = "READY"
	StatusRejected = "REJECTED"
)

// Visibilities (file_objects.visibility).
const (
	VisibilityPublic  = "PUBLIC_CDN"
	VisibilityPrivate = "PRIVATE"
)

const (
	// UploadTTL is how long a presigned PUT stays valid (11 §2.3).
	UploadTTL = 5 * time.Minute
	// completeWindow is how long after asking for an upload it can still be completed.
	completeWindow = 30 * time.Minute
)

// ImagePurpose reports whether p is one of the image purposes this package handles.
func ImagePurpose(p Purpose) bool {
	switch p {
	case PurposeMenuImage, PurposeRestaurantLogo, PurposeRestaurantCover, PurposeKYCDoc:
		return true
	}
	return false
}

// InitInput describes an upload a client wants to make.
type InitInput struct {
	Purpose     Purpose
	ContentType string
	SizeBytes   int64
	// SHA256 is the optional hex digest of the bytes; when given, completion checks it.
	SHA256 *string
}

// Upload is what the client needs to send the bytes.
type Upload struct {
	FileID        uuid.UUID         `json:"fileId"`
	UploadURL     string            `json:"uploadUrl"`
	UploadMethod  string            `json:"uploadMethod"`
	UploadHeaders map[string]string `json:"uploadHeaders"`
	ExpiresAt     time.Time         `json:"expiresAt"`
}

// File is a registry row as other code sees it.
type File struct {
	ID          uuid.UUID `json:"id"`
	Purpose     Purpose   `json:"purpose"`
	Status      string    `json:"status"`
	ContentType string    `json:"contentType"`
	SizeBytes   int64     `json:"sizeBytes"`
	Width       *int      `json:"width"`
	Height      *int      `json:"height"`
	// URL is the public URL of a READY public image; private files never have one.
	URL     *string    `json:"url"`
	Reason  *string    `json:"rejectionReason,omitempty"`
	OwnerID *uuid.UUID `json:"-"`
	Bucket  string     `json:"-"`
	Key     string     `json:"-"`
}

// Service runs uploads. It is stateless; modules build one from their deps.
type Service struct {
	q           db.Querier
	blob        blob.Store
	clock       clock.Clock
	ids         idgen.Generator
	mediaBucket string
	kycBucket   string
}

// New builds a Service from the shared dependencies.
func New(d *app.Deps) *Service {
	return &Service{q: d.Pool, blob: d.Blob, clock: d.Clock, ids: d.IDs,
		mediaBucket: d.Config.S3.BucketMedia, kycBucket: d.Config.S3.BucketKYC}
}

func fieldErr(field, code, detail string) error {
	return apperr.Validation(apperr.FieldError{Field: field, Code: code, Detail: detail})
}

var extensions = map[string]string{TypeJPEG: "jpg", TypePNG: "png", TypeWebP: "webp"}

// Init registers a pending upload owned by ownerID and returns a presigned PUT for it.
func (s *Service) Init(ctx context.Context, ownerID uuid.UUID, in InitInput) (Upload, error) {
	if !ImagePurpose(in.Purpose) {
		return Upload{}, fieldErr("purpose", "NOT_AVAILABLE", "uploads for this purpose are not available yet")
	}
	ext, ok := extensions[in.ContentType]
	if !ok {
		return Upload{}, fieldErr("contentType", "UNSUPPORTED_TYPE", "upload a JPEG, PNG or WebP image")
	}
	if in.Purpose == PurposeKYCDoc && in.ContentType == TypeWebP {
		// The server re-encodes KYC images and the standard library has no WebP decoder.
		return Upload{}, fieldErr("contentType", "UNSUPPORTED_TYPE", "upload KYC documents as JPEG or PNG")
	}
	if in.SizeBytes < 1 || in.SizeBytes > MaxImageBytes {
		return Upload{}, fieldErr("sizeBytes", "OUT_OF_RANGE", "images must be between 1 byte and 5 MB")
	}
	var digest []byte
	if in.SHA256 != nil && *in.SHA256 != "" {
		d, err := hex.DecodeString(strings.ToLower(*in.SHA256))
		if err != nil || len(d) != sha256.Size {
			return Upload{}, fieldErr("sha256", "INVALID", "must be 64 hex characters")
		}
		digest = d
	}

	now := s.clock.Now()
	id := s.ids.NewID()
	bucket, visibility := s.mediaBucket, VisibilityPublic
	key := fmt.Sprintf("%s/%s/%s.%s", strings.ToLower(string(in.Purpose)), now.Format("2006/01"), id, ext)
	if in.Purpose == PurposeKYCDoc {
		bucket, visibility = s.kycBucket, VisibilityPrivate
		key = fmt.Sprintf("staging/%s.%s", id, ext)
	}
	put, err := s.blob.PresignPut(ctx, blob.PutRequest{Bucket: bucket, Key: key, ContentType: in.ContentType,
		Size: in.SizeBytes, Expiry: UploadTTL})
	if err != nil {
		return Upload{}, apperr.Unavailable(apperr.CodeServiceUnavailable, "Uploads are not available right now.").Wrap(err)
	}
	if _, err := s.q.Exec(ctx, `INSERT INTO file_objects (id, bucket, object_key, purpose, visibility, content_type,
		size_bytes, sha256, owner_user_id, status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'PENDING_UPLOAD', $10)`,
		id, bucket, key, in.Purpose, visibility, in.ContentType, in.SizeBytes, digest, ownerID, now); err != nil {
		return Upload{}, err
	}
	headers := map[string]string{}
	for k := range put.Headers {
		headers[k] = put.Headers.Get(k)
	}
	return Upload{FileID: id, UploadURL: put.URL, UploadMethod: put.Method, UploadHeaders: headers, ExpiresAt: put.Expires}, nil
}

const fileColumns = `id, purpose, status, content_type, size_bytes, width_px, height_px, scan_result, owner_user_id,
	bucket, object_key, visibility, sha256, created_at`

type row struct {
	File
	visibility string
	digest     []byte
	createdAt  time.Time
}

func scanRow(r interface{ Scan(...any) error }) (row, error) {
	var x row
	err := r.Scan(&x.ID, &x.Purpose, &x.Status, &x.ContentType, &x.SizeBytes, &x.Width, &x.Height, &x.Reason,
		&x.OwnerID, &x.Bucket, &x.Key, &x.visibility, &x.digest, &x.createdAt)
	return x, err
}

func (s *Service) withURL(x row) File {
	f := x.File
	if x.Status == StatusReady && x.visibility == VisibilityPublic {
		if u := s.blob.PublicURL(x.Bucket, x.Key); u != "" {
			f.URL = &u
		}
	}
	return f
}

// Get loads a file by id through q (a pool or the caller's transaction).
func (s *Service) Get(ctx context.Context, q db.Querier, id uuid.UUID) (File, error) {
	x, err := scanRow(q.QueryRow(ctx, `SELECT `+fileColumns+` FROM file_objects WHERE id = $1 AND deleted_at IS NULL`, id))
	if db.IsNoRows(err) {
		return File{}, apperr.NotFound("File not found.")
	}
	if err != nil {
		return File{}, err
	}
	return s.withURL(x), nil
}

// Owned loads a file that ownerID uploaded; anyone else's file reads as not found.
func (s *Service) Owned(ctx context.Context, q db.Querier, ownerID, id uuid.UUID) (File, error) {
	f, err := s.Get(ctx, q, id)
	if err == nil && (f.OwnerID == nil || *f.OwnerID != ownerID) {
		return File{}, apperr.NotFound("File not found.")
	}
	return f, err
}

// Complete checks the uploaded bytes and marks the file READY, or REJECTED with a reason (422).
// Completing a READY file again returns it unchanged.
func (s *Service) Complete(ctx context.Context, ownerID, id uuid.UUID) (File, error) {
	x, err := scanRow(s.q.QueryRow(ctx, `SELECT `+fileColumns+` FROM file_objects
		WHERE id = $1 AND owner_user_id = $2 AND deleted_at IS NULL`, id, ownerID))
	if db.IsNoRows(err) {
		return File{}, apperr.NotFound("File not found.")
	}
	if err != nil {
		return File{}, err
	}
	switch {
	case x.Status == StatusReady:
		return s.withURL(x), nil
	case x.Status != StatusPending:
		return File{}, apperr.Conflict(apperr.CodeConflict, "This upload was already checked and refused.").With("currentStatus", x.Status)
	case s.clock.Now().After(x.createdAt.Add(completeWindow)):
		return File{}, apperr.Conflict(apperr.CodeConflict, "This upload has expired. Start a new one.")
	}

	data, err := s.read(ctx, x)
	if err != nil {
		return File{}, err
	}
	reason := ""
	var w, h int
	switch {
	case int64(len(data)) != x.SizeBytes:
		reason = RejectSizeMismatch
	case x.digest != nil && !bytes.Equal(sum(data), x.digest):
		reason = RejectHashMismatch
	default:
		w, h, reason = checkImage(x.ContentType, data)
	}
	if reason == "" && x.Purpose == PurposeKYCDoc {
		reason = s.finishKYC(ctx, &x, data)
	}
	if reason != "" {
		return File{}, s.reject(ctx, x, reason)
	}
	if _, err := s.q.Exec(ctx, `UPDATE file_objects SET status = 'READY', width_px = $2, height_px = $3,
		sha256 = $4, object_key = $5, size_bytes = $6 WHERE id = $1`,
		x.ID, w, h, x.digest, x.Key, x.SizeBytes); err != nil {
		return File{}, err
	}
	x.Status, x.Width, x.Height = StatusReady, &w, &h
	return s.withURL(x), nil
}

// read fetches at most the declared size plus one byte, so an oversized object is caught
// without reading all of it.
func (s *Service) read(ctx context.Context, x row) ([]byte, error) {
	rc, err := s.blob.Get(ctx, x.Bucket, x.Key)
	if errors.Is(err, blob.ErrNotFound) {
		return nil, apperr.Conflict(apperr.CodeConflict, "The file has not been uploaded yet.")
	}
	if err != nil {
		return nil, apperr.Unavailable(apperr.CodeServiceUnavailable, "Uploads are not available right now.").Wrap(err)
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, x.SizeBytes+1))
}

// kycFinalKey is where the checked, re-encoded copy of a KYC image lives.
func kycFinalKey(x row) string {
	return fmt.Sprintf("kyc/%s/%s.%s", x.createdAt.UTC().Format("2006/01"), x.ID, extensions[x.ContentType])
}

// finishKYC re-encodes a KYC image into its final private key and removes the staging object.
// It updates x to the final key, size and digest, or returns a rejection reason.
func (s *Service) finishKYC(ctx context.Context, x *row, data []byte) string {
	clean, err := reencode(x.ContentType, data)
	if err != nil {
		return RejectUnreadable
	}
	final := kycFinalKey(*x)
	if err := s.blob.Put(ctx, x.Bucket, final, x.ContentType, bytes.NewReader(clean), int64(len(clean))); err != nil {
		return RejectUnreadable
	}
	_ = s.blob.Delete(ctx, x.Bucket, x.Key)
	x.Key, x.SizeBytes, x.digest = final, int64(len(clean)), sum(clean)
	return ""
}

func (s *Service) reject(ctx context.Context, x row, reason string) error {
	_ = s.blob.Delete(ctx, x.Bucket, x.Key)
	if _, err := s.q.Exec(ctx, `UPDATE file_objects SET status = 'REJECTED', scan_result = $2 WHERE id = $1`, x.ID, reason); err != nil {
		return err
	}
	return apperr.Unprocessable(apperr.CodeUploadRejected, rejectDetail[reason]).With("reason", reason)
}

var rejectDetail = map[string]string{
	RejectSizeMismatch:  "The uploaded file is not the size you said it would be.",
	RejectHashMismatch:  "The uploaded file does not match its checksum.",
	RejectTypeMismatch:  "The uploaded file is not the image type you said it would be.",
	RejectUnreadable:    "The image could not be read.",
	RejectTooManyPixels: "The image is too large. Keep each side under 8000 pixels.",
	RejectTooSmall:      "The image is too small. Each side needs at least 32 pixels.",
}

// Open streams a READY file's bytes (for the audited KYC view).
func (s *Service) Open(ctx context.Context, f File) (io.ReadCloser, error) {
	if f.Status != StatusReady {
		return nil, apperr.NotFound("File not found.")
	}
	rc, err := s.blob.Get(ctx, f.Bucket, f.Key)
	if err != nil {
		return nil, apperr.Unavailable(apperr.CodeServiceUnavailable, "The file is not available right now.").Wrap(err)
	}
	return rc, nil
}

func sum(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}
