// Package erasure deletes a member's account (CUS-AUTH-007, docs 10 §13.1 and 12 §2). It owns the
// erasure_requests ledger and the order of the work; each module that holds personal data applies
// its own part of the erasure map (platform/erasure.Participant).
//
// The deletion is one transaction. It locks the users row, which every new order, session, role
// or upload of that person also has to lock (migration 00021), checks that nothing is still open,
// checks the code, and only then erases. Stored images are removed right after by a job.
package erasure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/erasure"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/files"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// Service is the erasure module's public API.
type Service interface {
	// StartDeletion checks that the account can be deleted and sends the code that confirms it.
	StartDeletion(ctx context.Context, p *auth.Principal, ip string) (identity.Challenge, error)
	// DeleteAccount deletes the caller's account for good.
	DeleteAccount(ctx context.Context, p *auth.Principal, challengeID uuid.UUID, code string) (Request, error)
	// PurgeFiles removes the stored objects of erased files and completes their requests. It
	// returns how many requests it completed.
	PurgeFiles(ctx context.Context) (int, error)
}

// Request is a row of the erasure ledger (schema ErasureRequest).
type Request struct {
	ID     uuid.UUID `json:"erasureRequestId"`
	Status string    `json:"status"`
	DueAt  time.Time `json:"dueAt"`
}

// Request statuses written here.
const (
	StatusExecuting = "EXECUTING" // the data is erased, stored images are being removed
	StatusCompleted = "COMPLETED"
)

// participants in the order they run. The ones that look up other modules' rows (orders,
// outlets) go before the owners of those rows, and users, which removes the phone number, is last.
var participants = []string{
	app.ServiceRatings, app.ServiceSupport, app.ServiceNotifications, app.ServiceDispatch, app.ServiceOrdering,
	app.ServicePricing, app.ServiceGeo, app.ServiceCatalog, app.ServiceIdentity, app.ServiceUsers,
}

// deadlockRetries covers an admin acting on the same outlet or rider at the same moment; they
// lock the outlet first and the owner second.
const deadlockRetries = 3

const purgeBatch = 50

var codeRe = regexp.MustCompile(`^[0-9]{6}$`)

type service struct{ deps *app.Deps }

// New constructs the erasure module.
func New(deps *app.Deps) *app.Module {
	s := &service{deps: deps}
	return &app.Module{Name: app.ServiceErasure, Service: Service(s), Routes: s.registerRoutes, Jobs: s.registerJobs}
}

type namedParticipant struct {
	name string
	erasure.Participant
}

func (s *service) participants() ([]namedParticipant, error) {
	out := make([]namedParticipant, 0, len(participants))
	for _, name := range participants {
		p, ok := s.deps.Service(name).(erasure.Participant)
		if !ok {
			return nil, fmt.Errorf("erasure: module %q does not take part in account deletion", name)
		}
		out = append(out, namedParticipant{name, p})
	}
	return out, nil
}

func (s *service) identity() (identity.Service, error) {
	id, ok := s.deps.Service(app.ServiceIdentity).(identity.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Sign-in service unavailable.")
	}
	return id, nil
}

// lockSubject locks the member's users row, which stops new orders, sessions and roles.
func (s *service) lockSubject(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (erasure.Subject, error) {
	sub := erasure.Subject{UserID: userID, Now: s.deps.Clock.Now()}
	var status string
	err := tx.QueryRow(ctx, `SELECT status, coalesce(phone_e164, '') FROM users WHERE id = $1 AND kind = 'MEMBER' FOR UPDATE`,
		userID).Scan(&status, &sub.Phone)
	switch {
	case db.IsNoRows(err):
		return sub, apperr.Forbidden("", "This account cannot be deleted here.")
	case err != nil:
		return sub, err
	case status == "ANONYMIZED":
		return sub, apperr.Unauthenticated(apperr.CodeSessionRevoked, "This account is already deleted.")
	case status != "ACTIVE":
		return sub, apperr.Forbidden(apperr.CodeAccountBlocked, "This account is not available. Contact support.")
	}
	return sub, nil
}

// checkHolds returns 409 ACCOUNT_DELETION_BLOCKED with every reason the account must stay for now.
func checkHolds(ctx context.Context, tx pgx.Tx, parts []namedParticipant, sub erasure.Subject) error {
	var holds []erasure.Hold
	for _, p := range parts {
		h, err := p.ErasureHolds(ctx, tx, sub)
		if err != nil {
			return fmt.Errorf("erasure: holds of %s: %w", p.name, err)
		}
		holds = append(holds, h...)
	}
	if len(holds) == 0 {
		return nil
	}
	slices.Sort(holds)
	return apperr.Conflict(apperr.CodeAccountDeletionBlocked, "This account cannot be deleted yet.").With("holds", holds)
}

func (s *service) StartDeletion(ctx context.Context, p *auth.Principal, ip string) (identity.Challenge, error) {
	parts, err := s.participants()
	if err != nil {
		return identity.Challenge{}, err
	}
	id, err := s.identity()
	if err != nil {
		return identity.Challenge{}, err
	}
	// Say why the account must stay before spending a code on it.
	if err := s.inTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.lockSubject(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		return checkHolds(ctx, tx, parts, sub)
	}); err != nil {
		return identity.Challenge{}, err
	}
	return id.StartDeletionOTP(ctx, p.UserID, p.Audience, ip)
}

