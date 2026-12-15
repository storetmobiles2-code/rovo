//go:build integration

package users_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/app/apptest"
	"github.com/storetmobiles2-code/rovo/backend/internal/seed"
)

const addresses = "/api/v1/me/addresses"

func addressBody(overrides map[string]any) map[string]any {
	b := map[string]any{
		"label":    "HOME",
		"houseNo":  " 4-1-12 ",
		"landmark": "Near the demo temple",
		"pinCode":  "509001",
		"location": map[string]any{"lat": 16.7480, "lng": 78.0200},
	}
	for k, v := range overrides {
		if v == nil {
			delete(b, k)
			continue
		}
		b[k] = v
	}
	return b
}

func code(r *apptest.Response) string { s, _ := r.JSON["code"].(string); return s }

func fieldCodes(r *apptest.Response) map[string]string {
	out := map[string]string{}
	errs, _ := r.JSON["fieldErrors"].([]any)
	for _, e := range errs {
		m, _ := e.(map[string]any)
		f, _ := m["field"].(string)
		c, _ := m["code"].(string)
		out[f] = c
	}
	return out
}

func list(t *testing.T, c *apptest.Client) []map[string]any {
	t.Helper()
	res := c.Do(http.MethodGet, addresses, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	var out []map[string]any
	if err := jsonUnmarshal(res.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAddresses(t *testing.T) {
	env := apptest.New(t)
	env.Seed()
	c := env.Client(apptest.CustomerHost)
	c.Login("+919876500101")

	if got := list(t, c); len(got) != 0 {
		t.Fatalf("new member has addresses: %v", got)
	}

	res := c.Do(http.MethodPost, addresses, addressBody(map[string]any{
		"localityId":           seed.ID("locality", "new-town").String(),
		"buildingStreet":       "  ",
		"deliveryInstructions": "Ring twice",
		"contactPhone":         "+919876500199",
	}))
	if res.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	first, _ := res.JSON["address"].(map[string]any)
	svc, _ := res.JSON["serviceability"].(map[string]any)
	if first["houseNo"] != "4-1-12" || first["isDefault"] != true || first["buildingStreet"] != nil ||
		first["cityName"] != "Mahabubnagar" || first["stateName"] != "Telangana" || svc["status"] != "SERVICEABLE" {
		t.Fatalf("first address = %s", res.Body)
	}
	firstID := first["id"].(string)

	// A second address is not the default unless asked.
	res = c.Do(http.MethodPost, addresses, addressBody(map[string]any{"label": "WORK", "houseNo": "12"}))
	if res.Code != http.StatusCreated || res.JSON["address"].(map[string]any)["isDefault"] != false {
		t.Fatalf("second = %d %s", res.Code, res.Body)
	}
	secondID := res.JSON["address"].(map[string]any)["id"].(string)
	got := list(t, c)
	if len(got) != 2 || got[0]["id"] != firstID {
		t.Fatalf("list = %v", got)
	}

	// Making the second the default moves the flag.
	res = c.Do(http.MethodPatch, addresses+"/"+secondID, addressBody(map[string]any{
		"label": "OTHER", "labelCustom": "Gym", "houseNo": "12", "isDefault": true,
	}))
	if res.Code != http.StatusOK || res.JSON["isDefault"] != true || res.JSON["labelCustom"] != "Gym" {
		t.Fatalf("patch = %d %s", res.Code, res.Body)
	}
	got = list(t, c)
	if got[0]["id"] != secondID || got[1]["isDefault"] != false {
		t.Fatalf("after default move = %v", got)
	}

	// Ruling 13: landmark, PIN and pin are required; text limits hold.
	res = c.Do(http.MethodPost, addresses, addressBody(map[string]any{
		"landmark": "ab", "pinCode": "012345", "location": nil, "houseNo": "", "label": "FLAT",
		"deliveryInstructions": string(make([]byte, 201)),
	}))
	fc := fieldCodes(res)
	if res.Code != http.StatusBadRequest || fc["landmark"] != "TOO_SHORT" || fc["pinCode"] != "INVALID_FORMAT" ||
		fc["location"] != "REQUIRED" || fc["houseNo"] != "REQUIRED" || fc["label"] != "INVALID_VALUE" {
		t.Errorf("invalid = %d %s", res.Code, res.Body)
	}
	if res := c.Do(http.MethodPost, addresses, addressBody(map[string]any{"landmark": nil})); fieldCodes(res)["landmark"] != "REQUIRED" {
		t.Errorf("missing landmark = %d %s", res.Code, res.Body)
	}
	if res := c.Do(http.MethodPost, addresses, addressBody(map[string]any{"floor": "2"})); res.Code != http.StatusBadRequest {
		t.Errorf("unknown field = %d", res.Code)
	}
	// A pin outside every zone is refused, so the app can offer the waitlist.
	res = c.Do(http.MethodPost, addresses, addressBody(map[string]any{"location": map[string]any{"lat": 17.3850, "lng": 78.4867}}))
	if res.Code != http.StatusUnprocessableEntity || code(res) != "OUTSIDE_SERVICE_AREA" {
		t.Errorf("outside = %d %s", res.Code, res.Body)
	}
	// A locality from another city does not fit.
	res = c.Do(http.MethodPost, addresses, addressBody(map[string]any{"localityId": uuid.NewString()}))
	if fieldCodes(res)["localityId"] != "INVALID_VALUE" {
		t.Errorf("unknown locality = %d %s", res.Code, res.Body)
	}

	// Another member sees none of these and cannot change them.
	other := env.Client(apptest.CustomerHost)
	other.Login("+919876500102")
	if got := list(t, other); len(got) != 0 {
		t.Errorf("other member sees %v", got)
	}
	if res := other.Do(http.MethodPatch, addresses+"/"+firstID, addressBody(nil)); res.Code != http.StatusNotFound {
		t.Errorf("other patch = %d", res.Code)
	}
	if res := other.Do(http.MethodDelete, addresses+"/"+firstID, nil); res.Code != http.StatusNotFound {
		t.Errorf("other delete = %d", res.Code)
	}

	// Deleting the default promotes another.
	if res := c.Do(http.MethodDelete, addresses+"/"+secondID, nil); res.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", res.Code, res.Body)
	}
	got = list(t, c)
	if len(got) != 1 || got[0]["id"] != firstID || got[0]["isDefault"] != true {
		t.Fatalf("after delete = %v", got)
	}
	if res := c.Do(http.MethodDelete, addresses+"/"+secondID, nil); res.Code != http.StatusNotFound {
		t.Errorf("delete twice = %d", res.Code)
	}

	// Ten addresses at most.
	for i := 0; i < 9; i++ {
		if res := c.Do(http.MethodPost, addresses, addressBody(map[string]any{"houseNo": fmt.Sprint(100 + i)})); res.Code != http.StatusCreated {
			t.Fatalf("address %d = %d %s", i+2, res.Code, res.Body)
		}
	}
	res = c.Do(http.MethodPost, addresses, addressBody(nil))
	if res.Code != http.StatusUnprocessableEntity || code(res) != "ADDRESS_LIMIT_REACHED" {
		t.Errorf("eleventh = %d %s", res.Code, res.Body)
	}

	// Addresses belong to the customer app.
	if res := env.Client(apptest.RestaurantHost).Do(http.MethodGet, addresses, nil); res.Code == http.StatusOK {
		t.Errorf("restaurant host = %d", res.Code)
	}
	anon := env.Client(apptest.CustomerHost)
	if res := anon.Do(http.MethodGet, addresses, nil); res.Code != http.StatusUnauthorized {
		t.Errorf("anonymous = %d", res.Code)
	}

	// The profile mirrors at most one default address.
	var n int
	if err := env.DB.Pool.QueryRow(context.Background(), `SELECT count(*) FROM customer_addresses a
		JOIN customer_profiles p ON p.default_address_id = a.id`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n > 1 {
		t.Errorf("profiles point at %d defaults", n)
	}
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
