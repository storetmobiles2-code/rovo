package identity

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestSubnetOf(t *testing.T) {
	cases := map[string]string{
		"203.0.113.77":           "203.0.113.0/24",
		"::ffff:203.0.113.77":    "203.0.113.0/24",
		"2001:db8:abcd:12:34::1": "2001:db8:abcd::/48",
		"not-an-ip":              "",
		"":                       "",
	}
	for in, want := range cases {
		if got := subnetOf(in); got != want {
			t.Errorf("subnetOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNextBreakerMode(t *testing.T) {
	cases := []struct {
		current string
		ratio   float64
		want    string
	}{
		{breakerNormal, 1.9, breakerNormal},
		{breakerNormal, 2, breakerAlert},
		{breakerNormal, 4, breakerStrict},
		{breakerAlert, 1.5, breakerNormal},
		{breakerStrict, 3.9, breakerStrict}, // hysteresis: strict holds above 2×
		{breakerStrict, 2, breakerStrict},
		{breakerStrict, 1.99, breakerNormal},
	}
	for _, tc := range cases {
		if got := nextBreakerMode(tc.current, tc.ratio); got != tc.want {
			t.Errorf("nextBreakerMode(%s, %v) = %s, want %s", tc.current, tc.ratio, got, tc.want)
		}
	}
}

func TestOTPMetricsShareARegistry(t *testing.T) {
	reg := prometheus.NewRegistry()
	a, b := newOTPMetrics(reg), newOTPMetrics(reg)
	a.sent.WithLabelValues("customer").Inc()
	b.sent.WithLabelValues("customer").Inc()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	var got float64
	for _, mf := range mfs {
		if mf.GetName() == "rovo_otp_sent_total" {
			for _, m := range mf.GetMetric() {
				got += m.GetCounter().GetValue()
			}
		}
	}
	if got != 2 {
		t.Errorf("rovo_otp_sent_total = %v, want 2 (both instances use one collector)", got)
	}
}
