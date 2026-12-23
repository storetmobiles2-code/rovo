// SPDX-License-Identifier: Apache-2.0

package files

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// StatusDeleted marks a registry row whose object is gone.
	StatusDeleted = "DELETED"
	// ScanAbandoned is the scan_result of an upload that was never completed.
	ScanAbandoned = "ABANDONED"
	// ScanErased is the scan_result of a file that went with its owner's account.
	ScanErased = "ERASED"

	// abandonedAfter is well past completeWindow, so a sweep never races a completion that was
	// still allowed when it started.
	abandonedAfter = 2 * time.Hour
	// sweepMaxFailures stops a sweep early when the store looks down.
	sweepMaxFailures = 5
)

// SweepAbandoned deletes the objects of up to limit uploads that were asked for but never
// completed, oldest first, and marks their rows DELETED. It returns how many it removed. The
// object goes first, so a failure leaves the row for the next run (deleting a missing object is
// fine). Completed files are not touched, attached to something or not.
func (s *Service) SweepAbandoned(ctx context.Context, limit int) (int, error) {
	now := s.clock.Now()
	rows, err := s.q.Query(ctx, `SELECT `+fileColumns+` FROM file_objects
		WHERE status = 'PENDING_UPLOAD' AND created_at < $1 AND deleted_at IS NULL
		ORDER BY created_at LIMIT $2`, now.Add(-abandonedAfter), limit)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var stale []row
	for rows.Next() {
		x, err := scanRow(rows)
		if err != nil {
			return 0, err
		}
		stale = append(stale, x)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	swept := 0
	var errs []error
	for _, x := range stale {
		if err := s.sweepOne(ctx, x, now); err != nil {
			errs = append(errs, fmt.Errorf("files: sweep %s: %w", x.ID, err))
			if len(errs) >= sweepMaxFailures {
				break
			}
			continue
		}
		swept++
	}
	return swept, errors.Join(errs...)
}

func (s *Service) sweepOne(ctx context.Context, x row, now time.Time) error {
	keys := []string{x.Key}
	if x.Purpose == PurposeKYCDoc {
		// A completion that died between storing the clean copy and updating the row left it there.
		keys = append(keys, kycFinalKey(x))
	}
	for _, key := range keys {
		if err := s.blob.Delete(ctx, x.Bucket, key); err != nil {
			return err
		}
	}
	_, err := s.q.Exec(ctx, `UPDATE file_objects SET status = $2, scan_result = $3, deleted_at = $4
		WHERE id = $1 AND status = 'PENDING_UPLOAD'`, x.ID, StatusDeleted, ScanAbandoned, now)
	return err
}
