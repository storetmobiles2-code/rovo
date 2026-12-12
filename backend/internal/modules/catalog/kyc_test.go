package catalog

import (
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
)

func TestKYCViewer(t *testing.T) {
	admin := func(r auth.Role) *auth.Principal {
		return &auth.Principal{Audience: auth.AudienceAdmin, Roles: []auth.Role{r}}
	}
	cases := []struct {
		name string
		p    *auth.Principal
		doc  string
		want bool
	}{
		{"super sees PAN", admin(auth.RoleAdminSuper), DocPANCard, true},
		{"ops sees FSSAI", admin(auth.RoleAdminOps), DocFSSAILicense, true},
		{"finance sees bank proof", admin(auth.RoleAdminFinance), DocBankProof, true},
		{"finance does not see PAN", admin(auth.RoleAdminFinance), DocPANCard, false},
		{"support sees nothing", admin(auth.RoleAdminSupport), DocBankProof, false},
		{"owner role off the admin host", &auth.Principal{Audience: auth.AudienceRestaurant, Roles: []auth.Role{auth.RoleAdminSuper}}, DocPANCard, false},
		{"no caller", nil, DocPANCard, false},
	}
	for _, c := range cases {
		if got := kycViewer(c.p, c.doc); got != c.want {
			t.Errorf("%s: kycViewer = %v, want %v", c.name, got, c.want)
		}
	}
}
