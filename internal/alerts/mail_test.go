package alerts

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// postOffice is a small mail server with its own certificate.
type postOffice struct {
	t        *testing.T
	port     int
	roots    *x509.CertPool
	config   *tls.Config
	implicit bool

	mu       sync.Mutex
	noTLS    bool   // does not offer STARTTLS
	refuse   string // the answer to RCPT
	signIns  []string
	envelope []string
	messages []string
	plain    []string // what was said before encryption
}

func newPostOffice(t *testing.T, implicit bool) *postOffice {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true}
	raw, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	p := &postOffice{t: t, port: listener.Addr().(*net.TCPAddr).Port, roots: x509.NewCertPool(), implicit: implicit,
		config: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}}
	p.roots.AddCert(cert)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go p.serve(conn)
		}
	}()
	return p
}

func (p *postOffice) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	secure := p.implicit
	if secure {
		conn = tls.Server(conn, p.config)
	}
	in := bufio.NewReader(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	say("220 post")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		p.mu.Lock()
		if !secure {
			p.plain = append(p.plain, line)
		}
		noTLS, refuse := p.noTLS, p.refuse
		p.mu.Unlock()
		word, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(word) {
		case "EHLO":
			switch {
			case secure:
				say("250-post\r\n250 AUTH PLAIN")
			case noTLS:
				say("250-post\r\n250 AUTH PLAIN")
			default:
				say("250-post\r\n250 STARTTLS")
			}
		case "STARTTLS":
			if noTLS {
				say("502 not here")
				continue
			}
			say("220 go")
			conn = tls.Server(conn, p.config)
			in, secure = bufio.NewReader(conn), true
		case "AUTH":
			token, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			p.mu.Lock()
			p.signIns = append(p.signIns, string(token))
			p.mu.Unlock()
			if string(token) != "\x00alerts\x00right" {
				say("535 no")
				continue
			}
			say("235 yes")
		case "MAIL":
			say("250 ok")
		case "RCPT":
			if refuse != "" {
				say(refuse)
				continue
			}
			p.mu.Lock()
			p.envelope = append(p.envelope, rest)
			p.mu.Unlock()
			say("250 ok")
		case "DATA":
			say("354 go")
			var text strings.Builder
			for {
				l, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				text.WriteString(l)
			}
			p.mu.Lock()
			p.messages = append(p.messages, text.String())
			p.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (p *postOffice) server() MailServer {
	security := MailSTARTTLS
	if p.implicit {
		security = MailTLS
	}
	return MailServer{Host: "127.0.0.1", Port: p.port, Security: security, Username: "alerts", From: "alerts@home.example"}
}

// read returns the subject and the text of a message.
func (p *postOffice) read(i int) (subject, text string, header mail.Header) {
	p.t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.messages) <= i {
		p.t.Fatalf("%d messages, want more than %d", len(p.messages), i)
	}
	m, err := mail.ReadMessage(strings.NewReader(p.messages[i]))
	if err != nil {
		p.t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil {
		p.t.Fatal(err)
	}
	subject, err = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil {
		p.t.Fatal(err)
	}
	return subject, string(body), m.Header
}

// mailFixture has Immich and Memos up and a working mail server.
func mailFixture(t *testing.T, implicit bool) (*fixture, *postOffice, *[]string) {
	t.Helper()
	f, p, audits := newFixture(t), newPostOffice(t, implicit), &[]string{}
	f.Mail.Roots = p.roots
	f.Audit = func(person int64, ok bool, detail string) { *audits = append(*audits, alertsAudit(person, ok, detail)) }
	f.set("app:immich", "up", "app:memos", "up")
	f.run()
	if err := f.Mail.Set(context.Background(), p.server(), "right"); err != nil {
		t.Fatal(err)
	}
	return f, p, audits
}

func TestEmailOneMessageForOneRun(t *testing.T) {
	for _, implicit := range []bool{true, false} {
		f, p, audits := mailFixture(t, implicit)
		if err := f.AddEmail(Owner, " owner@home.example "); err != nil {
			t.Fatal(err)
		}
		f.set("app:immich", "down", "app:memos", "down")
		f.run()
		f.run()
		f.deliver()
		f.deliver()
		if len(p.messages) != 1 || len(p.envelope) != 1 || p.envelope[0] != "TO:<owner@home.example>" {
			t.Fatalf("messages %q, envelope %q", p.messages, p.envelope)
		}
		subject, text, header := p.read(0)
		if subject != "Homestead: 2 changes" || !strings.Contains(text, "Title app:immich is down (22 December, 12:02 UTC).\r\nTitle app:memos is down") {
			t.Errorf("subject %q, text %q", subject, text)
		}
		if header.Get("From") != `"Homestead" <alerts@home.example>` || !strings.HasSuffix(header.Get("Message-ID"), "@home.example>") || header.Get("Date") == "" {
			t.Errorf("header = %v", header)
		}
		if len(*audits) != 1 || (*audits)[0] != "0 ok email" {
			t.Errorf("audits = %q", *audits)
		}
		if said := strings.Join(p.plain, "\n"); strings.Contains(said, "AUTH") || strings.Contains(said, "MAIL") {
			t.Errorf("said without encryption: %q", said)
		}
		// Back up, alone in its message.
		f.set("app:immich", "up", "app:memos", "down")
		f.run()
		f.run()
		f.deliver()
		if subject, _, _ := p.read(1); subject != "Title app:immich is back up" {
			t.Errorf("subject = %q", subject)
		}
	}
}

func TestEmailGoesToThePersonsCurrentAddress(t *testing.T) {
	f, p, _ := mailFixture(t, true)
	f.grants[7] = map[string]bool{"immich": true}
	if err := f.AddEmail(7, ""); !errors.Is(err, ErrNoAddress) {
		t.Fatalf("no address: %v", err)
	}
	f.emails[7] = "sam@old.example"
	if err := f.AddEmail(7, "else@evil.example"); !errors.Is(err, ErrOwnAddress) {
		t.Fatalf("another address: %v", err)
	}
	for range 2 { // twice is still one
		if err := f.AddEmail(7, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Set(7, "immich", true); err != nil {
		t.Fatal(err)
	}
	v, err := f.View(7)
	if err != nil || !v.Email.Ready || v.Email.Address != "sam@old.example" || len(v.Devices) != 1 || v.Devices[0].Kind != KindEmail || v.Devices[0].Name != "Email to sam@old.example" || v.Devices[0].Mark != "" {
		t.Fatalf("view = %+v, %v", v, err)
	}
	f.set("app:immich", "down", "app:memos", "down")
	f.run()
	f.run()
	f.emails[7] = "sam@new.example"
	f.deliver()
	if len(p.envelope) != 1 || p.envelope[0] != "TO:<sam@new.example>" {
		t.Fatalf("envelope = %q", p.envelope)
	}
	if _, text, _ := p.read(0); strings.Contains(text, "memos") {
		t.Errorf("an app they cannot open: %q", text)
	}
	// Access is read again when the message is sent.
	f.set("app:immich", "up", "app:memos", "down")
	f.run()
	f.run()
	f.grants[7] = nil
	f.deliver()
	if len(p.messages) != 1 || f.count("alert_outbox") != 0 {
		t.Errorf("sent %d after losing access", len(p.messages))
	}
}

func TestEmailFailureIsShownWithoutAddresses(t *testing.T) {
	f, p, audits := mailFixture(t, true)
	if err := f.AddEmail(Owner, "owner@home.example"); err != nil {
		t.Fatal(err)
	}
	p.refuse = "550 no owner@home.example here"
	results, err := f.Test(context.Background(), Owner)
	if err != nil || len(results) != 1 || results[0].Error != "the mail server did not accept the recipient's address (550)" {
		t.Fatalf("test = %+v, %v", results, err)
	}
	f.set("app:immich", "down", "app:memos", "up")
	f.run()
	f.run()
	f.deliver()
	f.now = f.now.Add(retryFor + time.Minute)
	f.deliver()
	if len(*audits) != 1 || (*audits)[0] != "0 error email: the mail server did not accept the recipient's address (550)" {
		t.Fatalf("audits = %q", *audits)
	}
	if who, err := f.Failing(); err != nil || len(who) != 1 {
		t.Fatalf("failing = %v, %v", who, err)
	}
	p.refuse = ""
	if results, _ = f.Test(context.Background(), Owner); results[0].Error != "" {
		t.Fatalf("test = %+v", results)
	}
	if who, _ := f.Failing(); len(who) != 0 {
		t.Errorf("still failing after a message arrived: %v", who)
	}
	if subject, _, _ := p.read(0); subject != "Homestead: test alert" {
		t.Errorf("subject = %q", subject)
	}
}

func TestMailServerSettings(t *testing.T) {
	ctx := context.Background()
	f, p := newFixture(t), newPostOffice(t, false)
	if err := f.AddEmail(Owner, "owner@home.example"); !errors.Is(err, ErrNoMail) {
		t.Fatalf("before a server: %v", err)
	}
	good := p.server()
	for want, change := range map[error]func(*MailServer){
		ErrMailHost:     func(m *MailServer) { m.Host = "mail.example:25" },
		ErrMailPort:     func(m *MailServer) { m.Port = 0 },
		ErrMailSecurity: func(m *MailServer) { m.Security = "none" },
		ErrMailUser:     func(m *MailServer) { m.Username = "" },
		ErrMailAddress:  func(m *MailServer) { m.From = "Home <a@b.example>" },
	} {
		s := good
		change(&s)
		if err := f.Mail.Set(ctx, s, "right"); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
	if err := f.Mail.Set(ctx, good, ""); !errors.Is(err, ErrMailPassword) {
		t.Errorf("no password: %v", err)
	}
	// An unknown certificate, before the password is sent.
	var failed *MailError
	if err := f.Mail.Set(ctx, good, "right"); !errors.As(err, &failed) || !strings.Contains(err.Error(), "certificate") || len(p.signIns) != 0 {
		t.Errorf("unknown certificate: %v, signed in %q", err, p.signIns)
	}
	f.Mail.Roots = p.roots
	p.noTLS = true
	if err := f.Mail.Set(ctx, good, "right"); !errors.As(err, &failed) || !strings.Contains(err.Error(), "encryption") || len(p.signIns) != 0 {
		t.Errorf("no encryption: %v, signed in %q", err, p.signIns)
	}
	p.noTLS = false
	if err := f.Mail.Set(ctx, good, "wrong"); !errors.As(err, &failed) || !strings.Contains(err.Error(), "(535)") {
		t.Errorf("wrong password: %v", err)
	}
	if _, ok, _ := f.Mail.Server(); ok {
		t.Fatal("a server that did not work was saved")
	}
	if err := f.Mail.Set(ctx, good, "right"); err != nil {
		t.Fatal(err)
	}
	// The stored password goes only to the same account on the same server.
	other := good
	other.From = "new@home.example"
	if err := f.Mail.Set(ctx, other, ""); err != nil {
		t.Errorf("a new sender: %v", err)
	}
	other.Host = "localhost"
	if err := f.Mail.Set(ctx, other, ""); !errors.Is(err, ErrMailPassword) {
		t.Errorf("a new host: %v", err)
	}
	if err := f.AddEmail(Owner, "owner@home.example"); err != nil {
		t.Fatal(err)
	}
	if err := f.Mail.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Mail.Secrets.Get(MailPasswordName); err == nil || f.count("alert_devices") != 0 || f.count("mail_server") != 0 {
		t.Error("something is left after removing the server")
	}
}

// A title cannot add a header, and an address cannot add a recipient.
func TestEmailCannotBeInjected(t *testing.T) {
	m := &Mail{Now: time.Now}
	raw, err := m.compose("a@home.example", "b@home.example", message{Alerts: []Event{{Title: "Büro\r\nBcc: x@evil.example\r\n\r\nhi", State: Down}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil || got.Header.Get("Bcc") != "" || got.Header.Get("Content-Type") == "" {
		t.Fatalf("message = %q, %v", raw, err)
	}
	for _, a := range []string{"", "a", "a@b\r\nBcc: c@d", "a@b, c@d", "Sam <a@b>", "ä@b.example", `"a b"@c.example`} {
		if checkAddress(a) == nil {
			t.Errorf("%q was accepted", a)
		}
	}
}
