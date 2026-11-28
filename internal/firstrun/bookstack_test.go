package firstrun

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"homestead/internal/catalog"
)

func bookstackManifest() catalog.Manifest {
	return catalog.Manifest{Name: "bookstack", Title: "BookStack", FirstRun: &catalog.FirstRun{Routine: catalog.FirstRunBookStack, Service: "bookstack", Account: BookStackSeededAccount, Secret: "admin_password"}}
}

// withServing makes the HTTP probe succeed and passes other calls on.
func withServing(next func(context.Context, string, string, ...string) (string, error)) func(context.Context, string, string, ...string) (string, error) {
	return func(ctx context.Context, c, in string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "curl" {
			return "", nil
		}
		return next(ctx, c, in, args...)
	}
}

func TestBookStackFirstRunWaitsThenReplacesSeededPassword(t *testing.T) {
	old, tries, pause := execIn, Tries, Pause
	defer func() { execIn, Tries, Pause = old, tries, pause }()
	Tries, Pause = 4, time.Millisecond
	calls := 0
	execIn = withServing(func(_ context.Context, container, input string, args ...string) (string, error) {
		calls++
		if container != "bookstack-bookstack" || len(args) != 3 || args[0] != "php" || args[1] != "-r" {
			t.Fatalf("command %s %v", container, args)
		}
		var v struct{ Account, Password string }
		if err := json.Unmarshal([]byte(input), &v); err != nil || v.Account != BookStackSeededAccount || len(v.Password) < 30 {
			t.Fatalf("bad stdin: %v", err)
		}
		if strings.Contains(args[2], v.Password) || strings.Contains(args[2], "admin@") {
			t.Fatal("password or account in argv")
		}
		switch calls {
		case 1:
			return "", errors.New("not running")
		case 2:
			return `{"state":"waiting","detail":"BookStack is still migrating its database"}`, nil
		}
		return `{"state":"created"}`, nil
	})
	secrets := memSecrets{}
	res, err := Run(context.Background(), bookstackManifest(), secrets)
	if err != nil || res != Created || calls != 3 || len(secrets["app_bookstack_admin_password"]) < 30 {
		t.Fatalf("res %q calls %d err %v", res, calls, err)
	}
}

func TestBookStackFirstRunLeavesChangedAccountAndRedactsErrors(t *testing.T) {
	old, tries, pause := execIn, Tries, Pause
	defer func() { execIn, Tries, Pause = old, tries, pause }()
	Tries, Pause = 2, time.Millisecond
	execIn = withServing(func(context.Context, string, string, ...string) (string, error) {
		return `{"state":"ready","detail":"the account already has its own password"}`, nil
	})
	if res, err := Run(context.Background(), bookstackManifest(), memSecrets{}); err != nil || res != Ready {
		t.Fatalf("res %q err %v", res, err)
	}
	var stdin string
	execIn = withServing(func(_ context.Context, _, input string, _ ...string) (string, error) {
		stdin = input
		var v struct{ Password string }
		_ = json.Unmarshal([]byte(input), &v)
		return "", errors.New("exec failed with " + v.Password)
	})
	_, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	var v struct{ Password string }
	_ = json.Unmarshal([]byte(stdin), &v)
	if err == nil || strings.Contains(err.Error(), v.Password) || !strings.Contains(err.Error(), `"password"`) {
		t.Fatalf("err = %v", err)
	}
	execIn = withServing(func(context.Context, string, string, ...string) (string, error) {
		return `{"state":"failed","detail":"table users lacks column email"}`, nil
	})
	if _, err := Run(context.Background(), bookstackManifest(), memSecrets{}); err == nil || !strings.Contains(err.Error(), "lacks column") {
		t.Fatalf("err = %v", err)
	}
}

func TestBookStackFirstRunRefusesOtherAccounts(t *testing.T) {
	m := bookstackManifest()
	m.FirstRun.Account = "someone@example.com"
	if _, err := Run(context.Background(), m, memSecrets{}); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("err = %v", err)
	}
}

