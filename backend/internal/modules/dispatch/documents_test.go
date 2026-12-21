package dispatch

import (
	"reflect"
	"testing"
)

func TestRequirements(t *testing.T) {
	codes := func(rs []Requirement) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.Code)
		}
		return out
	}
	if got := codes(requirements("SCOOTER")); !reflect.DeepEqual(got, []string{"SELFIE", "DRIVING_LICENSE", "VEHICLE_RC"}) {
		t.Errorf("scooter = %v", got)
	}
	if got := codes(requirements("BICYCLE")); !reflect.DeepEqual(got, []string{"SELFIE", "ID_PROOF"}) {
		t.Errorf("bicycle = %v", got)
	}

	docs := []RiderDocument{
		{DocType: DocSelfie, Status: DocRejected},
		{DocType: DocSelfie, Status: DocPending},
		{DocType: DocOtherOVD, Status: DocRejected},
	}
	got := withStatus(requirements("EV_CYCLE"), docs)
	if got[0].Status != DocPending || got[1].Status != DocRejected {
		t.Errorf("statuses = %+v", got)
	}
	if m := unmet(got, DocPending, DocApproved); !reflect.DeepEqual(m, []string{"DOC_ID_PROOF"}) {
		t.Errorf("unmet to submit = %v", m)
	}
	if m := unmet(got, DocApproved); !reflect.DeepEqual(m, []string{"DOC_SELFIE", "DOC_ID_PROOF"}) {
		t.Errorf("unmet to approve = %v", m)
	}
	if m := unmet(withStatus(requirements("MOTORCYCLE"), nil), DocApproved); len(m) != 3 {
		t.Errorf("nothing filed = %v", m)
	}
}
