package people

import (
	"strings"
	"testing"
)

func seedHeld(f *fakeAuthentik, pk, other int) {
	for _, id := range []string{"s1", "s2", "s3"} {
		f.hold("authenticated_sessions", id+"-"+strings.Repeat("a", pk), pk)
	}
	f.hold("authenticated_sessions", "other-session", other)
	for _, id := range []string{"11", "12", "13"} {
		f.hold("access_tokens", id, pk)
	}
	f.hold("access_tokens", "99", other)
	for _, id := range []string{"21", "22", "23"} {
		f.hold("refresh_tokens", id, pk)
	}
	f.hold("refresh_tokens", "98", other)
}

func TestS544DisableEndsAuthentikSessionsAndTokens(t *testing.T) {
	r := newRig(t)
	p, _ := r.add("ada")
	seedHeld(r.f, p.pk, 11)
	var warn Warnings
	if err := r.svc.SetActive(WithWarnings(bg, &warn), "owner", p.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"authenticated_sessions", "access_tokens", "refresh_tokens"} {
		if got := r.f.heldBy(kind, p.pk); len(got) != 0 {
			t.Fatalf("%s left for the disabled person: %v", kind, got)
		}
		if got := r.f.heldBy(kind, 11); len(got) != 1 {
			t.Fatalf("%s of another user touched: %v", kind, got)
		}
	}
	if len(warn.List()) != 0 {
		t.Fatalf("warnings: %v", warn.List())
	}
	if !strings.Contains(strings.Join(r.logs, "\n"), "owner|people.disable|ok|ada (person") || !strings.Contains(strings.Join(r.logs, "\n"), "ended 3 Authentik sessions, 3 access tokens and 3 refresh tokens") {
		t.Fatalf("audit: %v", r.logs)
	}
}

func TestS544RevokeFailureIsReportedAndDisableStands(t *testing.T) {
	r := newRig(t)
	p, _ := r.add("ada")
	seedHeld(r.f, p.pk, 11)
	r.f.failDelete = "refresh_tokens"
	var warn Warnings
	if err := r.svc.SetActive(WithWarnings(bg, &warn), "owner", p.ID, false); err != nil {
		t.Fatalf("a revoke failure must not fail the disable: %v", err)
	}
	if r.f.users[p.pk].Active {
		t.Fatal("the person is not disabled")
	}
	if got := r.f.heldBy("authenticated_sessions", p.pk); len(got) != 0 {
		t.Fatalf("sessions should still be ended: %v", got)
	}
	if len(r.f.heldBy("refresh_tokens", p.pk)) != 3 {
		t.Fatal("refresh tokens should remain after the failure")
	}
	if len(warn.List()) != 1 || !strings.Contains(warn.List()[0], "could not be ended") {
		t.Fatalf("warnings: %v", warn.List())
	}
	joined := strings.Join(r.logs, "\n")
	if !strings.Contains(joined, "people.authentik-revoke|error|") || !strings.Contains(joined, "people.disable|ok|") || !strings.Contains(joined, "then failed") {
		t.Fatalf("audit: %v", r.logs)
	}
}

func TestS544EnableAndDeleteDoNotRevoke(t *testing.T) {
	r := newRig(t)
	p, _ := r.add("ada")
	seedHeld(r.f, p.pk, 11)
	if err := r.svc.SetActive(bg, "owner", p.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(r.f.heldBy("access_tokens", p.pk)) != 3 {
		t.Fatal("enabling must not end tokens")
	}
}

func TestS544ReleasedPersonLosesAuthentikAccess(t *testing.T) {
	r := newRig(t)
	r.f.users[11].Attrs = map[string]any{"homestead.managed": true}
	p, err := r.svc.Adopt(bg, "owner", "cousin")
	if err != nil {
		t.Fatal(err)
	}
	seedHeld(r.f, p.pk, 7)
	if err := r.svc.Remove(bg, "owner", p.ID); err != nil {
		t.Fatal(err)
	}
	if r.f.users[11] == nil {
		t.Fatal("an adopted user must stay in Authentik")
	}
	if len(r.f.heldBy("access_tokens", p.pk)) != 0 || len(r.f.heldBy("access_tokens", 7)) != 1 {
		t.Fatal("released person's tokens not ended, or another user's touched")
	}
}