func (s *service) DeleteAccount(ctx context.Context, p *auth.Principal, challengeID uuid.UUID, code string) (Request, error) {
	if !codeRe.MatchString(code) {
		return Request{}, apperr.Validation(apperr.FieldError{Field: "code", Code: "INVALID_CODE", Detail: "Enter the 6-digit code."})
	}
	parts, err := s.participants()
	if err != nil {
		return Request{}, err
	}
	id, err := s.identity()
	if err != nil {
		return Request{}, err
	}
	var (
		out   Request
		check identity.CodeCheck
	)
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.lockSubject(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		// Before the code, so that a refusal does not use it up.
		if err := checkHolds(ctx, tx, parts, sub); err != nil {
			return err
		}
		if check, err = id.CheckDeletionOTP(ctx, tx, sub.Phone, challengeID, code); err != nil || !check.OK() {
			return err // nil for a wrong code: the attempt has to be committed
		}
		out, err = s.erase(ctx, tx, p, parts, sub)
		return err
	})
	if err != nil {
		return Request{}, err
	}
	if err := check.Finish(ctx); err != nil {
		return Request{}, err
	}
	s.deps.Logger.InfoContext(ctx, "account deleted", "log.stream", "security", "user_id", p.UserID, "erasure_request_id", out.ID)
	return out, nil
}

// inTx runs fn in a transaction, again when Postgres broke a deadlock by aborting it.
func (s *service) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	var err error
	for range deadlockRetries {
		if err = db.WithTx(ctx, s.deps.Pool, fn); !db.IsDeadlock(err) {
			return err
		}
	}
	return err
}

// erase applies the whole map and records it.
func (s *service) erase(ctx context.Context, tx pgx.Tx, p *auth.Principal, parts []namedParticipant, sub erasure.Subject) (Request, error) {
	var (
		steps []string
		keep  []uuid.UUID
	)
	for _, part := range parts {
		res, err := part.EraseUser(ctx, tx, sub)
		if err != nil {
			return Request{}, fmt.Errorf("erasure: %s: %w", part.name, err)
		}
		steps = append(steps, res.Steps...)
		keep = append(keep, res.KeepFiles...)
	}
	// Stored answers to earlier requests can hold an order with its address.
	if _, err := tx.Exec(ctx, `DELETE FROM idempotency_keys WHERE principal_id = $1`, sub.UserID.String()); err != nil {
		return Request{}, err
	}
	if _, err := files.New(s.deps).MarkErased(ctx, tx, sub.UserID, keep); err != nil {
		return Request{}, err
	}
	steps = append(steps, "idempotency_keys", "file_objects")
	done, err := json.Marshal(steps)
	if err != nil {
		return Request{}, err
	}
	var waiting bool
	if err := tx.QueryRow(ctx, `SELECT `+filesWaiting, sub.UserID).Scan(&waiting); err != nil {
		return Request{}, err
	}
	out := Request{ID: s.deps.IDs.NewID(), Status: StatusCompleted}
	if waiting {
		out.Status = StatusExecuting
	}
	if err := tx.QueryRow(ctx, `INSERT INTO erasure_requests (id, user_id, source, status, due_at, executed_at, executed_by,
		  steps_completed, created_at)
		VALUES ($1, $2, 'SELF_SERVICE', $3, $4::timestamptz + make_interval(days => coalesce(
		  (SELECT (value #>> '{}')::int FROM app_config WHERE key = 'privacy.erasure_due_days' AND scope_type = 'GLOBAL'), 30)),
		  $4, 'account.delete', $5, $4) RETURNING due_at`,
		out.ID, sub.UserID, out.Status, sub.Now, done).Scan(&out.DueAt); err != nil {
		return Request{}, err
	}
	audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	if !ok {
		return Request{}, fmt.Errorf("erasure: audit service not wired")
	}
	roles := make([]string, len(p.Roles))
	for i, r := range p.Roles {
		roles[i] = string(r)
	}
	changes, err := json.Marshal(map[string]any{"erasureRequestId": out.ID, "app": string(p.Audience), "steps": steps})
	if err != nil {
		return Request{}, err
	}
	if err := audit.Record(ctx, tx, adminaudit.Entry{OccurredAt: sub.Now, ActorType: adminaudit.ActorUser, ActorID: sub.UserID,
		ActorRoles: roles, RequestID: obs.RequestID(ctx), Action: "account.delete", ResourceType: "user", ResourceID: sub.UserID,
		Outcome: adminaudit.OutcomeSuccess, Changes: changes, RetentionClass: adminaudit.RetentionMoney8Y}); err != nil {
		return Request{}, err
	}
	if waiting {
		if err := s.deps.Queue.EnqueueTx(ctx, tx, PurgeFilesArgs{}, queue.InsertOpts{Queue: queue.QueueDefault}); err != nil {
			return Request{}, err
		}
	}
	return out, nil
}

