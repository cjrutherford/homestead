package alerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// phoneServer is a fake ntfy container and ntfy.sh.
type phoneServer struct {
	t        *testing.T
	accounts map[string]string // name to topic
	password string            // the last one set
	got      []string          // title and text of each message
	down     bool
	relay    []string
	relayOK  bool
}

func (p *phoneServer) exec(_ context.Context, stdin string, args ...string) (string, error) {
	if p.down {
		return "", errors.New("exit 1: homestead-admin at https://ntfy.home.example")
	}
	line := strings.Join(args, " ")
	switch {
	case args[0] == "sh" && args[2] == ntfyAddReader:
		p.password = strings.TrimSuffix(stdin, "\n")
		if p.password == "" || strings.Contains(line, p.password) {
			p.t.Error("the password must be on stdin only")
		}
		p.accounts[args[4]] = args[5]
	case args[0] == "sh" && args[2] == ntfyPublish:
		if strings.Contains(line, "adminpw") {
			p.t.Error("the password is in the arguments")
		}
		parts := strings.SplitN(stdin, "\n", 4)
		if parts[0] != "homestead-admin:adminpw" {
			p.t.Errorf("signed in as %q", parts[0])
		}
		topic, ok := p.accounts[args[4]]
		if !ok {
			return "no-account\n", nil
		}
		if parts[1] != "http://127.0.0.1:2586/"+topic {
			p.t.Errorf("sent to %q, want topic %q", parts[1], topic)
		}
		p.got = append(p.got, parts[2]+"|"+parts[3])
		return `{"id":"abc123","event":"message"}` + "\n", nil
	case line == "ntfy user list":
		out := "user homestead-admin (role: admin, tier: none)\n- read-write access to all topics (admin role)\n"
		for name, topic := range p.accounts {
			out += "user " + name + " (role: user, tier: none)\n- read-only access to topic " + topic + "\n"
		}
		return out + "user * (role: anonymous, tier: none)\n", nil
	case strings.HasPrefix(line, "ntfy user del "):
		delete(p.accounts, args[3])
	default:
		p.t.Errorf("unexpected command %q", line)
	}
	return "", nil
}

func (p *phoneServer) RoundTrip(r *http.Request) (*http.Response, error) {
	body := ""
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
	}
	p.relay = append(p.relay, r.Method+" "+r.URL.String()+" "+r.Header.Get("X-Poll-ID")+" "+body)
	code := http.StatusOK
	if !p.relayOK {
		code = http.StatusTooManyRequests
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
}

func ntfyFixture(t *testing.T) (*fixture, *phoneServer, *[]string) {
	f := newFixture(t)
	p := &phoneServer{t: t, accounts: map[string]string{"homestead-mine": "x"}, relayOK: true}
	f.Ntfy.Exec = p.exec
	f.Ntfy.Client = &http.Client{Transport: p}
	f.Ntfy.Address = func() (string, bool, error) { return "https://ntfy.home.example/", true, nil }
	_ = f.Mail.Secrets.SetSystem("app_ntfy_admin_password", "adminpw")
	audits := &[]string{}
	f.Audit = func(person int64, ok bool, detail string) { *audits = append(*audits, alertsAudit(person, ok, detail)) }
	f.set("app:immich", "up", "app:memos", "up")
	f.run()
	return f, p, audits
}

func (f *fixture) ntfy(person int64) NtfyLogin {
	f.t.Helper()
	login, err := f.AddNtfy(context.Background(), person)
	if err != nil {
		f.t.Fatal(err)
	}
	return login
}

func TestNtfySendsToThePersonsTopic(t *testing.T) {
	f, p, audits := ntfyFixture(t)
	f.grants[3] = map[string]bool{"memos": true}
	if err := f.Set(3, "memos", true); err != nil {
		t.Fatal(err)
	}
	owner, sam := f.ntfy(Owner), f.ntfy(3)
	if owner.Server != "https://ntfy.home.example" || owner.Username != "homestead-owner" || sam.Username != "homestead-person-3" ||
		sam.Password != p.password || owner.Topic == sam.Topic || p.accounts["homestead-person-3"] != sam.Topic {
		t.Fatalf("logins %+v %+v", owner, sam)
	}
	f.set("app:immich", "down", "app:memos", "down")
	f.run()
	f.run()
	f.deliver()
	if len(p.got) != 2 || !strings.HasPrefix(p.got[0], "Homestead: 2 changes|") || !strings.HasPrefix(p.got[1], "Title app:memos is down|Title app:memos is down (22 December") {
		t.Fatalf("got %q", p.got)
	}
	if !slices.Equal(*audits, []string{"0 ok ntfy", "3 ok ntfy"}) || len(p.relay) != 0 {
		t.Errorf("audits %q, relay %q", *audits, p.relay)
	}
	view, err := f.View(3)
	if err != nil || len(view.Devices) != 1 || view.Devices[0].Name != "ntfy app" || !view.Ntfy.Ready || !view.Ntfy.Public || view.Ntfy.IPhone {
		t.Errorf("view %+v, %v", view, err)
	}
}

