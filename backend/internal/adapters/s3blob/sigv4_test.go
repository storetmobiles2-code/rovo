// SPDX-License-Identifier: Apache-2.0

package s3blob

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
)

// AWS documentation example credentials (not a real key).
const (
	exampleAccessKey = "AKIAIOSFODNN7EXAMPLE"
	exampleSecretKey = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
)

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// The presigned-URL example in the S3 API reference ("Authenticating Requests: Using Query
// Parameters"): GET examplebucket/test.txt, 2013-05-24, 86400 s.
func TestPresignMatchesAWSExample(t *testing.T) {
	s := signer{accessKey: exampleAccessKey, secretKey: exampleSecretKey, region: "us-east-1"}
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	q := s.presign(http.MethodGet, "examplebucket.s3.amazonaws.com", "/test.txt", nil, nil, at, 86400*time.Second)
	const want = "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if !strings.HasSuffix(q, want) {
		t.Fatalf("presign = %s\nwant suffix %s", q, want)
	}
	if !strings.Contains(q, "X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request") {
		t.Fatalf("credential not encoded as expected: %s", q)
	}
}

func TestURIEncode(t *testing.T) {
	cases := map[string]string{
		"menu/2026/a b.jpg": "menu/2026/a%20b.jpg",
		"x+y~z":             "x%2By~z",
		"ತೆ":                "%E0%B2%A4%E0%B3%86",
	}
	for in, want := range cases {
		if got := uriEncode(in, false); got != want {
			t.Errorf("uriEncode(%q) = %q, want %q", in, got, want)
		}
	}
	if got := uriEncode("a/b", true); got != "a%2Fb" {
		t.Errorf("slash not encoded: %q", got)
	}
}

func TestObjectURLStyles(t *testing.T) {
	minio, _ := parseEndpoint("http://minio:9000")
	_, host, path := objectURL(minio, "kyc", "staging/abc.jpg")
	if host != "minio:9000" || path != "/kyc/staging/abc.jpg" {
		t.Fatalf("path style = %s %s", host, path)
	}
	aws, _ := parseEndpoint("https://s3.ap-south-1.amazonaws.com")
	_, host, path = objectURL(aws, "rovo-kyc-prod", "staging/abc.jpg")
	if host != "rovo-kyc-prod.s3.ap-south-1.amazonaws.com" || path != "/staging/abc.jpg" {
		t.Fatalf("virtual-hosted style = %s %s", host, path)
	}
}

func TestPresignPutSignsSizeAndType(t *testing.T) {
	st, err := New(Config{Endpoint: "http://minio:9000", PresignEndpoint: "https://files.rovo.test",
		Region: "ap-south-1", AccessKey: "k", SecretKey: "s", Clock: fixedClock(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	put, err := st.PresignPut(context.Background(), blob.PutRequest{Bucket: "media", Key: "menu/x.jpg",
		ContentType: "image/jpeg", Size: 1234, Expiry: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(put.URL)
	if u.Host != "files.rovo.test" || u.Path != "/media/menu/x.jpg" {
		t.Fatalf("presigned for the wrong place: %s", put.URL)
	}
	if got := u.Query().Get("X-Amz-SignedHeaders"); got != "content-length;content-type;host" {
		t.Fatalf("signed headers = %q", got)
	}
	if put.Headers.Get("Content-Type") != "image/jpeg" || !put.Expires.Equal(time.Date(2026, 12, 1, 0, 5, 0, 0, time.UTC)) {
		t.Fatalf("unexpected presign result: %+v", put)
	}
	if _, err := st.PresignPut(context.Background(), blob.PutRequest{Bucket: "media", Key: "x", ContentType: "image/jpeg"}); err == nil {
		t.Fatal("a presigned PUT without a size was allowed")
	}
}

// The adapter sends signed requests and maps a 404 to blob.ErrNotFound.
func TestStoreRequests(t *testing.T) {
	objects := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=k/") ||
			r.Header.Get("X-Amz-Content-Sha256") != unsignedPayload {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = string(b)
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	st, err := New(Config{Endpoint: srv.URL, Region: "ap-south-1", AccessKey: "k", SecretKey: "s",
		PublicBuckets: map[string]string{"media": "https://img.rovo.test/"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Put(ctx, "kyc", "doc/a b.jpg", "image/jpeg", strings.NewReader("hello"), 5); err != nil {
		t.Fatal(err)
	}
	if _, ok := objects["/kyc/doc/a b.jpg"]; !ok {
		t.Fatalf("object stored under %v", objects)
	}
	rc, err := st.Get(ctx, "kyc", "doc/a b.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "hello" {
		t.Fatalf("got %q", b)
	}
	if err := st.Delete(ctx, "kyc", "doc/a b.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(ctx, "kyc", "doc/a b.jpg"); err == nil || !strings.Contains(err.Error(), blob.ErrNotFound.Error()) {
		t.Fatalf("missing object error = %v", err)
	}
	if got := st.PublicURL("media", "menu/x.jpg"); got != "https://img.rovo.test/menu/x.jpg" {
		t.Fatalf("public URL = %q", got)
	}
	if got := st.PublicURL("kyc", "doc.jpg"); got != "" {
		t.Fatalf("private bucket has a public URL: %q", got)
	}
}
