package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// ownerScript acts as the owner in Kuma's own interface: make the account and
// turn the login off (setup), or run the socket calls given on stdin.
const ownerScript = `
const {io}=require('/app/node_modules/socket.io-client');
const steps=JSON.parse(require('fs').readFileSync(0,'utf8'));
const s=io('http://127.0.0.1:3001',{transports:['websocket'],reconnection:false});
setTimeout(()=>{console.error('timeout');process.exit(2)},30000);
let list={};s.on('monitorList',m=>{list=m});
s.on('connect_error',e=>{console.error(e.message);process.exit(1)});
const call=(e,...a)=>new Promise((r,j)=>s.timeout(15000).emit(e,...a,(x,v)=>x?j(x):(v&&v.ok===false?j(new Error(e+': '+v.msg)):r(v))));
const go=async()=>{try{const out=[];for(const [e,...a] of steps)out.push(await call(e,...a));
 await call('getMonitorList').catch(()=>{});process.stdout.write(JSON.stringify({out,list:Object.values(list)}),()=>process.exit(0))}catch(e){console.error(String(e));process.exit(1)}};
s.on('loginRequired',go);s.on('autoLogin',go);`

type ownerView struct {
	Out  []json.RawMessage `json:"out"`
	List []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		URL      string `json:"url"`
		Headers  string `json:"headers"`
		Interval int    `json:"interval"`
		Active   bool   `json:"active"`
		Parent   *int64 `json:"parent"`
	} `json:"list"`
}

func owner(t *testing.T, container string, steps ...[]any) ownerView {
	t.Helper()
	body, _ := json.Marshal(steps)
	if steps == nil {
		body = []byte("[]")
	}
	cmd := exec.CommandContext(t.Context(), "docker", "exec", "-i", container, "node", "-e", ownerScript)
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("owner step: %v %s", err, stderr.String())
	}
	var v ownerView
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("owner answer: %v", err)
	}
	return v
}

