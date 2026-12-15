package users

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	pgeo "github.com/storetmobiles2-code/rovo/backend/internal/platform/geo"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// MaxAddresses is how many saved addresses a member may keep (CUS-ADDR-004).
const MaxAddresses = 10

const addressMaxBody = 8 << 10

var (
	pinCodeRe = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	// indianMobileRe is schema Phone: an Indian mobile number in E.164.
	indianMobileRe = regexp.MustCompile(`^\+91[6-9][0-9]{9}$`)
)

// AddressInput is schema CreateAddressRequest. Create and update both take the whole address.
type AddressInput struct {
	Label                string      `json:"label"`
	LabelCustom          *string     `json:"labelCustom"`
	HouseNo              string      `json:"houseNo"`
	BuildingStreet       *string     `json:"buildingStreet"`
	LocalityID           *uuid.UUID  `json:"localityId"`
	AreaText             *string     `json:"areaText"`
	Landmark             string      `json:"landmark"`
	PinCode              string      `json:"pinCode"`
	Location             *pgeo.Point `json:"location"`
	LocationAccuracyM    *int        `json:"locationAccuracyM"`
	ContactName          *string     `json:"contactName"`
	ContactPhone         *string     `json:"contactPhone"`
	DeliveryInstructions *string     `json:"deliveryInstructions"`
	IsDefault            *bool       `json:"isDefault"`
}

// AddressView is schema Address.
type AddressView struct {
	ID                   uuid.UUID  `json:"id"`
	Label                string     `json:"label"`
	LabelCustom          *string    `json:"labelCustom"`
	HouseNo              string     `json:"houseNo"`
	BuildingStreet       *string    `json:"buildingStreet"`
	LocalityID           *uuid.UUID `json:"localityId"`
	AreaText             *string    `json:"areaText"`
	Landmark             string     `json:"landmark"`
	CityName             string     `json:"cityName"`
	StateName            string     `json:"stateName"`
	PinCode              string     `json:"pinCode"`
	Location             pgeo.Point `json:"location"`
	ContactName          *string    `json:"contactName"`
	ContactPhone         *string    `json:"contactPhone"`
	DeliveryInstructions *string    `json:"deliveryInstructions"`
	IsDefault            bool       `json:"isDefault"`
}

// savedAddress is the createAddress 201 body: the address and the serviceability of its pin.
type savedAddress struct {
	Address        AddressView            `json:"address"`
	Serviceability geo.ServiceabilityView `json:"serviceability"`
}

// trimmed returns the trimmed value of an optional text field, nil when it is absent or blank.
func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

// normalise trims the input and checks it against CreateAddressRequest and ruling 13 (house
// number, landmark, PIN and map pin required).
func (in *AddressInput) normalise() error {
	var fields []apperr.FieldError
	bad := func(field, code, detail string) {
		fields = append(fields, apperr.FieldError{Field: field, Code: code, Detail: detail})
	}
	length := func(field string, s *string, minLen, maxLen int) {
		if s == nil {
			return
		}
		n := utf8.RuneCountInString(*s)
		switch {
		case n < minLen && n == 0:
			bad(field, "REQUIRED", "is required")
		case n < minLen:
			bad(field, "TOO_SHORT", "is too short")
		case n > maxLen:
			bad(field, "TOO_LONG", "is too long")
		}
	}

	switch in.Label {
	case "HOME", "WORK", "OTHER":
	case "":
		bad("label", "REQUIRED", "is required")
	default:
		bad("label", "INVALID_VALUE", "must be HOME, WORK or OTHER")
	}
	in.HouseNo = strings.TrimSpace(in.HouseNo)
	in.Landmark = strings.TrimSpace(in.Landmark)
	in.PinCode = strings.TrimSpace(in.PinCode)
	in.LabelCustom = trimmed(in.LabelCustom)
	if in.Label != "OTHER" {
		in.LabelCustom = nil
	}
	in.BuildingStreet = trimmed(in.BuildingStreet)
	in.AreaText = trimmed(in.AreaText)
	in.ContactName = trimmed(in.ContactName)
	in.ContactPhone = trimmed(in.ContactPhone)
	in.DeliveryInstructions = trimmed(in.DeliveryInstructions)

	length("houseNo", &in.HouseNo, 1, 100)
	length("landmark", &in.Landmark, 3, 150)
	length("labelCustom", in.LabelCustom, 0, 30)
	length("buildingStreet", in.BuildingStreet, 0, 150)
	length("areaText", in.AreaText, 0, 100)
	length("contactName", in.ContactName, 0, 100)
	length("deliveryInstructions", in.DeliveryInstructions, 0, 200)
	switch {
	case in.PinCode == "":
		bad("pinCode", "REQUIRED", "is required")
	case !pinCodeRe.MatchString(in.PinCode):
		bad("pinCode", "INVALID_FORMAT", "must be a 6-digit PIN code")
	}
	if in.ContactPhone != nil && !indianMobileRe.MatchString(*in.ContactPhone) {
		bad("contactPhone", "INVALID_FORMAT", "must be an Indian mobile number in +91 format")
	}
	if in.LocationAccuracyM != nil && *in.LocationAccuracyM < 0 {
		bad("locationAccuracyM", "OUT_OF_RANGE", "must not be negative")
	}
	if in.Location == nil {
		bad("location", "REQUIRED", "drop a pin on the map")
	}
	if len(fields) > 0 {
		return apperr.Validation(fields...)
	}
	if !in.Location.Valid() {
		return apperr.BadRequest(apperr.CodeInvalidLocation, "Location is not valid.")
	}
	return nil
}

