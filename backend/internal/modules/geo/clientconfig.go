package geo

import (
	"net/http"
	"strings"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/config"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

// clientConfigView is schema ClientConfig: public start-up configuration for every app. It lives
// in geo because geo owns the city list; the rest comes from the process configuration.
type clientConfigView struct {
	Cities             []City            `json:"cities"`
	MinVersions        map[string]string `json:"minVersions"`
	Features           map[string]bool   `json:"features"`
	TileStyleURL       *string           `json:"tileStyleUrl"`
	PushVAPIDPublicKey *string           `json:"pushVapidPublicKey"`
	Support            supportView       `json:"support"`
	Company            companyView       `json:"company"`
	GrievanceOfficer   grievanceView     `json:"grievanceOfficer"`
	LegalLinks         legalLinksView    `json:"legalLinks"`
}

type supportView struct {
	Phone    *string `json:"phone"`
	WhatsApp *string `json:"whatsapp"`
	Email    *string `json:"email"`
	Hours    *string `json:"hours"`
}

type companyView struct {
	LegalName *string `json:"legalName"`
	Address   *string `json:"address"`
	CIN       *string `json:"cin"`
	GSTIN     *string `json:"gstin"`
	FSSAI     *string `json:"fssaiLicenseNo"`
}

type grievanceView struct {
	Name        *string `json:"name"`
	Designation *string `json:"designation"`
	Phone       *string `json:"phone"`
	Email       *string `json:"email"`
}

type legalLinksView struct {
	Privacy *string `json:"privacy"`
	Terms   *string `json:"terms"`
	Refunds *string `json:"refunds"`
	Contact *string `json:"contact"`
	// DeleteAccount is the page Google Play asks for: how to delete an account without the app.
	DeleteAccount *string `json:"deleteAccount"`
}

// orNil renders an unset value as JSON null, so an app can tell "not published" from a value.
func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func newClientConfig(cfg *config.Config, cities []City) clientConfigView {
	if cities == nil {
		cities = []City{}
	}
	b := cfg.Business
	link := func(path string) *string {
		if cfg.CustomerBaseURL == "" {
			return nil
		}
		return orNil(strings.TrimRight(cfg.CustomerBaseURL, "/") + path)
	}
	return clientConfigView{
		Cities:      cities,
		MinVersions: map[string]string{},
		// Launch scope is cash on delivery only (doc 34).
		Features:           map[string]bool{"cashOnDelivery": true, "onlinePayment": false},
		PushVAPIDPublicKey: orNil(cfg.PushVAPIDPublicKey),
		Support: supportView{
			Phone: orNil(b.SupportPhone), WhatsApp: orNil(b.SupportWhatsApp),
			Email: orNil(b.SupportEmail), Hours: orNil(b.SupportHours),
		},
		Company: companyView{
			LegalName: orNil(b.LegalName), Address: orNil(b.Address),
			CIN: orNil(b.CIN), GSTIN: orNil(b.GSTIN), FSSAI: orNil(b.FSSAI),
		},
		GrievanceOfficer: grievanceView{
			Name: orNil(b.GrievanceName), Designation: orNil(b.GrievanceDesignation),
			Phone: orNil(b.GrievancePhone), Email: orNil(b.GrievanceEmail),
		},
		LegalLinks: legalLinksView{
			Privacy: link("/legal/privacy"), Terms: link("/legal/terms"), Refunds: link("/legal/refunds"),
			Contact: link("/legal/contact"), DeleteAccount: link("/legal/delete-account"),
		},
	}
}

func (s *service) handleClientConfig(w http.ResponseWriter, r *http.Request) {
	cities, err := s.Cities(r.Context())
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.JSON(w, http.StatusOK, newClientConfig(s.deps.Config, cities))
}
