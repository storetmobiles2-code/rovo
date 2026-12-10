package identity

import (
	"context"
	"math"
	"time"

	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// Global SMS budget breaker (doc 12 §2.2): compare the last hour's OTP sends with the trailing
// 7-day hourly p95. At 2× the baseline it alerts; at 4× it turns on strict mode (bot challenge for
// everyone, per-IP hard limits). Strict mode ends only once sends fall back under 2×.
const (
	breakerNormal = "NORMAL"
	breakerAlert  = "ALERT"
	breakerStrict = "STRICT"

	breakerAlertRatio   = 2.0
	breakerStrictRatio  = 4.0
	breakerEvery        = 5 * time.Minute
	defaultBreakerFloor = 60
)

// BreakerState is the SMS budget breaker after an evaluation.
type BreakerState struct {
	Mode          string
	Baseline      int // trailing-7-day hourly p95, raised to the configured floor
	LastHourSends int
	Ratio         float64
}

func (s *service) breakerMode(ctx context.Context) (string, error) {
	var mode string
	err := s.deps.Pool.QueryRow(ctx, `SELECT mode FROM otp_breaker_state WHERE id = 1`).Scan(&mode)
	return mode, err
}

func (s *service) breakerFloor() int {
	if s.deps.Config != nil && s.deps.Config.OTPBreakerFloor > 0 {
		return s.deps.Config.OTPBreakerFloor
	}
	return defaultBreakerFloor
}

// nextBreakerMode applies the thresholds with hysteresis on the way out of strict mode.
func nextBreakerMode(current string, ratio float64) string {
	switch {
	case ratio >= breakerStrictRatio:
		return breakerStrict
	case ratio >= breakerAlertRatio:
		if current == breakerStrict {
			return breakerStrict
		}
		return breakerAlert
	}
	return breakerNormal
}

// EvaluateOTPBreaker recomputes the breaker from otp_challenges and stores the new mode.
func (s *service) EvaluateOTPBreaker(ctx context.Context) (BreakerState, error) {
	now := s.deps.Clock.Now()
	var st BreakerState
	var p95 float64
	var current string
	err := s.deps.Pool.QueryRow(ctx, `
		WITH hours AS (
		  SELECT h FROM generate_series(date_trunc('hour', $1::timestamptz) - interval '168 hours',
		                                date_trunc('hour', $1::timestamptz) - interval '1 hour', interval '1 hour') AS h
		), counts AS (
		  SELECT count(c.id) AS n FROM hours
		  LEFT JOIN otp_challenges c ON c.purpose = 'LOGIN' AND c.created_at >= hours.h AND c.created_at < hours.h + interval '1 hour'
		  GROUP BY hours.h
		)
		SELECT (SELECT coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY n), 0) FROM counts),
		       (SELECT count(*) FROM otp_challenges WHERE purpose = 'LOGIN' AND created_at > $1::timestamptz - interval '1 hour'),
		       (SELECT mode FROM otp_breaker_state WHERE id = 1)`, now).Scan(&p95, &st.LastHourSends, &current)
	if err != nil {
		return st, err
	}
	st.Baseline = max(int(math.Ceil(p95)), s.breakerFloor())
	st.Ratio = float64(st.LastHourSends) / float64(st.Baseline)
	st.Mode = nextBreakerMode(current, st.Ratio)
	if _, err := s.deps.Pool.Exec(ctx, `UPDATE otp_breaker_state SET
		  mode = $1, baseline_hourly = $2, last_hour_sends = $3, evaluated_at = $4,
		  mode_since = CASE WHEN mode <> $1 THEN $4 ELSE mode_since END
		WHERE id = 1`, st.Mode, st.Baseline, st.LastHourSends, now); err != nil {
		return st, err
	}
	s.metrics.breakerMode.Set(breakerModeValue(st.Mode))
	s.metrics.breakerRatio.Set(st.Ratio)
	if st.Mode != current {
		log := s.deps.Logger.WarnContext
		if st.Mode == breakerStrict {
			log = s.deps.Logger.ErrorContext
		}
		log(ctx, "otp sms budget breaker changed mode", "log.stream", "security",
			"from", current, "to", st.Mode, "last_hour_sends", st.LastHourSends, "baseline", st.Baseline)
	}
	return st, nil
}

// OTPBreakerArgs is the periodic SMS budget breaker evaluation.
type OTPBreakerArgs struct{}

// Kind implements queue.JobArgs.
func (OTPBreakerArgs) Kind() string { return "identity.otp_breaker" }

type otpBreakerWorker struct {
	queue.WorkerDefaults[OTPBreakerArgs]
	s *service
}

func (w *otpBreakerWorker) Work(ctx context.Context, _ *queue.Job[OTPBreakerArgs]) error {
	_, err := w.s.EvaluateOTPBreaker(ctx)
	return err
}

func (s *service) registerOTPJobs(reg *queue.Registry, _ *platform.Deps) {
	queue.AddWorker(reg, &otpBreakerWorker{s: s})
	reg.AddPeriodic(breakerEvery, OTPBreakerArgs{}, queue.InsertOpts{
		Queue: queue.QueueDefault, UniqueByArgs: true, UniquePeriod: breakerEvery,
	})
}
