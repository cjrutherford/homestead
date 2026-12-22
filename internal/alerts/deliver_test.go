package alerts

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"homestead/internal/secret"
)

type memSecrets map[string]string

func (m memSecrets) Get(name string) (string, error) {
	if v, ok := m[name]; ok {
		return v, nil
	}
	return "", secret.ErrNotFound
}

func (m memSecrets) SetSystem(name, value string) error { m[name] = value; return nil }
func (m memSecrets) Delete(name string) error           { delete(m, name); return nil }

func decode(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The example of RFC 8291 section 5 and appendix A.
func TestSealPushMatchesTheRFC(t *testing.T) {
	from, err := ecdh.P256().NewPrivateKey(decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	to, err := ecdh.P256().NewPublicKey(decode(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := sealPush([]byte("When I grow up, I want to be a watermelon"), to, decode(t, "BTBZMqHH6r4Tts7J_aSIgg"), from, decode(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("sealed = %s", b64.EncodeToString(got))
	}
}

// browser is a fake browser and its push service.
type browser struct {
	t      *testing.T
	key    *ecdh.PrivateKey
	auth   []byte
	status int
	down   bool
	got    []message
	auths  []string
}

func newBrowser(t *testing.T) *browser {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, key: key, auth: []byte("0123456789abcdef"), status: 201}
}

func (b *browser) sub(path string) Subscription {
	return Subscription{Endpoint: "https://fcm.googleapis.com/" + path, P256DH: b64.EncodeToString(b.key.PublicKey().Bytes()), Auth: b64.EncodeToString(b.auth)}
}

func (b *browser) RoundTrip(r *http.Request) (*http.Response, error) {
	if b.down {
		return nil, errors.New("dial " + r.URL.String())
	}
	body, _ := io.ReadAll(r.Body)
	b.auths = append(b.auths, r.Header.Get("Authorization"))
	if r.Header.Get("TTL") == "" || r.Header.Get("Content-Encoding") != "aes128gcm" {
		b.t.Errorf("headers = %v", r.Header)
	}
	if b.status == 201 {
		b.got = append(b.got, b.open(body))
	}
	return &http.Response{StatusCode: b.status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func (b *browser) open(body []byte) message {
	b.t.Helper()
	salt, sender, sealed := body[:16], body[21:86], body[86:]
	from, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		b.t.Fatal(err)
	}
	shared, _ := b.key.ECDH(from)
	ikm, _ := hkdf.Key(sha256.New, shared, b.auth, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(sender), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	text, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(text[:len(text)-1], &m); err != nil {
		b.t.Fatal(err)
	}
	return m
}

func (f *fixture) deliver() {
	f.t.Helper()
	if err := f.Deliver(context.Background()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(table string) (n int) {
	f.t.Helper()
	if err := f.Store.DB().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// pushFixture has Immich and Memos up, and one browser for the owner.
func pushFixture(t *testing.T) (*fixture, *browser, *[]string) {
	f, b := newFixture(t), newBrowser(t)
	audits := &[]string{}
	f.Push.Client = &http.Client{Transport: b}
	f.Audit = func(person int64, ok bool, detail string) {
		*audits = append(*audits, alertsAudit(person, ok, detail))
	}
	f.set("app:immich", "up", "app:memos", "up")
	f.run()
	if err := f.AddDevice(Owner, " Laptop ", b.sub("one")); err != nil {
		t.Fatal(err)
	}
	return f, b, audits
}

func alertsAudit(person int64, ok bool, detail string) string {
	word := "error"
	if ok {
		word = "ok"
	}
	return string(rune('0'+person)) + " " + word + " " + detail
}

func TestOneMessageForOneRun(t *testing.T) {
	f, b, audits := pushFixture(t)
	f.set("app:immich", "down", "app:memos", "down")
	f.run()
	f.run()
	f.deliver()
	f.deliver()
	if len(b.got) != 1 || len(b.got[0].Alerts) != 2 || b.got[0].Alerts[0].Title != "Title app:immich" || b.got[0].Alerts[0].State != Down {
		t.Fatalf("got %+v", b.got)
	}
	if len(*audits) != 1 || (*audits)[0] != "0 ok browser push" {
		t.Fatalf("audits = %q", *audits)
	}
	checkToken(t, f, b.auths[0])
}

func checkToken(t *testing.T, f *fixture, header string) {
	t.Helper()
	token, key, ok := strings.Cut(strings.TrimPrefix(header, "vapid t="), ", k=")
	public, err := f.Push.PublicKey()
	if err != nil || !ok || key != public {
		t.Fatalf("header %q, key %q, %v", header, public, err)
	}
	parts := strings.Split(token, ".")
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(decode(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != "https://fcm.googleapis.com" || claims.Exp <= f.now.Unix() || claims.Exp > f.now.Add(24*time.Hour).Unix() {
		t.Fatalf("claims = %+v", claims)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), decode(t, key))
	if err != nil {
		t.Fatal(err)
	}
	sum, sig := sha256.Sum256([]byte(parts[0]+"."+parts[1])), decode(t, parts[2])
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the signature does not verify")
	}
}

// Access is read when the message is sent, so an app a person lost between
// the alert and the delivery is not in it.
func TestDeliveryChecksAccessAgain(t *testing.T) {
	f, b, _ := pushFixture(t)
	if err := f.RemoveDevice(Owner, 1); err != nil {
		t.Fatal(err)
	}
	f.grants[7] = map[string]bool{"immich": true, "memos": true}
	for _, app := range []string{"immich", "memos"} {
		if err := f.Set(7, app, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.AddDevice(7, "Phone", b.sub("sam")); err != nil {
		t.Fatal(err)
	}
	f.set("app:immich", "down", "app:memos", "down")
	f.run()
	f.run()
	delete(f.grants[7], "memos")
	f.deliver()
	if len(b.got) != 1 || len(b.got[0].Alerts) != 1 || b.got[0].Alerts[0].Title != "Title app:immich" {
		t.Fatalf("got %+v", b.got)
	}
	f.grants[7] = nil // disabled
	f.set("app:immich", "up", "app:memos", "up")
	f.run()
	f.run()
	f.deliver()
	if len(b.got) != 1 || f.count("alert_outbox") != 0 {
		t.Fatalf("a disabled person got %+v", b.got)
	}
}

func TestFailedMessageIsRetriedForAnHour(t *testing.T) {
	f, b, audits := pushFixture(t)
	b.down = true
	f.set("app:immich", "down", "app:memos", "up")
	f.run()
	f.run()
	f.deliver()
	f.now = f.now.Add(2 * time.Minute)
	b.down = false
	f.deliver()
	if len(b.got) != 1 || len(*audits) != 1 {
		t.Fatalf("after a short outage: %+v %q", b.got, *audits)
	}

	b.status = 500
	f.set("app:immich", "up", "app:memos", "up")
	f.run()
	f.run()
	for range 14 {
		f.deliver()
		f.now = f.now.Add(5 * time.Minute)
	}
	failing, err := f.Failing()
	if err != nil || len(failing) != 1 || failing[0] != Owner || f.count("alert_outbox") != 0 {
		t.Fatalf("failing = %v %v", failing, err)
	}
	if last := (*audits)[len(*audits)-1]; len(*audits) != 2 || last != "0 error browser push: the push service answered 500" {
		t.Fatalf("audits = %q", *audits)
	}
	b.status = 201
	if _, err := f.Test(context.Background(), Owner); err != nil {
		t.Fatal(err)
	}
	if failing, _ := f.Failing(); len(failing) != 0 || !b.got[1].Test {
		t.Fatalf("after a delivered test: %v %+v", failing, b.got)
	}
}

func TestGoneBrowserIsRemoved(t *testing.T) {
	f, b, _ := pushFixture(t)
	b.status = 410
	results, err := f.Test(context.Background(), Owner)
	if err != nil || len(results) != 1 || results[0].Name != "Laptop" || results[0].Error == "" {
		t.Fatalf("results = %+v %v", results, err)
	}
	if _, err := f.Test(context.Background(), Owner); !errors.Is(err, ErrNoWay) {
		t.Fatalf("err = %v", err)
	}
}

func TestDevices(t *testing.T) {
	f, b, _ := pushFixture(t)
	for _, address := range []string{
		"http://fcm.googleapis.com/x", "https://fcm.googleapis.com:8443/x", "https://192.168.1.1/x", "https://fcm.googleapis.com.evil.example/x",
		"https://user@fcm.googleapis.com/x", "https://evilpush.apple.com.example/x", "https://localhost/x", "",
	} {
		s := b.sub("x")
		s.Endpoint = address
		if err := f.AddDevice(Owner, "x", s); !errors.Is(err, ErrPushAddress) {
			t.Errorf("%q: %v", address, err)
		}
	}
	for _, address := range []string{"https://updates.push.services.mozilla.com/wpush/v2/x", "https://web.push.apple.com/x", "https://wns2-par02p.notify.windows.com/w/?token=x"} {
		if err := checkPushAddress(address); err != nil {
			t.Errorf("%q: %v", address, err)
		}
	}
	bad := b.sub("x")
	bad.Auth = "short"
	if err := f.AddDevice(Owner, "x", bad); !errors.Is(err, ErrPushKeys) {
		t.Errorf("bad keys: %v", err)
	}
	if err := f.AddDevice(Owner, "  ", b.sub("x")); !errors.Is(err, ErrDeviceName) {
		t.Errorf("no name: %v", err)
	}
	if err := f.RemoveDevice(7, 1); !errors.Is(err, ErrNoDevice) {
		t.Errorf("another person's device: %v", err)
	}
	// The next user of the same browser takes it over.
	if err := f.AddDevice(7, "Shared", b.sub("one")); err != nil {
		t.Fatal(err)
	}
	mine, _ := f.Devices(Owner)
	theirs, _ := f.Devices(7)
	if len(mine) != 0 || len(theirs) != 1 {
		t.Fatalf("mine %+v, theirs %+v", mine, theirs)
	}
	for i := range maxDevices - 1 {
		if err := f.AddDevice(7, "More", b.sub("m"+string(rune('a'+i)))); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.AddDevice(7, "Eleven", b.sub("z")); !errors.Is(err, ErrDeviceMany) {
		t.Fatalf("eleventh: %v", err)
	}
	if err := f.AddDevice(7, "Again", b.sub("one")); err != nil {
		t.Fatalf("the same browser again: %v", err)
	}
}

// The largest message still fits in the one record push services accept.
func TestLargestMessageFits(t *testing.T) {
	m := message{More: 99}
	for range maxAlerts {
		m.Alerts = append(m.Alerts, Event{Title: clip(strings.Repeat("<", 200), maxTitle), State: Unreachable, At: time.Now().UTC()})
	}
	text, err := json.Marshal(m)
	if err != nil || len(text) > pushRecord-pushOverhead {
		t.Fatalf("%d bytes, %v", len(text), err)
	}
}