func (s *service) geo() (geo.Service, error) {
	g, ok := s.deps.Service(app.ServiceGeo).(geo.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Location service unavailable.")
	}
	return g, nil
}

// placeAddress resolves the pin to the city the address belongs to. A pin outside every zone is
// refused: an address must sit in a city rovo covers (E03-S04), and the customer is offered the
// waitlist instead (CUS-ADDR-003). A city that is not live yet, or a paused zone, is saved.
func (s *service) placeAddress(ctx context.Context, in *AddressInput) (geo.Coverage, string, string, error) {
	g, err := s.geo()
	if err != nil {
		return geo.Coverage{}, "", "", err
	}
	cov, err := g.Resolve(ctx, *in.Location)
	if err != nil {
		return geo.Coverage{}, "", "", err
	}
	if cov.Status == geo.StatusOutsideService {
		return geo.Coverage{}, "", "", apperr.Unprocessable(apperr.CodeOutsideServiceArea,
			"We don't deliver here yet.")
	}
	if in.LocalityID != nil {
		var ok bool
		err := s.deps.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM localities
			WHERE id = $1 AND city_id = $2 AND is_active)`, *in.LocalityID, cov.CityID).Scan(&ok)
		if err != nil {
			return geo.Coverage{}, "", "", err
		}
		if !ok {
			return geo.Coverage{}, "", "", apperr.Validation(apperr.FieldError{Field: "localityId",
				Code: "INVALID_VALUE", Detail: "is not a locality of this city"})
		}
	}
	var cityName, stateName string
	if err := s.deps.Pool.QueryRow(ctx, `SELECT name, state_name FROM cities WHERE id = $1`, cov.CityID).
		Scan(&cityName, &stateName); err != nil {
		return geo.Coverage{}, "", "", err
	}
	return cov, cityName, stateName, nil
}

const addressColumns = `id, label, label_custom, house_no, building_street, locality_id, area_text, landmark,
	city_name, state_name, pin_code::text, ST_Y(location::geometry), ST_X(location::geometry), contact_name,
	contact_phone_e164, delivery_instructions, is_default`

func scanAddress(row pgx.Row) (AddressView, error) {
	var a AddressView
	err := row.Scan(&a.ID, &a.Label, &a.LabelCustom, &a.HouseNo, &a.BuildingStreet, &a.LocalityID, &a.AreaText,
		&a.Landmark, &a.CityName, &a.StateName, &a.PinCode, &a.Location.Lat, &a.Location.Lng, &a.ContactName,
		&a.ContactPhone, &a.DeliveryInstructions, &a.IsDefault)
	return a, err
}

func (s *service) ListAddresses(ctx context.Context, userID uuid.UUID) ([]Address, error) {
	views, err := s.addressViews(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Address, 0, len(views))
	for _, v := range views {
		out = append(out, v.address())
	}
	return out, nil
}

func (v AddressView) address() Address {
	a := Address{ID: v.ID, HouseNo: v.HouseNo, Landmark: v.Landmark, PinCode: v.PinCode,
		Lat: v.Location.Lat, Lng: v.Location.Lng}
	if v.BuildingStreet != nil {
		a.BuildingStreet = *v.BuildingStreet
	}
	if v.LocalityID != nil {
		a.LocalityID = *v.LocalityID
	}
	return a
}

// addressViews lists the member's addresses, the default first, then the most recently used or
// saved.
func (s *service) addressViews(ctx context.Context, userID uuid.UUID) ([]AddressView, error) {
	rows, err := s.deps.Pool.Query(ctx, `SELECT `+addressColumns+` FROM customer_addresses WHERE user_id = $1
		ORDER BY is_default DESC, COALESCE(last_used_at, created_at) DESC, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AddressView{}
	for rows.Next() {
		a, err := scanAddress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// lockMember serialises address changes for one member, so the cap and the single default hold
// under concurrent requests.
func lockMember(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 AND status = 'ACTIVE' FOR UPDATE`, userID).Scan(&id)
	if db.IsNoRows(err) {
		return apperr.NotFound("User not found.")
	}
	return err
}

// makeDefault marks one address as the member's default and mirrors it on the customer profile.
func makeDefault(ctx context.Context, tx pgx.Tx, userID, addressID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE customer_addresses SET is_default = false
		WHERE user_id = $1 AND is_default AND id <> $2`, userID, addressID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE customer_addresses SET is_default = true WHERE id = $1`, addressID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE customer_profiles SET default_address_id = $2 WHERE user_id = $1`, userID, addressID)
	return err
}

// CreateAddress saves a new address and returns it with the coverage of its pin. The member's
// first address becomes the default.
func (s *service) CreateAddress(ctx context.Context, userID uuid.UUID, in AddressInput) (AddressView, geo.Coverage, error) {
	if err := in.normalise(); err != nil {
		return AddressView{}, geo.Coverage{}, err
	}
	cov, cityName, stateName, err := s.placeAddress(ctx, &in)
	if err != nil {
		return AddressView{}, geo.Coverage{}, err
	}
	id := uuid.Must(uuid.NewV7())
	view, err := db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (AddressView, error) {
		if err := lockMember(ctx, tx, userID); err != nil {
			return AddressView{}, err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM customer_addresses WHERE user_id = $1`, userID).
			Scan(&count); err != nil {
			return AddressView{}, err
		}
		if count >= MaxAddresses {
			return AddressView{}, apperr.Unprocessable(apperr.CodeAddressLimitReached,
				"You can save up to 10 addresses. Delete one to add another.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_addresses (id, user_id, city_id, locality_id, label, label_custom,
				house_no, building_street, area_text, landmark, city_name, state_name, pin_code, location, location_accuracy_m,
				contact_name, contact_phone_e164, delivery_instructions)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13, ST_SetSRID(ST_MakePoint($14, $15), 4326)::geography,
				$16,$17,$18,$19)`,
			id, userID, cov.CityID, in.LocalityID, in.Label, in.LabelCustom, in.HouseNo, in.BuildingStreet, in.AreaText,
			in.Landmark, cityName, stateName, in.PinCode, in.Location.Lng, in.Location.Lat, in.LocationAccuracyM,
			in.ContactName, in.ContactPhone, in.DeliveryInstructions); err != nil {
			return AddressView{}, err
		}
		if count == 0 || (in.IsDefault != nil && *in.IsDefault) {
			if err := makeDefault(ctx, tx, userID, id); err != nil {
				return AddressView{}, err
			}
		}
		return scanAddress(tx.QueryRow(ctx, `SELECT `+addressColumns+` FROM customer_addresses WHERE id = $1`, id))
	})
	if err != nil {
		return AddressView{}, geo.Coverage{}, err
	}
	return view, cov, nil
}

