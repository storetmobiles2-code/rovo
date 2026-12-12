// SPDX-License-Identifier: Apache-2.0

package s3blob

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AWS Signature Version 4 for S3 (AWS "Signature Calculations for the Authorization Header" and
// "Authenticating Requests: Using Query Parameters"). Only what this adapter needs is here:
// presigned URLs (query auth) and signed server-side requests (header auth).

const (
	algorithm       = "AWS4-HMAC-SHA256"
	service         = "s3"
	unsignedPayload = "UNSIGNED-PAYLOAD"
	amzDateFormat   = "20060102T150405Z"
)

type signer struct {
	accessKey string
	secretKey string
	region    string
}

func (s signer) scope(t time.Time) string {
	return t.Format("20060102") + "/" + s.region + "/" + service + "/aws4_request"
}

func (s signer) key(t time.Time) []byte {
	k := hmacSHA256([]byte("AWS4"+s.secretKey), t.Format("20060102"))
	k = hmacSHA256(k, s.region)
	k = hmacSHA256(k, service)
	return hmacSHA256(k, "aws4_request")
}

// presign returns the query string (without "?") that authorises method on host+path for expiry.
// headers are extra signed headers (lower-case names) that the caller must send unchanged.
func (s signer) presign(method, host, path string, query url.Values, headers map[string]string, t time.Time, expiry time.Duration) string {
	t = t.UTC()
	signed := signedHeaderNames(headers)
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("X-Amz-Algorithm", algorithm)
	q.Set("X-Amz-Credential", s.accessKey+"/"+s.scope(t))
	q.Set("X-Amz-Date", t.Format(amzDateFormat))
	q.Set("X-Amz-Expires", strconv.Itoa(int(expiry/time.Second)))
	q.Set("X-Amz-SignedHeaders", signed)
	all := map[string]string{"host": host}
	for k, v := range headers {
		all[k] = v
	}
	canonical := canonicalRequest(method, path, canonicalQuery(q), all, signed, unsignedPayload)
	sig := hex.EncodeToString(hmacSHA256(s.key(t), stringToSign(t, s.scope(t), canonical)))
	return canonicalQuery(q) + "&X-Amz-Signature=" + sig
}

// sign adds x-amz-date, x-amz-content-sha256 and Authorization to req. The payload is not
// hashed (UNSIGNED-PAYLOAD); TLS protects it in transit.
func (s signer) sign(req *http.Request, t time.Time) {
	t = t.UTC()
	req.Header.Set("X-Amz-Date", t.Format(amzDateFormat))
	req.Header.Set("X-Amz-Content-Sha256", unsignedPayload)
	headers := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-date":           t.Format(amzDateFormat),
		"x-amz-content-sha256": unsignedPayload,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headers["content-type"] = ct
	}
	signed := signedHeaderNames(headers)
	canonical := canonicalRequest(req.Method, req.URL.EscapedPath(), canonicalQuery(req.URL.Query()), headers, signed, unsignedPayload)
	sig := hex.EncodeToString(hmacSHA256(s.key(t), stringToSign(t, s.scope(t), canonical)))
	req.Header.Set("Authorization", algorithm+" Credential="+s.accessKey+"/"+s.scope(t)+
		", SignedHeaders="+signed+", Signature="+sig)
}

func stringToSign(t time.Time, scope, canonical string) string {
	h := sha256.Sum256([]byte(canonical))
	return algorithm + "\n" + t.Format(amzDateFormat) + "\n" + scope + "\n" + hex.EncodeToString(h[:])
}

func canonicalRequest(method, path, query string, headers map[string]string, signed, payload string) string {
	var b strings.Builder
	b.WriteString(method + "\n" + path + "\n" + query + "\n")
	for _, name := range strings.Split(signed, ";") {
		b.WriteString(name + ":" + strings.TrimSpace(headers[name]) + "\n")
	}
	b.WriteString("\n" + signed + "\n" + payload)
	return b.String()
}

func signedHeaderNames(headers map[string]string) string {
	names := []string{"host"}
	for k := range headers {
		if k != "host" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ";")
}

// canonicalQuery sorts parameters by name and URI-encodes names and values (RFC 3986 unreserved
// characters stay as they are; a space is %20, never +).
func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, uriEncode(k, true)+"="+uriEncode(v, true))
		}
	}
	return strings.Join(parts, "&")
}

// uriEncode percent-encodes everything except unreserved characters; '/' is kept when
// encodeSlash is false (object key paths).
func uriEncode(s string, encodeSlash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}
