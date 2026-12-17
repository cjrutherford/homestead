package server

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"homestead/internal/appsso"
	"homestead/internal/doctor"
	"homestead/internal/people"
	"homestead/internal/store"
)

func giteaDoctorRig(t *testing.T, states map[string]string, down bool) DoctorLiveConfig {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := (appsso.Records{DB: st.DB()}).Save(appsso.Record{Package: "gitea", Adapter: "env-oidc", ClientID: "c", Issuer: "i"}); err != nil {
		t.Fatal(err)
	}
	// ada holds Gitea, bob does not, cy is disabled while holding it.
	for _, q := range []string{
		`INSERT INTO people (id, display_name, username, email, authentik_pk, state, created_by, created_at) VALUES
		 (1,'Ada','ada','',1,'active','o','x'),(2,'Bob','bob','',2,'active','o','x'),(3,'Cy','cy','',3,'disabled','o','x')`,
		`INSERT INTO people_grants (person_id, app, role) VALUES (1,'gitea','user'),(3,'gitea','user')`,
	} {
		if _, err := st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	svc := &people.Service{DB: st.DB(),
		LoginState: func(_ context.Context, _, username, _ string) (string, error) {
			if down {
				return "", errors.New("down")
			}
			if s, ok := states[username]; ok {
				return s, nil
			}
			return appsso.GiteaNoAccount, nil
		}}
	return DoctorLiveConfig{Store: st, People: func() *people.Service { return svc }}
}

func TestGiteaLoginDoctorCheck(t *testing.T) {
	ok := giteaLoginChecks(context.Background(), giteaDoctorRig(t, map[string]string{"ada": "open", "bob": "blocked", "cy": "blocked"}, false))
	if len(ok) != 1 || ok[0].Status != doctor.StatusOK {
		t.Fatalf("%+v", ok)
	}
	bad := giteaLoginChecks(context.Background(), giteaDoctorRig(t, map[string]string{"ada": "blocked", "bob": "open", "cy": "open"}, false))
	if len(bad) != 1 || bad[0].Status != doctor.StatusWarn {
		t.Fatalf("%+v", bad)
	}
	for _, want := range []string{"ada (should be allowed)", "bob (should be blocked)", "cy (should be blocked)"} {
		if !strings.Contains(bad[0].Detail, want) {
			t.Errorf("detail lacks %q: %s", want, bad[0].Detail)
		}
	}
	none := giteaLoginChecks(context.Background(), giteaDoctorRig(t, nil, false))
	if len(none) != 1 || none[0].Status != doctor.StatusOK {
		t.Fatalf("no accounts is fine: %+v", none)
	}
	unk := giteaLoginChecks(context.Background(), giteaDoctorRig(t, nil, true))
	if len(unk) != 1 || unk[0].Status != doctor.StatusUnknown {
		t.Fatalf("unreachable Gitea is unknown: %+v", unk)
	}
}