// TestKumaScriptAgainstARealKuma runs the embedded script against a throwaway
// container. Run it before adding a version to the script's VERIFIED list:
//
//	HOMESTEAD_KUMA_TEST_IMAGE=docker.io/louislam/uptime-kuma:2.5.13 go test ./internal/monitor
func TestKumaScriptAgainstARealKuma(t *testing.T) {
	image := os.Getenv("HOMESTEAD_KUMA_TEST_IMAGE")
	if image == "" {
		t.Skip("HOMESTEAD_KUMA_TEST_IMAGE is not set")
	}
	name := fmt.Sprintf("homestead-kuma-test-%d", os.Getpid())
	if out, err := exec.CommandContext(t.Context(), "docker", "run", "-d", "--rm", "--name", name, "-e", "UPTIME_KUMA_DB_TYPE=sqlite", image).CombinedOutput(); err != nil {
		t.Fatalf("docker run: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", "-v", name).Run() })
	deadline := time.Now().Add(90 * time.Second)
	for exec.CommandContext(t.Context(), "docker", "exec", name, "node", "-e",
		"fetch('http://127.0.0.1:3001/').then(()=>process.exit(0),()=>process.exit(1))").Run() != nil {
		if time.Now().After(deadline) {
			t.Fatal("Kuma did not start")
		}
		time.Sleep(time.Second)
	}
	run := Runner(func(ctx context.Context, in string) (string, error) { return execIn(ctx, name, in) })
	var reports map[string]Report
	ask := func(mode string, targets ...Target) answer {
		t.Helper()
		if targets == nil {
			targets = []Target{}
		}
		a, err := run.ask(t.Context(), mode, targets, reports)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Errors) > 0 {
			t.Fatalf("errors: %v", a.Errors)
		}
		return a
	}
	password := "Throwaway-1-password"
	owner(t, name, []any{"setup", "owner", password})
	if _, err := run.ask(t.Context(), modePlan, nil, nil); err == nil || !strings.Contains(err.Error(), "its own login") {
		t.Fatalf("with the login on = %v", err)
	}
	owner(t, name, []any{"login", map[string]any{"username": "owner", "password": password, "token": ""}},
		[]any{"setSettings", map[string]any{"disableAuth": true}, password})
	mine := map[string]any{"type": "http", "name": "Mine", "url": "http://127.0.0.1:3001/icon.svg", "interval": 60, "retryInterval": 60,
		"resendInterval": 0, "maxretries": 0, "timeout": 20, "maxredirects": 0, "accepted_statuscodes": []string{"200-299"},
		"notificationIDList": map[string]any{}, "method": "GET", "conditions": []any{}, "kafkaProducerBrokers": []any{},
		"kafkaProducerSaslOptions": map[string]any{"mechanism": "None"}, "rabbitmqNodes": []any{}, "active": true}
	owner(t, name, []any{"add", mine})

	app := Target{Key: "app:one", Name: "One", Type: "http", URL: "http://127.0.0.1:3001/icon.svg", Host: "one.local", Accept: []string{"200-499"}}
	dead := Target{Key: "app:two", Name: "Two", Type: "http", URL: "http://127.0.0.1:9/", Accept: []string{"200-499"}}
	if a := ask(modePlan, Group(), app, dead); len(a.Actions) != 3 || len(a.Monitors) != 1 {
		t.Fatalf("plan = %+v", a)
	}
	if n := len(owner(t, name).List); n != 1 {
		t.Fatalf("a plan changed Kuma: %d monitors", n)
	}
	a := ask(modeSync, Group(), app, dead)
	if !a.Verified {
		t.Fatalf("Kuma %s is not in VERIFIED", a.Version)
	}
	if len(a.Actions) != 3 || !a.Actions[0].Done || !a.Actions[1].Done || !a.Actions[2].Done || len(a.Monitors) != 4 {
		t.Fatalf("sync = %+v", a)
	}
	if a = ask(modeSync, Group(), app, dead); len(a.Actions) != 0 {
		t.Fatalf("a second run changed %+v", a.Actions)
	}
	id := func(key string) int64 {
		t.Helper()
		for _, m := range a.Monitors {
			if m.Key == key {
				return m.ID
			}
		}
		t.Fatalf("no monitor %s", key)
		return 0
	}
	one := id("app:one")

	// The owner's own settings stay, also through a rename and a move.
	full := owner(t, name, []any{"getMonitor", one}).Out[0]
	var got struct {
		Monitor map[string]any `json:"monitor"`
	}
	if err := json.Unmarshal(full, &got); err != nil {
		t.Fatal(err)
	}
	got.Monitor["interval"] = 300
	owner(t, name, []any{"editMonitor", got.Monitor}, []any{"pauseMonitor", one})
	// A clone carries our tag and stays the owner's.
	clone := map[string]any{}
	for k, v := range mine {
		clone[k] = v
	}
	clone["name"] = "Clone"
	cloned := owner(t, name, []any{"add", clone}, []any{"getTags"})
	var made struct {
		ID int64 `json:"monitorID"`
	}
	var tags struct {
		Tags []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"tags"`
	}
	_ = json.Unmarshal(cloned.Out[0], &made)
	_ = json.Unmarshal(cloned.Out[1], &tags)
	if made.ID == 0 || len(tags.Tags) != 1 {
		t.Fatalf("clone %+v tags %+v", made, tags)
	}
	owner(t, name, []any{"addMonitorTag", tags.Tags[0].ID, made.ID, fmt.Sprintf("app:one@%d", one)})

	app.Name, app.URL = "One renamed", "http://127.0.0.1:3001/?moved"
	if a = ask(modeSync, Group(), app, dead); len(a.Actions) != 1 || a.Actions[0].Op != "update" || !a.Actions[0].Done {
		t.Fatalf("update = %+v", a.Actions)
	}
	for _, m := range owner(t, name).List {
		switch m.ID {
		case one:
			if m.Name != app.Name || m.URL != app.URL || !strings.Contains(m.Headers, "one.local") || m.Interval != 300 || m.Active || m.Parent == nil || *m.Parent != id("group") {
				t.Fatalf("after update: %+v", m)
			}
		case made.ID:
			if m.Name != "Clone" {
				t.Fatalf("the owner's clone changed: %+v", m)
			}
		}
	}
	for _, m := range a.Monitors {
		if m.ID == one && m.status() != StatusPaused || m.Name == "Mine" && m.status() != StatusUp || m.ID == made.ID && m.Key != "" {
			t.Fatalf("state: %+v", m)
		}
	}
	// Three failed checks a minute apart come first, so it is not down yet.
	for _, m := range a.Monitors {
		if m.Key == "app:two" && m.status() == StatusDown {
			t.Fatalf("app:two = %+v", m)
		}
	}

	// A push monitor shows what Homestead reported in the same run (S570).
	disk := Target{Key: "health:disk", Name: "Disk space", Type: "push"}
	reports = map[string]Report{"health:disk": {Up: true}, "app:one": {}, "health:gone": {}}
	pushed := func(want string) {
		t.Helper()
		for _, m := range a.Monitors {
			if m.Key == "health:disk" && m.status()+" "+m.Message == want {
				return
			}
		}
		t.Fatalf("want %q in %+v", want, a.Monitors)
	}
	if a = ask(modePlan, Group(), app, dead, disk); len(a.Actions) != 1 || len(a.Monitors) != 5 {
		t.Fatalf("push plan = %+v", a)
	}
	if a = ask(modeSync, Group(), app, dead, disk); len(a.Actions) != 1 || !a.Actions[0].Done {
		t.Fatalf("push add = %+v", a)
	}
	pushed("up OK")
	reports["health:disk"] = Report{Text: "2 GiB left & falling"}
	if a = ask(modeSync, Group(), app, dead, disk); len(a.Actions) != 0 {
		t.Fatalf("a report changed %+v", a.Actions)
	}
	pushed("down 2 GiB left & falling")
	reports["health:disk"] = Report{Up: true}
	a = ask(modeSync, Group(), app, dead, disk)
	pushed("up OK")
	owner(t, name, []any{"pauseMonitor", id("health:disk")})
	if a = ask(modeSync, Group(), app, dead, disk); len(a.Actions) != 0 {
		t.Fatalf("a pause was undone: %+v", a.Actions)
	}
	reports = nil

	if a = ask(modeSync); len(a.Actions) != 4 {
		t.Fatalf("off = %+v", a.Actions)
	}
	// Our monitors are gone now, so the clone's tag is the only one left. It
	// must not pass for ours on the next run.
	if a = ask(modeSync); len(a.Actions) != 0 {
		t.Fatalf("second off = %+v", a.Actions)
	}
	left := []string{}
	for _, m := range owner(t, name).List {
		left = append(left, m.Name)
	}
	if len(left) != 2 {
		t.Fatalf("left after off: %v", left)
	}
}