// UpdateAddress replaces a saved address. Orders already placed keep the address they were
// placed with (CUS-ADDR-004): they hold their own copy. Setting isDefault false on the default
// leaves it the default; the member picks another address to move it.
func (s *service) UpdateAddress(ctx context.Context, userID, addressID uuid.UUID, in AddressInput) (AddressView, error) {
	if err := in.normalise(); err != nil {
		return AddressView{}, err
	}
	cov, cityName, stateName, err := s.placeAddress(ctx, &in)
	if err != nil {
		return AddressView{}, err
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (AddressView, error) {
		if err := lockMember(ctx, tx, userID); err != nil {
			return AddressView{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE customer_addresses SET city_id = $3, locality_id = $4, label = $5,
				label_custom = $6, house_no = $7, building_street = $8, area_text = $9, landmark = $10, city_name = $11,
				state_name = $12, pin_code = $13, location = ST_SetSRID(ST_MakePoint($14, $15), 4326)::geography,
				location_accuracy_m = $16, contact_name = $17, contact_phone_e164 = $18, delivery_instructions = $19
			WHERE id = $1 AND user_id = $2`,
			addressID, userID, cov.CityID, in.LocalityID, in.Label, in.LabelCustom, in.HouseNo, in.BuildingStreet,
			in.AreaText, in.Landmark, cityName, stateName, in.PinCode, in.Location.Lng, in.Location.Lat,
			in.LocationAccuracyM, in.ContactName, in.ContactPhone, in.DeliveryInstructions)
		if err != nil {
			return AddressView{}, err
		}
		if tag.RowsAffected() == 0 {
			return AddressView{}, apperr.NotFound("Address not found.")
		}
		if in.IsDefault != nil && *in.IsDefault {
			if err := makeDefault(ctx, tx, userID, addressID); err != nil {
				return AddressView{}, err
			}
		}
		return scanAddress(tx.QueryRow(ctx, `SELECT `+addressColumns+` FROM customer_addresses WHERE id = $1`, addressID))
	})
}

// DeleteAddress removes a saved address for good. When it was the default, the most recently
// used or saved of the others takes its place.
func (s *service) DeleteAddress(ctx context.Context, userID, addressID uuid.UUID) error {
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		if err := lockMember(ctx, tx, userID); err != nil {
			return err
		}
		var wasDefault bool
		err := tx.QueryRow(ctx, `DELETE FROM customer_addresses WHERE id = $1 AND user_id = $2 RETURNING is_default`,
			addressID, userID).Scan(&wasDefault)
		if db.IsNoRows(err) {
			return apperr.NotFound("Address not found.")
		}
		if err != nil || !wasDefault {
			return err
		}
		var next uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM customer_addresses WHERE user_id = $1
			ORDER BY COALESCE(last_used_at, created_at) DESC, id LIMIT 1`, userID).Scan(&next)
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return makeDefault(ctx, tx, userID, next)
	})
}

func (s *service) registerAddressRoutes(mux *httpx.Mux) {
	mux.Handle("GET /api/v1/me/addresses", httpx.RequireAuth(customerOnly(s.handleListAddresses)))
	mux.Handle("POST /api/v1/me/addresses", httpx.RequireAuth(customerOnly(s.handleCreateAddress)))
	mux.Handle("PATCH /api/v1/me/addresses/{id}", httpx.RequireAuth(customerOnly(s.handleUpdateAddress)))
	mux.Handle("DELETE /api/v1/me/addresses/{id}", httpx.RequireAuth(customerOnly(s.handleDeleteAddress)))
}

// customerOnly hides delivery addresses from the restaurant, rider and admin hosts: they are a
// customer-app concept, like the cart.
func customerOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceCustomer {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		next(w, r)
	}
}

func addressID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, apperr.NotFound("Address not found.")
	}
	return id, nil
}

func (s *service) handleListAddresses(w http.ResponseWriter, r *http.Request) {
	out, err := s.addressViews(r.Context(), httpx.Principal(r).UserID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *service) handleCreateAddress(w http.ResponseWriter, r *http.Request) {
	in, err := httpx.DecodeJSON[AddressInput](w, r, addressMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	view, cov, err := s.CreateAddress(r.Context(), httpx.Principal(r).UserID, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, savedAddress{Address: view, Serviceability: cov.View(geo.Locale(r))})
}

func (s *service) handleUpdateAddress(w http.ResponseWriter, r *http.Request) {
	id, err := addressID(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	in, err := httpx.DecodeJSON[AddressInput](w, r, addressMaxBody)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	out, err := s.UpdateAddress(r.Context(), httpx.Principal(r).UserID, id, in)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (s *service) handleDeleteAddress(w http.ResponseWriter, r *http.Request) {
	id, err := addressID(r)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := s.DeleteAddress(r.Context(), httpx.Principal(r).UserID, id); err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
