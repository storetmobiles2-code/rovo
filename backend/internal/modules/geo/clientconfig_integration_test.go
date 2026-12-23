//go:build integration

package geo_test

import (
	"net/http"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
)

func TestClientConfigNeverInventsCompanyDetails(t *testing.T) {
	env := apptest.New(t)
	env.Seed()
	for _, host := range []string{apptest.CustomerHost, apptest.RestaurantHost, apptest.RiderHost} {
		res := env.Client(host).Do(http.MethodGet, "/api/v1/config/client", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", host, res.Code, res.Body)
		}
		if cities, _ := res.JSON["cities"].([]any); len(cities) != 1 {
			t.Errorf("%s: cities = %v", host, res.JSON["cities"])
		}
		for _, group := range []string{"support", "company", "grievanceOfficer", "legalLinks"} {
			m, ok := res.JSON[group].(map[string]any)
			if !ok || len(m) == 0 {
				t.Fatalf("%s: %s = %v", host, group, res.JSON[group])
			}
			for k, v := range m {
				if v != nil {
					t.Errorf("%s: unset %s.%s must be null, got %v", host, group, k, v)
				}
			}
		}
	}
}

func TestClientConfigPublishesConfiguredDetails(t *testing.T) {
	env := apptest.NewWith(t, map[string]string{
		"ROVO_CUSTOMER_BASE_URL": "https://app.example.com/",
		"ROVO_LEGAL_NAME":        "Test Company",
		"ROVO_SUPPORT_PHONE":     "+910000000000",
		"ROVO_GRIEVANCE_NAME":    "Test Officer",
	})
	res := env.Client(apptest.CustomerHost).Do(http.MethodGet, "/api/v1/config/client", nil)
	field := func(group, k string) any { return res.JSON[group].(map[string]any)[k] }
	if res.Code != http.StatusOK || field("company", "legalName") != "Test Company" ||
		field("support", "phone") != "+910000000000" || field("grievanceOfficer", "name") != "Test Officer" ||
		field("legalLinks", "privacy") != "https://app.example.com/legal/privacy" ||
		field("legalLinks", "deleteAccount") != "https://app.example.com/legal/delete-account" {
		t.Fatalf("config = %d %v", res.Code, res.JSON)
	}
	if field("company", "gstin") != nil {
		t.Errorf("gstin = %v, want null", field("company", "gstin"))
	}
}