// filesWaiting is true while an object of the person ($1) may still be stored: an erased file whose
// object is not gone, or an upload that never finished (files.SweepAbandoned removes those).
const filesWaiting = `EXISTS (SELECT 1 FROM file_objects WHERE owner_user_id = $1 AND deleted_at IS NULL
	AND status IN ('DELETED','PENDING_UPLOAD'))`

func (s *service) PurgeFiles(ctx context.Context) (int, error) {
	rows, err := s.deps.Pool.Query(ctx, `SELECT id, user_id FROM erasure_requests WHERE status = 'EXECUTING'
		ORDER BY created_at LIMIT $1`, purgeBatch)
	if err != nil {
		return 0, err
	}
	type open struct{ ID, UserID uuid.UUID }
	reqs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[open])
	if err != nil {
		return 0, err
	}
	done := 0
	fs := files.New(s.deps)
	var firstErr error
	for _, r := range reqs {
		if _, err := fs.PurgeErased(ctx, r.UserID); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		tag, err := s.deps.Pool.Exec(ctx, `UPDATE erasure_requests SET status = 'COMPLETED'
			WHERE id = $2 AND status = 'EXECUTING' AND NOT `+filesWaiting, r.UserID, r.ID)
		if err != nil {
			return done, err
		}
		done += int(tag.RowsAffected())
	}
	return done, firstErr
}

// PurgeFilesArgs removes the stored files of deleted accounts. It is queued with a deletion and
// runs every hour for whatever is left.
type PurgeFilesArgs struct{}

// Kind implements queue.JobArgs.
func (PurgeFilesArgs) Kind() string { return "erasure.purge_files" }

type purgeFilesWorker struct {
	queue.WorkerDefaults[PurgeFilesArgs]
	s *service
}

func (w *purgeFilesWorker) Work(ctx context.Context, _ *queue.Job[PurgeFilesArgs]) error {
	n, err := w.s.PurgeFiles(ctx)
	if n > 0 {
		w.s.deps.Logger.InfoContext(ctx, "erasure requests completed", "count", n)
	}
	return err
}

func (s *service) registerJobs(reg *queue.Registry, _ *app.Deps) {
	queue.AddWorker(reg, &purgeFilesWorker{s: s})
	reg.AddPeriodic(time.Hour, PurgeFilesArgs{}, queue.InsertOpts{
		Queue: queue.QueueDefault, UniqueByArgs: true, UniquePeriod: time.Hour,
	})
}

func (s *service) registerRoutes(mux *httpx.Mux, _ *app.Deps) {
	mux.Handle("POST /api/v1/me/erasure-request/otp", httpx.RequireAuth(s.handleStart))
	mux.Handle("POST /api/v1/me/erasure-request", httpx.RequireAuth(s.handleDelete))
}

type otpResponse struct {
	ChallengeID        uuid.UUID `json:"challengeId"`
	ResendAfterSeconds int       `json:"resendAfterSeconds"`
	ExpiresAt          time.Time `json:"expiresAt"`
	Channel            string    `json:"channel"`
}

func (s *service) handleStart(w http.ResponseWriter, r *http.Request) {
	ch, err := s.StartDeletion(r.Context(), httpx.Principal(r), httpx.ClientIP(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, otpResponse{ChallengeID: ch.ID, ResendAfterSeconds: ch.ResendAfterSeconds,
		ExpiresAt: ch.ExpiresAt, Channel: ch.Channel})
}

type deleteBody struct {
	ChallengeID uuid.UUID `json:"challengeId"`
	Code        string    `json:"code"`
}

func (s *service) handleDelete(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[deleteBody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	p := httpx.Principal(r)
	req, err := s.DeleteAccount(r.Context(), p, body.ChallengeID, body.Code)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	s.deps.Cookies.Clear(w, p.Audience)
	httpx.JSON(w, http.StatusAccepted, req)
}
