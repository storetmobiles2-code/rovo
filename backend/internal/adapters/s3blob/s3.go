// SPDX-License-Identifier: Apache-2.0

// Package s3blob is the S3-compatible blob.Store (AWS S3 in the cloud, MinIO locally), written
// against the S3 REST API with standard-library SigV4 signing so no vendor SDK is needed
// (ADR-022/025). Objects are addressed path-style (<endpoint>/<bucket>/<key>) except on
// amazonaws.com endpoints, which use virtual-hosted style.
package s3blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/blob"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/clock"
)

// Config configures the store.
type Config struct {
	// Endpoint is where the server reaches the store, for example http://minio:9000 or
	// https://s3.ap-south-1.amazonaws.com.
	Endpoint string
	// PresignEndpoint is the store as browsers reach it. Presigned URLs are signed for this host;
	// empty means Endpoint.
	PresignEndpoint string
	Region          string
	AccessKey       string
	SecretKey       string
	// PublicBuckets maps a bucket served through the CDN to its public base URL.
	PublicBuckets map[string]string
	Client        *http.Client
	Clock         clock.Clock
}

// Store talks to an S3-compatible service.
type Store struct {
	endpoint *url.URL
	presign  *url.URL
	sig      signer
	public   map[string]string
	client   *http.Client
	clock    clock.Clock
}

// New validates cfg and builds a Store.
func New(cfg Config) (*Store, error) {
	ep, err := parseEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("s3blob: endpoint: %w", err)
	}
	ps := ep
	if cfg.PresignEndpoint != "" {
		if ps, err = parseEndpoint(cfg.PresignEndpoint); err != nil {
			return nil, fmt.Errorf("s3blob: presign endpoint: %w", err)
		}
	}
	if cfg.AccessKey == "" || cfg.SecretKey == "" || cfg.Region == "" {
		return nil, errors.New("s3blob: access key, secret key and region are required")
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.Real{}
	}
	return &Store{
		endpoint: ep, presign: ps,
		sig:    signer{accessKey: cfg.AccessKey, secretKey: cfg.SecretKey, region: cfg.Region},
		public: cfg.PublicBuckets, client: cfg.Client, clock: cfg.Clock,
	}, nil
}

func parseEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" {
		return nil, fmt.Errorf("%q is not an http(s) base URL", raw)
	}
	return u, nil
}

// objectURL returns host and escaped path for bucket/key on base.
func objectURL(base *url.URL, bucket, key string) (scheme, host, path string) {
	k := uriEncode(key, false)
	if strings.HasSuffix(base.Hostname(), "amazonaws.com") {
		return base.Scheme, bucket + "." + base.Host, base.EscapedPath() + "/" + k
	}
	return base.Scheme, base.Host, base.EscapedPath() + "/" + uriEncode(bucket, true) + "/" + k
}

// PresignPut returns a URL for one PUT of exactly req.Size bytes of req.ContentType.
func (s *Store) PresignPut(_ context.Context, req blob.PutRequest) (blob.PresignedPut, error) {
	if req.Size <= 0 || req.ContentType == "" {
		return blob.PresignedPut{}, errors.New("s3blob: presigned PUT needs a size and a content type")
	}
	now := s.clock.Now()
	scheme, host, path := objectURL(s.presign, req.Bucket, req.Key)
	q := s.sig.presign(http.MethodPut, host, path, nil, map[string]string{
		"content-length": strconv.FormatInt(req.Size, 10),
		"content-type":   req.ContentType,
	}, now, req.Expiry)
	return blob.PresignedPut{
		URL:     scheme + "://" + host + path + "?" + q,
		Method:  http.MethodPut,
		Headers: http.Header{"Content-Type": {req.ContentType}},
		Expires: now.Add(req.Expiry),
	}, nil
}

// PresignGet returns a short-lived GET URL that the browser shows inline.
func (s *Store) PresignGet(_ context.Context, bucket, key string, expiry time.Duration) (string, error) {
	scheme, host, path := objectURL(s.presign, bucket, key)
	q := s.sig.presign(http.MethodGet, host, path, url.Values{"response-content-disposition": {"inline"}}, nil, s.clock.Now(), expiry)
	return scheme + "://" + host + path + "?" + q, nil
}

func (s *Store) do(ctx context.Context, method, bucket, key, contentType string, body io.Reader, size int64) (*http.Response, error) {
	scheme, host, path := objectURL(s.endpoint, bucket, key)
	req, err := http.NewRequestWithContext(ctx, method, scheme+"://"+host+path, body)
	if err != nil {
		return nil, err
	}
	req.URL.RawPath = path
	if body != nil {
		req.ContentLength = size
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.sig.sign(req, s.clock.Now())
	res, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("s3blob: %s %s/%s: %w", method, bucket, key, err)
	}
	return res, nil
}

func statusErr(res *http.Response, method, bucket, key string) error {
	b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	_ = res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("s3blob: %s %s/%s: %w", method, bucket, key, blob.ErrNotFound)
	}
	return fmt.Errorf("s3blob: %s %s/%s: status %d: %s", method, bucket, key, res.StatusCode, strings.TrimSpace(string(b)))
}

// Put uploads size bytes from r.
func (s *Store) Put(ctx context.Context, bucket, key, contentType string, r io.Reader, size int64) error {
	res, err := s.do(ctx, http.MethodPut, bucket, key, contentType, r, size)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return statusErr(res, http.MethodPut, bucket, key)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return res.Body.Close()
}

// Get streams an object. A missing object returns an error wrapping blob.ErrNotFound.
func (s *Store) Get(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	res, err := s.do(ctx, http.MethodGet, bucket, key, "", nil, 0)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, statusErr(res, http.MethodGet, bucket, key)
	}
	return res.Body, nil
}

// Delete removes an object; deleting a missing object succeeds.
func (s *Store) Delete(ctx context.Context, bucket, key string) error {
	res, err := s.do(ctx, http.MethodDelete, bucket, key, "", nil, 0)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 && res.StatusCode != http.StatusNotFound {
		return statusErr(res, http.MethodDelete, bucket, key)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return res.Body.Close()
}

// PublicURL builds the CDN URL of an object in a public bucket, or "" for a private one.
func (s *Store) PublicURL(bucket, key string) string {
	base, ok := s.public[bucket]
	if !ok || base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/" + uriEncode(key, false)
}

var _ blob.Store = (*Store)(nil)
