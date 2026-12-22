package firstrun

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"homestead/internal/catalog"
)

func TestNtfyFirstRun(t *testing.T) {
	m := catalog.Manifest{Name: "ntfy", Title: "ntfy", FirstRun: &catalog.FirstRun{Routine: catalog.FirstRunNtfy, Service: "ntfy", Account: NtfyAdminAccount, Secret: "admin_password"}}
	old, tries, pause := execIn, Tries, Pause
	t.Cleanup(func() { execIn, Tries, Pause = old, tries, pause })
	Tries, Pause = 3, time.Millisecond
	for _, c := range []struct {
		name, out string
		err       error
		want      Result
		fails     bool
	}{
		{"new", "user homestead-admin added with role admin", nil, Created, false},
		{"again", "user homestead-admin already exists", errors.New("exit 1"), Ready, false},
		{"broken", "unable to open database file", errors.New("exit 1"), "", true},
	} {
		starting, secrets := true, memSecrets{}
		var typed string
		execIn = func(_ context.Context, container, stdin string, args ...string) (string, error) {
			if container != "ntfy-ntfy" {
				t.Fatalf("container %s", container)
			}
			if args[0] == "wget" {
				if starting {
					starting = false
					return "", errors.New("connection refused")
				}
				return `{"healthy":true}`, nil
			}
			typed = strings.TrimSuffix(stdin, "\n")
			if strings.Contains(strings.Join(args, " "), typed) {
				t.Error("the password is in the arguments")
			}
			return c.out, c.err
		}
		got, err := Run(context.Background(), m, secrets)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s = %q, %v", c.name, got, err)
		}
		if typed == "" || secrets["app_ntfy_admin_password"] != typed {
			t.Errorf("%s: the password was not kept", c.name)
		}
	}
}
