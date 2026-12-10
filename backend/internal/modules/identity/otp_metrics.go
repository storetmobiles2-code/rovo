package identity

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

// otpMetrics are the OTP abuse metrics (E02-S03). Counters are per replica; Prometheus sums them.
// Alert rules: deploy/observability/prometheus/rules/alerts.yml (group rovo-auth).
type otpMetrics struct {
	sent         *prometheus.CounterVec // audience
	verified     *prometheus.CounterVec // audience
	verifyFailed *prometheus.CounterVec // audience
	challenge    *prometheus.CounterVec // signal, outcome
	locks        prometheus.Counter
	breakerMode  prometheus.Gauge // 0 NORMAL, 1 ALERT, 2 STRICT
	breakerRatio prometheus.Gauge // last hour's sends ÷ baseline
}

func newOTPMetrics(reg prometheus.Registerer) *otpMetrics {
	m := &otpMetrics{
		sent: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rovo_otp_sent_total", Help: "Login OTP codes handed to the SMS provider."}, []string{"audience"}),
		verified: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rovo_otp_verified_total", Help: "Login OTP codes verified successfully."}, []string{"audience"}),
		verifyFailed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rovo_otp_verify_failed_total", Help: "Wrong login OTP codes entered."}, []string{"audience"}),
		challenge: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "rovo_otp_bot_challenge_total",
			Help: "OTP requests that needed a bot challenge, by first risk signal and outcome."}, []string{"signal", "outcome"}),
		locks: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "rovo_otp_phone_locks_total", Help: "Phones locked out of OTP login after too many wrong codes."}),
		breakerMode: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "rovo_otp_breaker_mode", Help: "SMS budget breaker mode: 0 normal, 1 alert (2x baseline), 2 strict (4x)."}),
		breakerRatio: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "rovo_otp_breaker_ratio", Help: "Last hour's OTP sends divided by the trailing-7-day hourly p95 baseline."}),
	}
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	m.sent = register(reg, m.sent)
	m.verified = register(reg, m.verified)
	m.verifyFailed = register(reg, m.verifyFailed)
	m.challenge = register(reg, m.challenge)
	m.locks = register(reg, m.locks)
	m.breakerMode = register(reg, m.breakerMode)
	m.breakerRatio = register(reg, m.breakerRatio)
	return m
}

// register adds c to reg, reusing the collector already there when the same metric was registered
// before (several apps built against one registry). Metrics are best-effort, never fatal.
func register[C prometheus.Collector](reg prometheus.Registerer, c C) C {
	if err := reg.Register(c); err != nil {
		var are prometheus.AlreadyRegisteredError
		if errors.As(err, &are) {
			if existing, ok := are.ExistingCollector.(C); ok {
				return existing
			}
		}
	}
	return c
}

func breakerModeValue(mode string) float64 {
	switch mode {
	case breakerAlert:
		return 1
	case breakerStrict:
		return 2
	}
	return 0
}
