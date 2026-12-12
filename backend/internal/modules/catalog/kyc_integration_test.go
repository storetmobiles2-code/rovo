//go:build integration

package catalog_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

func testPicture(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 3), uint8(y * 5), 120, 255})
		}
	}
	return img
}

// photo returns a JPEG carrying an EXIF segment with a fake GPS position, as phone photos do.
func photo(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, testPicture(120, 80), nil); err != nil {
		t.Fatal(err)
	}
	payload := []byte("Exif\x00\x00GPS 16.7488N 78.0035E")
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	out := append([]byte{}, buf.Bytes()[:2]...)
	out = append(append(out, seg...), payload...)
	return append(out, buf.Bytes()[2:]...)
}

func pngImage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, testPicture(200, 150)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// put plays the browser's part: it PUTs data to the presigned location (the in-memory store).
func (e *partnerEnv) put(fileID string, data []byte) {
	e.t.Helper()
	var bucket, key string
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT bucket, object_key FROM file_objects WHERE id = $1`, fileID).
		Scan(&bucket, &key); err != nil {
		e.t.Fatal(err)
	}
	if err := e.App.Deps.Blob.Put(context.Background(), bucket, key, "", bytes.NewReader(data), int64(len(data))); err != nil {
		e.t.Fatal(err)
	}
}

// object reads what the store holds for a file now.
func (e *partnerEnv) object(fileID string) []byte {
	e.t.Helper()
	var bucket, key string
	if err := e.DB.Pool.QueryRow(context.Background(), `SELECT bucket, object_key FROM file_objects WHERE id = $1`, fileID).
		Scan(&bucket, &key); err != nil {
		e.t.Fatal(err)
	}
	rc, err := e.App.Deps.Blob.Get(context.Background(), bucket, key)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	b, _ := io.ReadAll(rc)
	return b
}

// kycUpload uploads a KYC image and returns its file id.
func (e *partnerEnv) kycUpload(c *apptest.Client, docType string, data []byte) string {
	e.t.Helper()
	init := c.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": docType, "contentType": "image/jpeg", "sizeBytes": len(data)})
	want(e.t, init, http.StatusOK, `"uploadMethod":"PUT"`)
	id := init.JSON["fileId"].(string)
	e.put(id, data)
	want(e.t, c.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusOK, `"status":"READY"`, `"url":null`)
	return id
}

// fileKYC uploads and attaches the four required documents.
func (e *partnerEnv) fileKYC(c *apptest.Client, rid string) {
	e.t.Helper()
	for _, doc := range []string{"FSSAI_LICENSE", "PAN_CARD", "BANK_PROOF", "OUTLET_PHOTO"} {
		id := e.kycUpload(c, doc, photo(e.t))
		want(e.t, c.Do(http.MethodPost, "/api/v1/partner/restaurant-applications/"+rid+"/documents",
			map[string]any{"docType": doc, "fileId": id}), http.StatusCreated, `"status":"PENDING"`)
	}
}

// approveKYC has ops approve every pending document of a restaurant.
func (e *partnerEnv) approveKYC(a *apptest.Client, rid string) {
	e.t.Helper()
	detail := a.Do(http.MethodGet, "/api/v1/admin/restaurants/"+rid, nil)
	want(e.t, detail, http.StatusOK, `"kycDocuments"`)
	for _, d := range detail.JSON["kycDocuments"].([]any) {
		doc := d.(map[string]any)
		if doc["status"] == "PENDING" {
			want(e.t, a.Do(http.MethodPost, "/api/v1/admin/kyc/"+doc["id"].(string)+"/decision",
				map[string]any{"decision": "APPROVED"}), http.StatusOK, `"status":"APPROVED"`)
		}
	}
}

func TestImageUploads(t *testing.T) {
	e := newPartnerEnv(t)
	owner := e.partner(biryaniOwner)
	img := pngImage(t)

	init := owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/png", "sizeBytes": len(img)})
	want(t, init, http.StatusOK, `"uploadUrl"`, `"Content-Type":"image/png"`)
	id := init.JSON["fileId"].(string)
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusConflict, "not been uploaded")
	e.put(id, img)
	// Only the uploader can complete it.
	want(t, e.partner(outsiderPhone).Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusNotFound)
	done := owner.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil)
	want(t, done, http.StatusOK, `"status":"READY"`, `"width":200`, `"height":150`, "/media/menu_image/")
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads/"+id+"/complete", nil), http.StatusOK, `"status":"READY"`)

	// A PDF sent as a PNG is refused and removed.
	pdf := []byte("%PDF-1.7\n1 0 obj << /Type /Catalog >> endobj\n")
	bad := owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/png", "sizeBytes": len(pdf)})
	want(t, bad, http.StatusOK)
	badID := bad.JSON["fileId"].(string)
	e.put(badID, pdf)
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads/"+badID+"/complete", nil), http.StatusUnprocessableEntity, "UPLOAD_REJECTED", "TYPE_MISMATCH")
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads/"+badID+"/complete", nil), http.StatusConflict, "REJECTED")
	if _, err := e.App.Deps.Blob.Get(context.Background(), "media", e.scalar(`SELECT object_key FROM file_objects WHERE id = $1`, badID)); err == nil {
		t.Fatal("a refused upload was left in storage")
	}

	// The bytes must be the declared size.
	short := owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "RESTAURANT_LOGO", "contentType": "image/png", "sizeBytes": len(img) + 10})
	e.put(short.JSON["fileId"].(string), img)
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads/"+short.JSON["fileId"].(string)+"/complete", nil),
		http.StatusUnprocessableEntity, "SIZE_MISMATCH")

	// Request checks.
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/gif", "sizeBytes": 10}),
		http.StatusBadRequest, "UNSUPPORTED_TYPE")
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/png", "sizeBytes": 6 << 20}),
		http.StatusBadRequest, "OUT_OF_RANGE")
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "KYC_DOC", "contentType": "image/png", "sizeBytes": 10}),
		http.StatusBadRequest, "USE_KYC_UPLOADS")
	want(t, owner.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "TICKET_ATTACHMENT", "contentType": "image/png", "sizeBytes": 10}),
		http.StatusBadRequest, "NOT_AVAILABLE")
	customer := e.Client(apptest.CustomerHost)
	customer.Login("+919888800004")
	want(t, customer.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE", "contentType": "image/png", "sizeBytes": 10}),
		http.StatusBadRequest, "NOT_ALLOWED")
	want(t, customer.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": "PAN_CARD", "contentType": "image/png", "sizeBytes": 10}),
		http.StatusNotFound)
	want(t, e.Client(apptest.RestaurantHost).Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE"}), http.StatusUnauthorized)
	want(t, e.admin().Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "MENU_IMAGE"}), http.StatusNotFound)
	want(t, owner.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": "AADHAAR_MASKED", "contentType": "image/jpeg", "sizeBytes": 10}),
		http.StatusBadRequest, "docType")
	want(t, owner.Do(http.MethodPost, "/api/v1/kyc/uploads", map[string]any{"docType": "PAN_CARD", "contentType": "image/webp", "sizeBytes": 10}),
		http.StatusBadRequest, "UNSUPPORTED_TYPE")
}

func TestKYCDocumentsReview(t *testing.T) {
	e := newPartnerEnv(t)
	p := e.partner(applicantPhone)
	created := p.Do(http.MethodPost, "/api/v1/partner/restaurant-applications", application(true))
	want(t, created, http.StatusCreated)
	rid := created.JSON["restaurantId"].(string)
	docs := "/api/v1/partner/restaurant-applications/" + rid + "/documents"

	// Submit lists the documents still missing.
	challenge, code := e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusUnprocessableEntity, "DOC_FSSAI_LICENSE", "DOC_PAN_CARD", "DOC_BANK_PROOF", "DOC_OUTLET_PHOTO")

	// The KYC image is re-encoded: the EXIF/GPS segment is gone and the staging copy deleted.
	raw := photo(t)
	pan := e.kycUpload(p, "PAN_CARD", raw)
	stored := e.object(pan)
	if bytes.Contains(stored, []byte("Exif")) || bytes.Contains(stored, []byte("GPS")) {
		t.Fatal("stored KYC image still carries EXIF")
	}
	if key := e.scalar(`SELECT object_key FROM file_objects WHERE id = $1`, pan); key[:4] != "kyc/" {
		t.Fatalf("KYC image kept its staging key %q", key)
	}
	if e.scalar(`SELECT bucket || '/' || visibility FROM file_objects WHERE id = $1`, pan) != "kyc/PRIVATE" {
		t.Fatal("KYC image is not in the private bucket")
	}

	attached := p.Do(http.MethodPost, docs, map[string]any{"docType": "PAN_CARD", "fileId": pan, "docNumber": "abcde 1234 f"})
	want(t, attached, http.StatusCreated, `"docNumberLast4":"234F"`, `"status":"PENDING"`)
	if n := e.scalar(`SELECT count(*)::text FROM restaurant_kyc_documents WHERE file_id = $1
		AND position('ABCDE1234F' in encode(doc_number_enc, 'escape')) = 0`, pan); n != "1" {
		t.Fatal("document number is not stored encrypted")
	}
	want(t, p.Do(http.MethodPost, docs, map[string]any{"docType": "BANK_PROOF", "fileId": pan}), http.StatusConflict, "DUPLICATE")
	// A menu image cannot stand in for a KYC document.
	img := pngImage(t)
	media := p.Do(http.MethodPost, "/api/v1/uploads", map[string]any{"purpose": "RESTAURANT_LOGO", "contentType": "image/png", "sizeBytes": len(img)})
	want(t, media, http.StatusOK)
	e.put(media.JSON["fileId"].(string), img)
	want(t, p.Do(http.MethodPost, "/api/v1/uploads/"+media.JSON["fileId"].(string)+"/complete", nil), http.StatusOK)
	want(t, p.Do(http.MethodPost, docs, map[string]any{"docType": "BANK_PROOF", "fileId": media.JSON["fileId"]}), http.StatusBadRequest, "NOT_READY")
	want(t, p.Do(http.MethodPost, docs, map[string]any{"docType": "PASSPORT", "fileId": pan}), http.StatusBadRequest, "docType")
	want(t, e.partner(outsiderPhone).Do(http.MethodPost, docs, map[string]any{"docType": "PAN_CARD", "fileId": pan}), http.StatusNotFound)

	e.fileKYC(p, rid) // files a newer PAN, which supersedes the first
	list := p.Do(http.MethodGet, docs, nil)
	want(t, list, http.StatusOK)
	if n := len(list.JSON["items"].([]any)); n != 4 {
		t.Fatalf("owner sees %d current documents, want 4", n)
	}
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '1 minute'`)
	challenge, code = e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusOK, `"status":"SUBMITTED"`)
	want(t, p.Do(http.MethodPost, docs, map[string]any{"docType": "PAN_CARD", "fileId": e.kycUpload(p, "PAN_CARD", photo(t))}), http.StatusConflict)

	a := e.admin()
	detail := a.Do(http.MethodGet, "/api/v1/admin/restaurants/"+rid, nil)
	want(t, detail, http.StatusOK, `"kycDocuments"`)
	var panDoc, bankDoc string
	for _, d := range detail.JSON["kycDocuments"].([]any) {
		doc := d.(map[string]any)
		switch doc["docType"] {
		case "PAN_CARD":
			panDoc = doc["id"].(string)
		case "BANK_PROOF":
			bankDoc = doc["id"].(string)
		}
	}
	// Approval waits for every required document to be approved.
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil), http.StatusUnprocessableEntity, "DOC_PAN_CARD")

	// Viewing a document needs a fresh step-up, streams the image privately and is audited.
	view := "/api/v1/admin/kyc/" + bankDoc + "/view"
	shown := a.Do(http.MethodGet, view, nil)
	want(t, shown, http.StatusOK)
	h := shown.Header()
	if h.Get("Content-Type") != "image/jpeg" || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Content-Disposition") != "inline" || !bytes.HasPrefix(shown.Body.Bytes(), []byte{0xFF, 0xD8, 0xFF}) {
		t.Fatalf("view headers %v", h)
	}
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE resource_id = $1 AND action = 'kyc.view'`, bankDoc); n != "1" {
		t.Fatalf("view audit entries = %s, want 1", n)
	}
	e.exec(`UPDATE sessions SET step_up_at = NULL WHERE user_id = $1`, e.seed.Admin.UserID)
	want(t, a.Do(http.MethodGet, view, nil), http.StatusUnauthorized, "STEP_UP_REQUIRED")
	want(t, p.Do(http.MethodGet, view, nil), http.StatusNotFound)
	want(t, a.Do(http.MethodGet, "/api/v1/admin/kyc/"+rid+"/view", nil), http.StatusUnauthorized) // step-up comes first

	// Ops reject one document with a reason the owner can read.
	decide := func(doc string, body map[string]any) *apptest.Response {
		return a.Do(http.MethodPost, "/api/v1/admin/kyc/"+doc+"/decision", body)
	}
	want(t, decide(panDoc, map[string]any{"decision": "REJECTED"}), http.StatusBadRequest, "reason")
	want(t, decide(panDoc, map[string]any{"decision": "MAYBE"}), http.StatusBadRequest, "decision")
	want(t, decide(panDoc, map[string]any{"decision": "REJECTED", "reason": "The PAN card photo is blurred"}), http.StatusOK, `"status":"REJECTED"`)
	want(t, decide(panDoc, map[string]any{"decision": "APPROVED"}), http.StatusConflict)
	want(t, p.Do(http.MethodGet, docs, nil), http.StatusOK, "The PAN card photo is blurred")
	if n := e.scalar(`SELECT count(*)::text FROM audit_logs WHERE resource_id = $1 AND action = 'kyc.reject'`, panDoc); n != "1" {
		t.Fatalf("reject audit entries = %s, want 1", n)
	}
	e.approveKYC(a, rid)
	e.resetTOTP()
	want(t, a.Do(http.MethodPost, "/api/v1/auth/admin/step-up", map[string]any{"totp": e.totp()}), http.StatusOK)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil), http.StatusUnprocessableEntity, "DOC_PAN_CARD")

	// The owner sends a new PAN after ops ask for changes; once approved the restaurant goes live.
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/request-changes", map[string]any{"reason": "Upload a clearer PAN card"}), http.StatusOK)
	want(t, p.Do(http.MethodPost, docs, map[string]any{"docType": "PAN_CARD", "fileId": e.kycUpload(p, "PAN_CARD", photo(t))}), http.StatusCreated)
	e.exec(`UPDATE otp_challenges SET created_at = created_at - interval '1 minute'`)
	challenge, code = e.agreementCode(p, rid)
	want(t, submit(p, rid, challenge, code), http.StatusOK)
	e.approveKYC(a, rid)
	want(t, a.Do(http.MethodPost, "/api/v1/admin/restaurants/"+rid+"/approve", nil), http.StatusOK, `"status":"ACTIVE"`)
}