func TestNtfyAgainKeepsTheTopicAndRemovalEndsTheAccount(t *testing.T) {
	f, p, _ := ntfyFixture(t)
	first, second := f.ntfy(Owner), f.ntfy(Owner)
	if first.Topic != second.Topic || first.Password == second.Password || f.count("alert_devices") != 1 {
		t.Fatalf("%+v then %+v", first, second)
	}
	f.ntfy(3)
	devices, _ := f.Devices(Owner)
	if err := f.RemoveDevice(Owner, devices[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.accounts["homestead-owner"]; ok || len(p.accounts) != 2 {
		t.Errorf("accounts after removal: %v", p.accounts)
	}
	// A removed person has no row any more; the account the owner made stays.
	if _, err := f.Store.DB().Exec(`DELETE FROM alert_devices`); err != nil {
		t.Fatal(err)
	}
	if err := f.Ntfy.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(p.accounts) != 1 || p.accounts["homestead-mine"] != "x" {
		t.Errorf("accounts after sweep: %v", p.accounts)
	}
}

func TestNtfyFailures(t *testing.T) {
	f, p, audits := ntfyFixture(t)
	f.ntfy(Owner)
	delete(p.accounts, "homestead-owner")
	result := func() string {
		t.Helper()
		got, err := f.Test(context.Background(), Owner)
		if err != nil || len(got) != 1 {
			t.Fatalf("test %v %v", got, err)
		}
		return got[0].Error
	}
	if got := result(); got != errNtfyAccount.Error() {
		t.Errorf("without the account: %q", got)
	}
	p.down = true
	if got := result(); got != ErrNtfyDown.Error() {
		t.Errorf("while down: %q", got)
	}
	if _, err := f.AddNtfy(context.Background(), 3); !errors.Is(err, ErrNtfyDown) || f.count("alert_devices") != 1 {
		t.Errorf("add while down: %v", err)
	}
	f.set("app:immich", "down", "app:memos", "up")
	f.run()
	f.run()
	f.deliver()
	f.now = f.now.Add(2 * time.Hour)
	f.deliver()
	if failing, _ := f.Failing(); !slices.Equal(failing, []int64{0}) || !slices.Equal(*audits, []string{"0 error ntfy: " + ErrNtfyDown.Error()}) {
		t.Errorf("failing %v, audits %q", failing, *audits)
	}
	p.down = false
	f.ntfy(Owner)
	if got := result(); got != "" || !strings.Contains(p.got[0], "alerts through ntfy.") {
		t.Errorf("after setting up again: %q %q", got, p.got)
	}
	f.Ntfy.Address = func() (string, bool, error) { return "", false, nil }
	if _, err := f.AddNtfy(context.Background(), Owner); !errors.Is(err, ErrNoNtfy) {
		t.Errorf("not installed: %v", err)
	}
	if got := result(); got != ErrNoNtfy.Error() {
		t.Errorf("test when not installed: %q", got)
	}
}

func TestNtfySignalForIPhones(t *testing.T) {
	f, p, audits := ntfyFixture(t)
	topic := f.ntfy(Owner).Topic
	if err := f.Ntfy.SetIPhone(true); err != nil {
		t.Fatal(err)
	}
	p.relayOK = false
	f.set("app:immich", "down", "app:memos", "up")
	f.run()
	f.run()
	f.deliver()
	sum := sha256.Sum256([]byte("https://ntfy.home.example/" + topic))
	if want := "POST https://ntfy.sh/" + hex.EncodeToString(sum[:]) + " abc123 "; !slices.Equal(p.relay, []string{want}) {
		t.Fatalf("relay %q, want %q", p.relay, want)
	}
	// The message is in ntfy, so it must not be sent twice.
	f.now = f.now.Add(10 * time.Minute)
	f.deliver()
	if len(p.got) != 1 || f.count("alert_outbox") != 0 || !slices.Equal(*audits, []string{"0 error ntfy: " + errNtfySignal.Error()}) {
		t.Errorf("sent %q, audits %q", p.got, *audits)
	}
}

func TestNtfyTitleStaysOneLine(t *testing.T) {
	f, p, _ := ntfyFixture(t)
	topic := f.ntfy(Owner).Topic
	msg := message{Alerts: []Event{{Title: "Bad\nhttp://evil.example/\r\nname", State: Down, At: f.now}}}
	if err := f.Ntfy.Send(context.Background(), Owner, topic, msg, f.now); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.got[0], "Bad http://evil.example/  name is down|") {
		t.Errorf("got %q", p.got[0])
	}
}
