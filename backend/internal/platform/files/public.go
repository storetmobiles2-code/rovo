// SPDX-License-Identifier: Apache-2.0

package files

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// Image is schema Image: a READY public image as clients show it. URLs are built at response
// time from the bucket and key (DB-D13). V1 has no server resize pipeline (08 §6.5), so Variants
// is empty unless a later pipeline fills file_objects.variants.
type Image struct {
	ID            uuid.UUID      `json:"id"`
	URL           string         `json:"url"`
	Width         *int           `json:"width"`
	Height        *int           `json:"height"`
	DominantColor *string        `json:"dominantColor"`
	Variants      []ImageVariant `json:"variants"`
}

// ImageVariant is one resized copy of an image.
type ImageVariant struct {
	W   int    `json:"w"`
	URL string `json:"url"`
}

// PublicImages loads the READY public images among ids through q (a pool or the caller's
// transaction). Ids that are missing, private, deleted or not READY are left out of the map, so
// callers show no image for them.
func (s *Service) PublicImages(ctx context.Context, q db.Querier, ids []uuid.UUID) (map[uuid.UUID]Image, error) {
	out := map[uuid.UUID]Image{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT id, bucket, object_key, width_px, height_px, dominant_color, variants
		FROM file_objects
		WHERE id = ANY($1) AND status = 'READY' AND visibility = 'PUBLIC_CDN' AND deleted_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			img         Image
			bucket, key string
			rawVariants []byte
		)
		if err := rows.Scan(&img.ID, &bucket, &key, &img.Width, &img.Height, &img.DominantColor, &rawVariants); err != nil {
			return nil, err
		}
		img.URL = s.blob.PublicURL(bucket, key)
		if img.URL == "" {
			continue
		}
		img.Variants = []ImageVariant{}
		var stored []struct {
			W   int    `json:"w"`
			Key string `json:"key"`
		}
		_ = json.Unmarshal(rawVariants, &stored)
		for _, v := range stored {
			if u := s.blob.PublicURL(bucket, v.Key); u != "" && v.W > 0 {
				img.Variants = append(img.Variants, ImageVariant{W: v.W, URL: u})
			}
		}
		out[img.ID] = img
	}
	return out, rows.Err()
}

// Ref returns the image for id from a PublicImages result, or nil.
func Ref(images map[uuid.UUID]Image, id *uuid.UUID) *Image {
	if id == nil {
		return nil
	}
	if img, ok := images[*id]; ok {
		return &img
	}
	return nil
}