// TestBookStackScriptGuards: the script compare-and-sets only the seeded
// password, waits for migrations, checks columns, and keeps secrets and
// raw exceptions out of its output.
func TestBookStackScriptGuards(t *testing.T) {
	for _, want := range []string{"password_verify('password'", "AND password = ?", "migrations", "information_schema.COLUMNS", "FILE__DB_PASSWORD", "getenv('DB_HOST')"} {
		if !strings.Contains(bookstackScript, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	for _, bad := range []string{"getMessage", "print_r", "var_dump", "DELETE", "INSERT", "DROP "} {
		if strings.Contains(bookstackScript, bad) {
			t.Errorf("script contains %q", bad)
		}
	}
}

func TestBookStackFirstRunMigratesWhenSchemaIsMissing(t *testing.T) {
	old, tries, pause := execIn, Tries, Pause
	defer func() { execIn, Tries, Pause = old, tries, pause }()
	Tries, Pause = 5, time.Millisecond
	var migrations int
	steps := 0
	execIn = withServing(func(_ context.Context, container, _ string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "s6-setuidgid" {
			migrations++
			want := []string{"s6-setuidgid", "abc", "php", "/app/www/artisan", "migrate", "--force"}
			if strings.Join(args, " ") != strings.Join(want, " ") || container != "bookstack-bookstack" {
				t.Fatalf("migrate command %s %v", container, args)
			}
			return "", nil
		}
		steps++
		if steps <= 2 && migrations == 0 {
			return `{"state":"unmigrated","detail":"the database has no BookStack tables"}`, nil
		}
		return `{"state":"created"}`, nil
	})
	res, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	if err != nil || res != Created || migrations != 1 {
		t.Fatalf("res %q migrations %d err %v", res, migrations, err)
	}
}

func TestBookStackFirstRunReportsFailedMigration(t *testing.T) {
	old, tries, pause := execIn, Tries, Pause
	defer func() { execIn, Tries, Pause = old, tries, pause }()
	Tries, Pause = 3, time.Millisecond
	execIn = withServing(func(_ context.Context, _, _ string, args ...string) (string, error) {
		if args[0] == "s6-setuidgid" {
			return "boom", errors.New("exit 1")
		}
		return `{"state":"unmigrated"}`, nil
	})
	_, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	if err == nil || !strings.Contains(err.Error(), "running its migrations failed") || !strings.Contains(err.Error(), `"password"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestFirstRunWaitIsGenerous(t *testing.T) {
	if Tries*int(Pause/time.Second) < 480 {
		t.Fatalf("wait %d x %v is shorter than 8 minutes", Tries, Pause)
	}
}

func TestBookStackTablesAppearWhileWaitingForHTTPNoMigrate(t *testing.T) {
	old, tries, pause, bt, bp := execIn, Tries, Pause, BookStackTries, BookStackPause
	defer func() { execIn, Tries, Pause, BookStackTries, BookStackPause = old, tries, pause, bt, bp }()
	Tries, Pause, BookStackTries, BookStackPause = 3, time.Millisecond, 5, time.Millisecond
	probes, migrations := 0, 0
	execIn = func(_ context.Context, _, _ string, args ...string) (string, error) {
		switch args[0] {
		case "curl":
			probes++
			if probes < 3 {
				return "", errors.New("refused")
			}
			return "", nil
		case "s6-setuidgid":
			migrations++
			return "", nil
		}
		if probes < 3 {
			t.Fatal("state checked before HTTP was ready")
		}
		return `{"state":"created"}`, nil // tables exist once the image finished
	}
	res, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	if err != nil || res != Created || migrations != 0 || probes != 3 {
		t.Fatalf("res %q probes %d migrations %d err %v", res, probes, migrations, err)
	}
}

func TestBookStackHTTPUpWithoutTablesMigratesOnceAfterReadiness(t *testing.T) {
	old, tries, pause, bt, bp := execIn, Tries, Pause, BookStackTries, BookStackPause
	defer func() { execIn, Tries, Pause, BookStackTries, BookStackPause = old, tries, pause, bt, bp }()
	Tries, Pause, BookStackTries, BookStackPause = 5, time.Millisecond, 5, time.Millisecond
	probes, migrations, states := 0, 0, 0
	execIn = func(_ context.Context, _, _ string, args ...string) (string, error) {
		switch args[0] {
		case "curl":
			probes++
			if probes < 2 {
				return "", errors.New("refused")
			}
			return "", nil
		case "s6-setuidgid":
			if probes < 2 {
				t.Fatal("migrate ran before HTTP was ready")
			}
			migrations++
			return "", nil
		}
		states++
		if migrations == 0 {
			return `{"state":"unmigrated"}`, nil
		}
		return `{"state":"created"}`, nil
	}
	res, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	if err != nil || res != Created || migrations != 1 || states < 2 {
		t.Fatalf("res %q migrations %d states %d err %v", res, migrations, states, err)
	}
}

func TestBookStackHTTPTimeoutIsClear(t *testing.T) {
	old, tries, pause, bt, bp := execIn, Tries, Pause, BookStackTries, BookStackPause
	defer func() { execIn, Tries, Pause, BookStackTries, BookStackPause = old, tries, pause, bt, bp }()
	Tries, Pause, BookStackTries, BookStackPause = 3, time.Millisecond, 3, time.Millisecond
	probes := 0
	execIn = func(_ context.Context, _, _ string, args ...string) (string, error) {
		if args[0] != "curl" {
			t.Fatalf("ran %v before HTTP was ready", args)
		}
		probes++
		return "", errors.New("refused")
	}
	_, err := Run(context.Background(), bookstackManifest(), memSecrets{})
	if err == nil || probes != 3 || !strings.Contains(err.Error(), "waiting for BookStack's first start to finish setting up its database") || !strings.Contains(err.Error(), `"password"`) {
		t.Fatalf("probes %d err = %v", probes, err)
	}
}

func TestBookStackWaitCoversSlowImageInit(t *testing.T) {
	if BookStackTries*int(BookStackPause/time.Second) < 600 {
		t.Fatalf("wait %d x %v is shorter than 10 minutes", BookStackTries, BookStackPause)
	}
}
