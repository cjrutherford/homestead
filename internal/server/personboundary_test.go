package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"homestead/internal/alerts"
	"homestead/internal/auth"
)

// S338 (ADR-050 §2): a person session is deny-by-default.

func (a *enforcedApp) addPerson(t *testing.T, id int64, state string) {
	t.Helper()
	if _, err := a.st.DB().Exec(`INSERT INTO people (id, display_name, username, email, authentik_pk, authentik_uid, state, origin, created_by, created_at)
		VALUES (?, 'Sam Person', 'sam', '', 9, 'uid-9', ?, 'created', 'o', '2026-01-01T00:00:00Z')`, id, state); err != nil {
		t.Fatal(err)
	}
}

func TestPersonSessionReachesOnlyItsAllowlist(t *testing.T) {
	a := newEnforcedApp(t)
	a.setup(t)
	a.addPerson(t, 7, "active")
	sess, err := a.app.Auth.MintPersonSession(7)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"GET /api/v1/me": true, "GET /api/v1/me/apps": true, "GET /api/v1/me/alerts": true, "PUT /api/v1/me/alerts": true,
		"POST /api/v1/me/alerts/devices": true, "DELETE /api/v1/me/alerts/devices/{id}": true, "POST /api/v1/me/alerts/test": true, "POST /api/v1/me/alerts/email": true, "POST /api/v1/me/alerts/ntfy": true,
		"GET /guide/": true, "DELETE /api/v1/sessions": true}
	hdr := func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+sess.Token)
	}
	for _, pattern := range a.srv.Routes() {
		if c, _ := Classify(pattern); c != ClassSession || allowed[pattern] {
			continue
		}
		method, path := routeRequest(pattern)
		rec := a.do(method, path, "{}", hdr)
		if rec.Code != http.StatusForbidden || rec.Header().Get("X-Homestead-Error") != ErrorCodeOwnerOnly {
			t.Errorf("%s: person got %d (%s), want 403 owner-only", pattern, rec.Code, rec.Header().Get("X-Homestead-Error"))
		}
	}
	// The allowlist answers, as the person.
	rec := a.do("GET", "/api/v1/me", "", hdr)
	var me map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	if rec.Code != 200 || me["role"] != "person" || me["display_name"] != "Sam Person" {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("GET", "/api/v1/me/apps", "", hdr); rec.Code == 401 || rec.Code == 403 {
		t.Fatalf("me/apps = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("DELETE", "/api/v1/sessions", "", hdr); rec.Code >= 300 {
		t.Fatalf("sign-out = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("GET", "/api/v1/me", "", hdr); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session survived sign-out: %d", rec.Code)
	}
}

func TestPersonSessionEndsWhenDisabledOrRemoved(t *testing.T) {
	a := newEnforcedApp(t)
	a.setup(t)
	a.addPerson(t, 7, "active")
	sess, _ := a.app.Auth.MintPersonSession(7)
	hdr := bearer(sess.Token)
	if rec := a.do("GET", "/api/v1/me", "", hdr); rec.Code != 200 {
		t.Fatalf("me = %d", rec.Code)
	}
	if _, err := a.st.DB().Exec(`UPDATE people SET state = 'disabled' WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if rec := a.do("GET", "/api/v1/me", "", hdr); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a disabled person kept a session: %d", rec.Code)
	}
	if _, err := a.app.Auth.MintPersonSession(7); err == nil {
		t.Fatal("minted a session for a disabled person")
	}
}

func TestPersonSessionIsNeverTheOwner(t *testing.T) {
	a := newEnforcedApp(t)
	a.setup(t)
	a.addPerson(t, 7, "active")
	sess, _ := a.app.Auth.MintPersonSession(7)
	v, err := a.app.Auth.Verify(sess.Token)
	if err != nil || v.Role != auth.RolePerson || v.PersonID != 7 || v.Username == "owner" {
		t.Fatalf("verified = %+v, %v", v, err)
	}
	// Even a matching username would not make it the owner: the sessions
	// table carries no identity for it.
	var identity *int64
	_ = a.st.DB().QueryRow(`SELECT identity_id FROM sessions WHERE person_id = 7`).Scan(&identity)
	if identity != nil {
		t.Fatalf("person session has identity %d", *identity)
	}
}

// S568: a person sees and changes only their own alerts, and only for apps
// they can open. The owner works within the same limit.
func TestAlertChoicesPerPerson(t *testing.T) {
	a := newEnforcedApp(t)
	owner := bearer(a.setupToken(t))
	a.addPerson(t, 7, "active")
	for _, q := range []string{
		`INSERT INTO people_grants (person_id, app, role) VALUES (7, 'immich', 'user')`,
		`INSERT INTO monitoring (id, enabled) VALUES (1, 1)`,
		`INSERT INTO alert_states (subject, title, told) VALUES ('immich', 'Immich', 'up'), ('memos', 'Memos', 'up')`,
		`INSERT INTO alert_events (subject, title, state, at) VALUES ('immich', 'Immich', 'down', '2999-01-01T00:00:00Z'), ('memos', 'Memos', 'down', '2999-01-01T00:00:00Z')`,
	} {
		if _, err := a.st.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := a.app.Auth.MintPersonSession(7)
	if err != nil {
		t.Fatal(err)
	}
	asPerson := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+sess.Token) }
	view := func(rec *httptest.ResponseRecorder) alerts.View {
		t.Helper()
		var v alerts.View
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return v
	}
	v := view(a.do("GET", "/api/v1/me/alerts", "", asPerson))
	if !v.Monitoring || len(v.Choices) != 1 || v.Choices[0].Subject != "immich" || v.Choices[0].On || len(v.Recent) != 0 {
		t.Fatalf("person's first view: %+v", v)
	}
	v = view(a.do("PUT", "/api/v1/me/alerts", `{"subject":"immich","on":true}`, asPerson))
	if !v.Choices[0].On || len(v.Recent) != 1 || v.Recent[0].Subject != "immich" {
		t.Fatalf("after turning on: %+v", v)
	}
	for body, want := range map[string]int{
		`{"subject":"memos","on":true}`: 422, `{"subject":"nothing","on":true}`: 404, `{"subject":"immich"}`: 400,
	} {
		if rec := a.do("PUT", "/api/v1/me/alerts", body, asPerson); rec.Code != want {
			t.Errorf("%s = %d, want %d", body, rec.Code, want)
		}
	}
	// The owner turns it off for them; the person's view follows.
	if v = view(a.do("PUT", "/api/v1/people/7/alerts", `{"subject":"immich","on":false}`, owner)); v.Choices[0].On {
		t.Fatalf("owner's change: %+v", v)
	}
	if v = view(a.do("GET", "/api/v1/me/alerts", "", asPerson)); v.Choices[0].On {
		t.Fatalf("person after the owner's change: %+v", v)
	}
	if v = view(a.do("GET", "/api/v1/me/alerts", "", owner)); len(v.Choices) != 2 || !v.Choices[0].On || len(v.Recent) != 2 {
		t.Fatalf("the owner starts with everything on: %+v", v)
	}
	for _, id := range []string{"0", "99", "x"} {
		if rec := a.do("GET", "/api/v1/people/"+id+"/alerts", "", owner); rec.Code != 404 {
			t.Errorf("person %s = %d, want 404", id, rec.Code)
		}
	}
}

// S569: a person turns alerts on in their own browser, and only the known
// push services are accepted.
func TestAlertDevicesPerPerson(t *testing.T) {
	a := newEnforcedApp(t)
	owner := bearer(a.setupToken(t))
	a.addPerson(t, 7, "active")
	sess, err := a.app.Auth.MintPersonSession(7)
	if err != nil {
		t.Fatal(err)
	}
	asPerson := bearer(sess.Token)
	body := func(host string) string {
		return `{"name":"Phone","endpoint":"https://` + host + `/x","p256dh":"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4","auth":"BTBZMqHH6r4Tts7J_aSIgg"}`
	}
	if rec := a.do("POST", "/api/v1/me/alerts/test", "", asPerson); rec.Code != 422 {
		t.Errorf("test with no browser = %d", rec.Code)
	}
	if rec := a.do("POST", "/api/v1/me/alerts/devices", body("192.168.1.1"), asPerson); rec.Code != 422 {
		t.Errorf("an address in the home = %d", rec.Code)
	}
	rec := a.do("POST", "/api/v1/me/alerts/devices", body("fcm.googleapis.com"), asPerson)
	var v alerts.View
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != 200 || len(v.Devices) != 1 || v.PushKey == "" {
		t.Fatalf("add = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "googleapis") {
		t.Error("the push address left the server")
	}
	path := fmt.Sprintf("/api/v1/me/alerts/devices/%d", v.Devices[0].ID)
	if rec := a.do("DELETE", path, "", owner); rec.Code != 404 {
		t.Errorf("the owner's own list has no such browser: %d", rec.Code)
	}
	if rec := a.do("DELETE", path, "", asPerson); rec.Code != 200 {
		t.Errorf("remove = %d %s", rec.Code, rec.Body)
	}
}

// S571: only the owner sees or changes the mail server, and a person cannot
// turn email on before there is one.
func TestMailServerIsTheOwners(t *testing.T) {
	a := newEnforcedApp(t)
	owner := bearer(a.setupToken(t))
	a.addPerson(t, 7, "active")
	sess, err := a.app.Auth.MintPersonSession(7)
	if err != nil {
		t.Fatal(err)
	}
	asPerson := bearer(sess.Token)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		if rec := a.do(method, "/api/v1/mail", "{}", asPerson); rec.Code != 403 {
			t.Errorf("%s by a person = %d", method, rec.Code)
		}
	}
	if rec := a.do("GET", "/api/v1/mail", "", owner); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Errorf("get = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("POST", "/api/v1/me/alerts/email", `{}`, asPerson); rec.Code != 422 || !strings.Contains(rec.Body.String(), "not set up") {
		t.Errorf("email without a server = %d %s", rec.Code, rec.Body)
	}
	// Nothing listens there, so nothing is saved, and the password is not repeated.
	body := `{"host":"127.0.0.1","port":1,"security":"tls","username":"u","from":"a@home.example","password":"hunter2hunter2"}`
	if rec := a.do("PUT", "/api/v1/mail", body, owner); rec.Code != 422 || strings.Contains(rec.Body.String(), "hunter2") {
		t.Errorf("put = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("PUT", "/api/v1/mail", strings.Replace(body, `"tls"`, `"none"`, 1), owner); rec.Code != 422 {
		t.Errorf("without encryption = %d", rec.Code)
	}
	if rec := a.do("DELETE", "/api/v1/mail", "", owner); rec.Code != 200 {
		t.Errorf("delete = %d %s", rec.Code, rec.Body)
	}
}

// S572: ntfy's settings are the owner's; a person can only turn it on for
// themselves, and not before it is installed.
func TestNtfySettingsAreTheOwners(t *testing.T) {
	a := newEnforcedApp(t)
	owner := bearer(a.setupToken(t))
	a.addPerson(t, 7, "active")
	sess, err := a.app.Auth.MintPersonSession(7)
	if err != nil {
		t.Fatal(err)
	}
	asPerson := bearer(sess.Token)
	for _, method := range []string{"GET", "PUT"} {
		if rec := a.do(method, "/api/v1/ntfy", `{"iphone":true}`, asPerson); rec.Code != 403 {
			t.Errorf("%s by a person = %d", method, rec.Code)
		}
	}
	if rec := a.do("POST", "/api/v1/me/alerts/ntfy", `{}`, asPerson); rec.Code != 422 || !strings.Contains(rec.Body.String(), "not set up") {
		t.Errorf("ntfy before it is installed = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("PUT", "/api/v1/ntfy", `{}`, owner); rec.Code != 400 {
		t.Errorf("put without a value = %d", rec.Code)
	}
	if rec := a.do("PUT", "/api/v1/ntfy", `{"iphone":true}`, owner); rec.Code != 200 {
		t.Errorf("put = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do("GET", "/api/v1/ntfy", "", owner); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ready":false,"address":"","public":false,"iphone":true`) {
		t.Errorf("get = %d %s", rec.Code, rec.Body)
	}
}
