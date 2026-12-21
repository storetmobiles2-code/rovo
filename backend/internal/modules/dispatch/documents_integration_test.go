//go:build integration

package dispatch_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

// photo is a small JPEG, as the rider app sends after shrinking a phone photo.
func photo(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 2), uint8(y * 3), shade, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// upload plays the rider app's part: ask for a presigned PUT, store the bytes, complete it.
func (e *env) upload(c *apptest.Client, docType string, shade uint8) string {
	e.t.Helper()
	data := photo(e.t, shade)
	init := c.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": docType, "contentType": "image/jpeg", "sizeBytes": len(data)})
	want(e.t, init, http.StatusOK, `"uploadMethod":"PUT"`)
	id := init.JSON["fileId"].(string)
	var bucket, key string
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT bucket, object_key FROM file_objects WHERE id = $1`, id).
		Scan(&bucket, &key); err != nil {
		e.t.Fatal(err)
	}
	if err := e.App.Deps.Blob.Put(context.Background(), bucket, key, "", bytes.NewReader(data), int64(len(data))); err != nil {
		e.t.Fatal(err)
	}
	want(e.t, c.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusOK, `"status":"READY"`)
	return id
}

// fileDoc uploads a photo and files it as docType.
func (e *env) fileDoc(c *apptest.Client, docType string, shade uint8, extra map[string]any) *apptest.Response {
	e.t.Helper()
	body := map[string]any{"docType": docType, "fileId": e.upload(c, docType, shade)}
	for k, v := range extra {
		body[k] = v
	}
	return c.Do(http.MethodPost, "/api/v1/rider/documents", body)
}

// fileRequiredDocs files the documents a scooter rider needs.
func (e *env) fileRequiredDocs(c *apptest.Client) {
	e.t.Helper()
	for i, d := range []string{"SELFIE", "DRIVING_LICENSE", "VEHICLE_RC"} {
		want(e.t, e.fileDoc(c, d, uint8(40*i), nil), http.StatusCreated, `"status":"PENDING"`)
	}
}

// approveDocs approves every pending document of a rider.
func (e *env) approveDocs(a *apptest.Client, riderID string) {
	e.t.Helper()
	rows, err := e.DB.Pool.Query(context.Background(), `SELECT id::text FROM rider_kyc_documents
		WHERE rider_id = $1 AND status = 'PENDING'`, riderID)
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		want(e.t, a.Do(http.MethodPost, "/api/v1/admin/rider-documents/"+id+"/decision", map[string]any{"decision": "APPROVED"}),
			http.StatusOK, `"status":"APPROVED"`)
	}
}

func (e *env) stepUp(a *apptest.Client) {
	e.t.Helper()
	e.exec(`UPDATE admin_credentials SET totp_last_step = NULL`)
	want(e.t, a.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": e.totp()}), http.StatusOK)
}

func TestRiderDocuments(t *testing.T) {
	e := setup(t)
	r := e.rider(applicant)
	applied := r.Do(http.MethodPost, "/api/v1/rider/applications", application())
	want(t, applied, http.StatusCreated)
	riderID := applied.JSON["riderId"].(string)

	// Nothing on file yet: the rider sees what is needed and cannot submit.
	want(t, r.Do(http.MethodGet, "/api/v1/rider/documents", nil), http.StatusOK, `"items":[]`,
		`{"code":"SELFIE","docTypes":["SELFIE"],"status":"MISSING"}`, `"code":"DRIVING_LICENSE"`, `"code":"VEHICLE_RC"`)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications/submit", nil), http.StatusUnprocessableEntity,
		"KYC_INCOMPLETE", "DOC_SELFIE", "DOC_DRIVING_LICENSE", "DOC_VEHICLE_RC")

	// The licence number is kept encrypted, with its last four in clear; an expired one is refused.
	yesterday := time.Now().AddDate(0, 0, -1).Format(time.DateOnly)
	want(t, e.fileDoc(r, "DRIVING_LICENSE", 10, map[string]any{"docNumber": "TS07 2019 0012345", "validUntil": yesterday}),
		http.StatusBadRequest, "EXPIRED")
	nextYear := time.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	dl := e.fileDoc(r, "DRIVING_LICENSE", 20, map[string]any{"docNumber": "TS07 2019 0012345", "validUntil": nextYear})
	want(t, dl, http.StatusCreated, `"docNumberLast4":"2345"`, `"validUntil":"`+nextYear+`"`)
	if enc := e.scalar(`SELECT encode(doc_number_enc, 'escape') FROM rider_kyc_documents WHERE id = $1`, dl.JSON["id"]); strings.Contains(enc, "0012345") {
		t.Errorf("licence number stored in clear")
	}
	want(t, r.Do(http.MethodPost, "/api/v1/rider/documents", map[string]any{"docType": "VEHICLE_RC", "fileId": dl.JSON["fileId"]}),
		http.StatusConflict, "DUPLICATE")
	want(t, r.Do(http.MethodPost, "/api/v1/rider/documents", map[string]any{"docType": "AADHAAR_MASKED", "fileId": dl.JSON["fileId"]}),
		http.StatusBadRequest, "docType")
	// Another person cannot file this rider's upload.
	other := e.rider("+919888811002")
	want(t, other.Do(http.MethodPost, "/api/v1/rider/documents", map[string]any{"docType": "SELFIE", "fileId": dl.JSON["fileId"]}),
		http.StatusNotFound)

	// A new photo of the same document replaces the old one.
	want(t, e.fileDoc(r, "SELFIE", 30, nil), http.StatusCreated)
	want(t, e.fileDoc(r, "SELFIE", 35, nil), http.StatusCreated)
	if n := e.scalar(`SELECT count(*)::text FROM rider_kyc_documents WHERE rider_id = $1 AND doc_type = 'SELFIE' AND status = 'SUPERSEDED'`, riderID); n != "1" {
		t.Errorf("superseded selfies = %s", n)
	}
	want(t, e.fileDoc(r, "VEHICLE_RC", 40, nil), http.StatusCreated)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications/submit", nil), http.StatusOK, `"status":"UNDER_REVIEW"`)
	want(t, e.fileDoc(r, "PAN_CARD", 50, nil), http.StatusConflict, `"riderStatus":"UNDER_REVIEW"`)

	// Ops see the documents on the rider and cannot approve until each is approved.
	a := e.admin()
	detail := a.Do(http.MethodGet, "/api/v1/admin/riders/"+riderID, nil)
	want(t, detail, http.StatusOK, `"documents":{`, `"docType":"DRIVING_LICENSE"`, `"status":"PENDING"`)
	if n := len(detail.JSON["documents"].(map[string]any)["items"].([]any)); n != 3 {
		t.Errorf("documents shown = %d", n)
	}
	e.stepUp(a)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/approve", nil), http.StatusUnprocessableEntity,
		"KYC_INCOMPLETE", "DOC_SELFIE")

	// Viewing a photo is audited.
	selfie := e.scalar(`SELECT id::text FROM rider_kyc_documents WHERE rider_id = $1 AND doc_type = 'SELFIE' AND status = 'PENDING'`, riderID)
	view := a.Do(http.MethodGet, "/api/v1/admin/rider-documents/"+selfie+"/view", nil)
	want(t, view, http.StatusOK)
	if ct := view.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q", ct)
	}
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE action = 'rider_kyc.view'`); n != "1" {
		t.Errorf("view audits = %s", n)
	}
	// The rider host cannot reach the admin routes.
	want(t, r.Do(http.MethodGet, "/api/v1/admin/rider-documents/"+selfie+"/view", nil), http.StatusNotFound)

	// Ops reject the blurry selfie and send the application back.
	want(t, a.Do(http.MethodPost, "/api/v1/admin/rider-documents/"+selfie+"/decision", map[string]any{"decision": "REJECTED"}),
		http.StatusBadRequest, "reason")
	want(t, a.Do(http.MethodPost, "/api/v1/admin/rider-documents/"+selfie+"/decision",
		map[string]any{"decision": "REJECTED", "reason": "Face is not clear"}), http.StatusOK, `"status":"REJECTED"`)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/rider-documents/"+selfie+"/decision", map[string]any{"decision": "APPROVED"}),
		http.StatusConflict)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/request-changes", map[string]any{"reason": "no"}),
		http.StatusBadRequest, "reason")
	back := a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/request-changes",
		map[string]any{"reason": "Please add a clear photo of your face."})
	want(t, back, http.StatusOK, `"status":"CHANGES_REQUESTED"`, `"statusReason":"Please add a clear photo of your face."`)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/request-changes", map[string]any{"reason": "Again please"}),
		http.StatusConflict)
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE action IN ('rider_kyc.reject', 'rider.request_changes')`); n != "2" {
		t.Errorf("reject and send-back audits = %s", n)
	}

	// The rider sees why, files a new selfie and submits again.
	want(t, r.Do(http.MethodGet, "/api/v1/rider/me", nil), http.StatusOK, `"status":"CHANGES_REQUESTED"`, "clear photo")
	want(t, r.Do(http.MethodGet, "/api/v1/rider/documents", nil), http.StatusOK, `"rejectionReason":"Face is not clear"`,
		`{"code":"SELFIE","docTypes":["SELFIE"],"status":"REJECTED"}`)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications/submit", nil), http.StatusUnprocessableEntity, "DOC_SELFIE")
	want(t, e.fileDoc(r, "SELFIE", 60, nil), http.StatusCreated)
	want(t, r.Do(http.MethodPost, "/api/v1/rider/applications/submit", nil), http.StatusOK, `"status":"UNDER_REVIEW"`, `"statusReason":null`)

	// With every document approved, ops approve the rider.
	e.approveDocs(a, riderID)
	e.stepUp(a)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/riders/"+riderID+"/approve", nil), http.StatusOK, `"status":"ACTIVE"`)
	if s := e.scalar(`SELECT kyc_status FROM riders WHERE id = $1`, riderID); s != "VERIFIED" {
		t.Errorf("kyc status = %s", s)
	}
}
