// Package erasure is the contract between the account-deletion module and the modules that hold
// personal data (CUS-AUTH-007, doc 10 §13.1). Each of those modules applies its own rows of the
// erasure map, so no module reaches into another's tables to delete them.
package erasure

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Hold is why an account cannot be deleted yet. The apps show one message per hold.
type Hold string

// Holds.
const (
	// HoldOpenOrder: the person has an order that is not finished.
	HoldOpenOrder Hold = "OPEN_ORDER"
	// HoldOutletOrder: an outlet the person owns still has an order that is not finished.
	HoldOutletOrder Hold = "OUTLET_ORDER"
	// HoldActiveOutlet: the person is the only owner of an outlet that is live on rovo.
	HoldActiveOutlet Hold = "ACTIVE_OUTLET"
	// HoldActiveDelivery: the rider is on a delivery.
	HoldActiveDelivery Hold = "ACTIVE_DELIVERY"
	// HoldCashInHand: the rider holds cash that belongs to rovo.
	HoldCashInHand Hold = "CASH_IN_HAND"
)

// Subject is the person being erased. The caller holds a FOR UPDATE lock on their users row.
type Subject struct {
	UserID uuid.UUID
	Phone  string // E.164
	Now    time.Time
}

// Result is what a module did for one subject.
type Result struct {
	// Steps names the rows of the erasure map that were applied; they are stored with the request
	// so a restored backup can replay them (doc 10 §13.1).
	Steps []string
	// KeepFiles are the person's uploads that must be kept (approved KYC documents, the images of
	// an outlet that carries on). Every other upload of theirs is deleted.
	KeepFiles []uuid.UUID
}

// Participant is implemented by every module that holds personal data.
type Participant interface {
	// ErasureHolds returns the reasons the account cannot be deleted now. Inside a transaction it
	// locks the rows it decides on, so the answer still holds when EraseUser runs.
	ErasureHolds(ctx context.Context, tx pgx.Tx, sub Subject) ([]Hold, error)
	// EraseUser deletes or anonymises the module's personal data about the person.
	EraseUser(ctx context.Context, tx pgx.Tx, sub Subject) (Result, error)
}

// Exec runs one step of the map and records it in res when it succeeds.
func (r *Result) Exec(ctx context.Context, tx pgx.Tx, step, sql string, args ...any) error {
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	r.Steps = append(r.Steps, step)
	return nil
}
