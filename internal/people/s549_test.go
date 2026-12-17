package people

import (
	"errors"
	"strings"
	"testing"
)

// strict makes the rig's strict audit fail (or succeed) and records details.
func strict(r *rig, fail bool, details *[]string) {
	r.svc.AuditReveal = func(actor, action, outcome, detail string) error {
		*details = append(*details, action+"|"+detail)
		if fail {
			return errors.New("disk full")
		}
		return nil
	}
}

func TestResetPasswordWithholdsValueWhenRevealUnaudited(t *testing.T) {
	r := newRig(t)
	p, _ := r.add("ann")
	var d []string
	strict(r, true, &d)
	rev, err := r.svc.ResetPassword(bg, "owner", p.ID, MethodGenerated, "")
	if !errors.Is(err, ErrRevealUnaudited) || rev != nil {
		t.Fatalf("got %v %+v", err, rev)
	}
}

func TestAddKeepsPersonButWithholdsLinkWhenRevealUnaudited(t *testing.T) {
	r := newRig(t)
	var d []string
	strict(r, true, &d)
	res, err := r.svc.Add(bg, "owner", AddRequest{DisplayName: "Di", Username: "di", Method: MethodLink})
	if err != nil || res.Revealed != nil || res.Person.ID == 0 || !strings.Contains(res.Warning, "could not be audited") {
		t.Fatalf("got %v %+v", err, res)
	}
}

func TestRevealAuditSucceedsWithoutTheValue(t *testing.T) {
	r := newRig(t)
	var d []string
	strict(r, false, &d)
	res, err := r.svc.Add(bg, "owner", AddRequest{DisplayName: "Ed", Username: "ed", Method: MethodGenerated})
	if err != nil || res.Revealed == nil {
		t.Fatalf("add: %v %+v", err, res)
	}
	rev, err := r.svc.ResetPassword(bg, "owner", res.Person.ID, MethodGenerated, "")
	if err != nil || rev == nil {
		t.Fatalf("reset: %v %+v", err, rev)
	}
	if len(d) != 2 {
		t.Fatalf("strict records: %v", d)
	}
	for _, x := range d {
		if strings.Contains(x, res.Revealed.Value) || strings.Contains(x, rev.Value) {
			t.Fatalf("audit holds the value: %q", x)
		}
	}
}
