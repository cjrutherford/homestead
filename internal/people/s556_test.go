package people

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeGitea stands in for Gitea's own sign-in switch: accounts maps a user
// name to whether its sign-in is blocked; a name that is absent has no account.
type fakeGitea struct {
	accounts map[string]bool
	calls    []string
	down     error
}

func giteaRig(t *testing.T) (*rig, *fakeGitea) {
	r := newRig(t)
	r.f.groups["homestead-gitea-users"] = nil
	r.f.groups["homestead-gitea-admins"] = nil
	r.svc.Apps = func() ([]string, error) { return []string{"nextcloud", "immich", "gitea"}, nil }
	g := &fakeGitea{accounts: map[string]bool{}}
	r.svc.BlockAppLogin = func(_ context.Context, app, username, email string, blocked bool) error {
		if app != GiteaApp {
			t.Fatalf("app %q", app)
		}
		g.calls = append(g.calls, username)
		if g.down != nil {
			return g.down
		}
		if _, ok := g.accounts[username]; ok {
			g.accounts[username] = blocked
		}
		return nil
	}
	r.svc.LoginState = func(_ context.Context, _, username, _ string) (string, error) {
		if g.down != nil {
			return "", g.down
		}
		b, ok := g.accounts[username]
		switch {
		case !ok:
			return "none", nil
		case b:
			return "blocked", nil
		}
		return "open", nil
	}
	return r, g
}

func TestS556NoneBlocksAndGrantUnblocks(t *testing.T) {
	r, g := giteaRig(t)
	p, _ := r.add("ada", Grant{"gitea", RoleUser})
	g.accounts["ada"] = false
	if _, err := r.svc.Revoke(bg, "owner", p.ID, "gitea"); err != nil || !g.accounts["ada"] {
		t.Fatalf("access none must block: %v %v", err, g.accounts)
	}
	if _, err := r.svc.Grant(bg, "owner", p.ID, Grant{"gitea", RoleUser}); err != nil || g.accounts["ada"] {
		t.Fatalf("a grant must unblock: %v %v", err, g.accounts)
	}
	if !strings.Contains(strings.Join(r.logs, "\n"), "people.gitea-block|ok") {
		t.Fatalf("%q", r.logs)
	}
}

func TestS556OtherAppsDoNotTouchGitea(t *testing.T) {
	r, g := giteaRig(t)
	p, _ := r.add("ada", Grant{"immich", RoleUser})
	if _, err := r.svc.Revoke(bg, "owner", p.ID, "immich"); err != nil || len(g.calls) != 0 {
		t.Fatalf("%v %v", err, g.calls)
	}
}

func TestS556DisableBlocksEnableUnblocksAndRemoveBlocks(t *testing.T) {
	r, g := giteaRig(t)
	p, _ := r.add("ada", Grant{"gitea", RoleUser})
	q, _ := r.add("bob")
	g.accounts["ada"], g.accounts["bob"] = false, true
	if err := r.svc.SetActive(bg, "owner", p.ID, false); err != nil || !g.accounts["ada"] {
		t.Fatalf("disable must block: %v %v", err, g.accounts)
	}
	if err := r.svc.SetActive(bg, "owner", p.ID, true); err != nil || g.accounts["ada"] {
		t.Fatalf("enable must unblock a person who holds Gitea: %v %v", err, g.accounts)
	}
	if err := r.svc.SetActive(bg, "owner", q.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.SetActive(bg, "owner", q.ID, true); err != nil || !g.accounts["bob"] {
		t.Fatalf("enable must not unblock a person without Gitea access: %v %v", err, g.accounts)
	}
	if err := r.svc.Remove(bg, "owner", p.ID); err != nil || !g.accounts["ada"] {
		t.Fatalf("remove must block: %v %v", err, g.accounts)
	}
}

func TestS556GiteaDownWarnsAndAuditsAndPeopleChangeStands(t *testing.T) {
	r, g := giteaRig(t)
	p, _ := r.add("ada", Grant{"gitea", RoleUser})
	g.down = errors.New("container is not running")
	var w Warnings
	if _, err := r.svc.Revoke(WithWarnings(bg, &w), "owner", p.ID, "gitea"); err != nil {
		t.Fatalf("the People change must stand: %v", err)
	}
	if len(w.List()) != 1 || !strings.Contains(w.List()[0], "Gitea could not be told to block ada") || !strings.Contains(w.List()[0], "Gitea password") {
		t.Fatalf("warnings: %v", w.List())
	}
	if !strings.Contains(strings.Join(r.logs, "\n"), "people.gitea-block|error") {
		t.Fatalf("%q", r.logs)
	}
	if v, _ := r.svc.person(p.ID); len(v.Grants) != 0 {
		t.Fatalf("grants: %+v", v.Grants)
	}
}

func TestS556ReconcileRetriesAndWritesOnlyWhereGiteaDiffers(t *testing.T) {
	r, g := giteaRig(t)
	r.add("ada", Grant{"gitea", RoleUser}) // open is right
	r.add("bob")                           // must be blocked, but Gitea says open
	r.add("cy")                            // no account: no call
	g.accounts["ada"], g.accounts["bob"] = false, false
	g.calls = nil
	n, err := r.svc.ReconcileGitea(bg, "scheduler")
	if err != nil || n != 1 || !g.accounts["bob"] || g.accounts["ada"] {
		t.Fatalf("%d %v %v", n, err, g.accounts)
	}
	if len(g.calls) != 1 || g.calls[0] != "bob" {
		t.Fatalf("only the differing account is written: %v", g.calls)
	}
	g.down = errors.New("down")
	if _, err := r.svc.ReconcileGitea(bg, "scheduler"); err == nil {
		t.Fatal("an unreachable Gitea must be reported")
	}
}

func TestS556NoAccountMeansNoWrite(t *testing.T) {
	r, g := giteaRig(t)
	p, _ := r.add("ada", Grant{"gitea", RoleUser})
	g.calls = nil
	if _, err := r.svc.Revoke(bg, "owner", p.ID, "gitea"); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.accounts["ada"]; ok {
		t.Fatal("an account must not appear")
	}
	if n, err := r.svc.ReconcileGitea(bg, "scheduler"); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
}
