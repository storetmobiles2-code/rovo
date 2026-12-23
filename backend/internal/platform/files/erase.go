// SPDX-License-Identifier: Apache-2.0

package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// Deleting a person's uploads takes two steps, so that a store that is down cannot stop the
// account from being deleted: MarkErased takes the files out of use in the caller's transaction,
// and PurgeErased, run by a job that retries, removes the objects.

// MarkErased takes every finished upload of ownerID out of use, except keep and the files that
// are money records. It returns how many it took. Uploads that never finished belong to
// SweepAbandoned.
func (s *Service) MarkErased(ctx context.Context, q db.Querier, ownerID uuid.UUID, keep []uuid.UUID) (int, error) {
	if keep == nil {
		keep = []uuid.UUID{} // a NULL array would match nothing
	}
	tag, err := q.Exec(ctx, `UPDATE file_objects SET status = $2, scan_result = $3
		WHERE owner_user_id = $1 AND status IN ('READY','QUARANTINE','REJECTED') AND id <> ALL($4)
		  AND purpose NOT IN ('COD_DEPOSIT_PROOF','INVOICE_PDF','SETTLEMENT_FILE','REPORT_EXPORT')`,
		ownerID, StatusDeleted, ScanErased, keep)
	return int(tag.RowsAffected()), err
}

// PurgeErased deletes the objects of ownerID's erased files and records when each one went.
func (s *Service) PurgeErased(ctx context.Context, ownerID uuid.UUID) (int, error) {
	rows, err := s.q.Query(ctx, `SELECT `+fileColumns+` FROM file_objects
		WHERE owner_user_id = $1 AND status = $2 AND deleted_at IS NULL ORDER BY created_at`, ownerID, StatusDeleted)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var gone []row
	for rows.Next() {
		x, err := scanRow(rows)
		if err != nil {
			return 0, err
		}
		gone = append(gone, x)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, x := range gone {
		if err := s.blob.Delete(ctx, x.Bucket, x.Key); err != nil {
			errs = append(errs, fmt.Errorf("files: purge %s: %w", x.ID, err))
			continue
		}
		if _, err := s.q.Exec(ctx, `UPDATE file_objects SET deleted_at = $2 WHERE id = $1`, x.ID, s.clock.Now()); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}
