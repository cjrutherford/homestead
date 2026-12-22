package alerts

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homestead/internal/secret"
	"homestead/internal/store"
)

// MailPasswordName holds the password of the owner's mail server account.
const MailPasswordName = secret.SystemSecretPrefix + "mail_password"

// mailTimeout bounds one conversation with the mail server.
const mailTimeout = 20 * time.Second

// The two ways to reach a mail server. Both are encrypted before anything is
// sent, and both check the server's certificate.
const (
	MailTLS      = "tls"
	MailSTARTTLS = "starttls"
)

// The refusals of the mail settings and of turning email on.
var (
	ErrNoMail       = errors.New("email is not set up; the owner adds a mail server first")
	ErrNoAddress    = errors.New("this account has no email address; the owner can add one on the People page")
	ErrMailAddress  = errors.New("enter one plain email address, such as name@example.com")
	ErrOwnAddress   = errors.New("alerts go to the address of your account; the owner can change it on the People page")
	ErrMailHost     = errors.New("the mail server must be a name or an IP address, without a port")
	ErrMailPort     = errors.New("the port must be between 1 and 65535")
	ErrMailSecurity = errors.New("security must be tls or starttls")
	ErrMailUser     = errors.New("the mail server's username is missing or too long")
	ErrMailPassword = errors.New("enter the mail server's password")
)

// MailServer is the owner's mail server account, without its password.
type MailServer struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	// From is the address the alerts are sent from.
	From string `json:"from"`
}

// MailError is a failure at the mail server. Its text names no address, so
// everyone may see it; Detail is for the owner.
type MailError struct {
	text  string
	cause error
}

func (e *MailError) Error() string { return e.text }
func (e *MailError) Unwrap() error { return e.cause }

// Detail adds what the server or the network said.
func (e *MailError) Detail() string { return e.text + ": " + clip(e.cause.Error(), 200) }

// Mail sends email through the owner's mail server.
type Mail struct {
	Store   *store.Store
	Secrets Secrets
	// Roots are the certificates to trust; nil means the system's.
	Roots *x509.CertPool
	Now   func() time.Time
}

var mailHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

func (m MailServer) check() error {
	if _, err := netip.ParseAddr(m.Host); err != nil && !mailHost.MatchString(m.Host) {
		return ErrMailHost
	}
	switch {
	case m.Port < 1 || m.Port > 65535:
		return ErrMailPort
	case m.Security != MailTLS && m.Security != MailSTARTTLS:
		return ErrMailSecurity
	case m.Username == "" || len(m.Username) > 254:
		return ErrMailUser
	}
	return checkAddress(m.From)
}

// checkAddress accepts one bare address, so nothing can add a header or a
// second recipient.
func checkAddress(address string) error {
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || len(address) > 254 {
		return ErrMailAddress
	}
	for _, r := range address {
		if r <= ' ' || r > '~' {
			return ErrMailAddress
		}
	}
	return nil
}

// Server returns the mail server; ok is false while none is set up.
func (m *Mail) Server() (server MailServer, ok bool, err error) {
	err = m.Store.DB().QueryRow(`SELECT host, port, security, username, sender FROM mail_server WHERE id = 1`).
		Scan(&server.Host, &server.Port, &server.Security, &server.Username, &server.From)
	if errors.Is(err, sql.ErrNoRows) {
		return server, false, nil
	}
	if err != nil {
		return server, false, fmt.Errorf("alerts: read mail server: %w", err)
	}
	return server, true, nil
}

// Set signs in to the server and saves it if that works. An empty password
// keeps the stored one, but only for the same account on the same server:
// otherwise a changed host would be handed the password.
func (m *Mail) Set(ctx context.Context, server MailServer, password string) error {
	if err := server.check(); err != nil {
		return err
	}
	if password == "" {
		old, ok, err := m.Server()
		if err != nil {
			return err
		}
		if !ok || old.Host != server.Host || old.Port != server.Port || old.Username != server.Username {
			return ErrMailPassword
		}
		if password, err = m.Secrets.Get(MailPasswordName); err != nil {
			return fmt.Errorf("alerts: read mail password: %w", err)
		}
	}
	client, err := m.dial(ctx, server, password)
	if err != nil {
		return err
	}
	_ = client.Quit() // the sign-in is what counts
	if err := m.Secrets.SetSystem(MailPasswordName, password); err != nil {
		return fmt.Errorf("alerts: save mail password: %w", err)
	}
	if _, err := m.Store.DB().Exec(`INSERT INTO mail_server (id, host, port, security, username, sender) VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET host = excluded.host, port = excluded.port, security = excluded.security, username = excluded.username, sender = excluded.sender`,
		server.Host, server.Port, server.Security, server.Username, server.From); err != nil {
		return fmt.Errorf("alerts: save mail server: %w", err)
	}
	return nil
}

// Remove forgets the server and its password, and turns email off for
// everyone.
func (m *Mail) Remove() error {
	tx, err := m.Store.DB().Begin()
	if err != nil {
		return fmt.Errorf("alerts: remove mail server: %w", err)
	}
	defer tx.Rollback() // no-op after Commit
	for _, q := range []string{
		`DELETE FROM alert_outbox WHERE device_id IN (SELECT id FROM alert_devices WHERE kind = 'email')`,
		`DELETE FROM alert_devices WHERE kind = 'email'`,
		`DELETE FROM mail_server`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return fmt.Errorf("alerts: remove mail server: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("alerts: remove mail server: %w", err)
	}
	return m.Secrets.Delete(MailPasswordName)
}

// dial connects, encrypts and signs in. The password is sent only after the
// server's certificate was checked.
func (m *Mail) dial(ctx context.Context, server MailServer, password string) (*smtp.Client, error) {
	address := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	config := &tls.Config{ServerName: server.Host, RootCAs: m.Roots, MinVersion: tls.VersionTLS12}
	deadline := time.Now().Add(mailTimeout)
	conn, err := (&net.Dialer{Deadline: deadline}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, mailFailure("", err)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return nil, mailFailure("", err)
	}
	if server.Security == MailTLS {
		conn = tls.Client(conn, config)
	}
	client, err := smtp.NewClient(conn, server.Host)
	if err != nil {
		conn.Close()
		return nil, mailFailure("the connection", err)
	}
	if server.Security == MailSTARTTLS {
		if err := client.StartTLS(config); err != nil {
			client.Close()
			return nil, mailFailure("encryption", err)
		}
	}
	if err := client.Auth(smtp.PlainAuth("", server.Username, password, server.Host)); err != nil {
		client.Close()
		return nil, mailFailure("the username or password", err)
	}
	return client, nil
}

func mailFailure(what string, err error) error {
	var cert *tls.CertificateVerificationError
	var reply *textproto.Error
	switch {
	case errors.As(err, &cert):
		return &MailError{"the mail server's certificate is not trusted for that name", err}
	case errors.As(err, &reply):
		return &MailError{fmt.Sprintf("the mail server did not accept %s (%d)", what, reply.Code), err}
	}
	return &MailError{"the mail server could not be reached or did not answer as expected", err}
}

// Send sends one message to one address.
func (m *Mail) Send(ctx context.Context, to string, msg message) error {
	if err := checkAddress(to); err != nil {
		return err
	}
	server, ok, err := m.Server()
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoMail
	}
	password, err := m.Secrets.Get(MailPasswordName)
	if err != nil {
		return fmt.Errorf("alerts: read mail password: %w", err)
	}
	text, err := m.compose(server.From, to, msg)
	if err != nil {
		return err
	}
	client, err := m.dial(ctx, server, password)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Mail(server.From); err != nil {
		return mailFailure("the sender's address", err)
	}
	if err := client.Rcpt(to); err != nil {
		return mailFailure("the recipient's address", err)
	}
	body, err := client.Data()
	if err != nil {
		return mailFailure("the message", err)
	}
	if _, err := body.Write(text); err != nil {
		return mailFailure("the message", err)
	}
	if err := body.Close(); err != nil {
		return mailFailure("the message", err)
	}
	_ = client.Quit() // the message is accepted already
	return nil
}

var stateWords = map[string]string{
	Up: "is back up", Down: "is down", Unreachable: "cannot be reached from outside the home",
	Attention: "needs attention", Fine: "is fine again",
}

// words is the message as a title and lines of text, for email and ntfy.
func (msg message) words(now time.Time, how string) (title string, lines []string) {
	for _, e := range msg.Alerts {
		lines = append(lines, fmt.Sprintf("%s %s (%s).", e.Title, stateWords[e.State], e.At.In(now.Location()).Format("2 January, 15:04 MST")))
	}
	if msg.More > 0 {
		lines = append(lines, fmt.Sprintf("%d more changed. The Alerts button on the apps page lists them.", msg.More))
	}
	title = fmt.Sprintf("Homestead: %d changes", len(msg.Alerts)+msg.More)
	switch {
	case msg.Test:
		title = "Homestead: test alert"
		lines = []string{"This is a test. Homestead can send you alerts " + how + "."}
	case len(msg.Alerts) == 1 && msg.More == 0:
		title = msg.Alerts[0].Title + " " + stateWords[msg.Alerts[0].State]
	}
	return title, lines
}

// compose writes the email. Titles can hold any text, so the subject is
// encoded and the body is quoted-printable.
func (m *Mail) compose(from, to string, msg message) ([]byte, error) {
	now := m.Now()
	subject, lines := msg.words(now, "by email")
	lines = append(lines, "", "To choose which alerts you get, or to stop them, use the Alerts button on the Homestead apps page.")

	var out bytes.Buffer
	domain := from[strings.LastIndexByte(from, '@')+1:]
	for _, h := range [][2]string{
		{"From", (&mail.Address{Name: "Homestead", Address: from}).String()},
		{"To", (&mail.Address{Address: to}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "quoted-printable"},
	} {
		out.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	out.WriteString("\r\n")
	body := quotedprintable.NewWriter(&out)
	if _, err := body.Write([]byte(strings.Join(lines, "\r\n") + "\r\n")); err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// EmailWay is whether a person can get alerts by email, and where they go.
type EmailWay struct {
	// Ready is false until the owner has set up a mail server.
	Ready bool `json:"ready"`
	// Address is the person's own; empty for the owner, who enters one.
	Address string `json:"address"`
}

func (s *Service) emailWay(person int64) (EmailWay, error) {
	_, ok, err := s.Mail.Server()
	if err != nil {
		return EmailWay{}, err
	}
	way := EmailWay{Ready: ok}
	if person != Owner {
		way.Address, err = s.Address(person)
	}
	return way, err
}

// AddEmail turns email on. A person's alerts go to the address the owner
// keeps for them; only the owner names an address.
func (s *Service) AddEmail(person int64, address string) error {
	address = strings.TrimSpace(address)
	way, err := s.emailWay(person)
	if err != nil {
		return err
	}
	if !way.Ready {
		return ErrNoMail
	}
	to := address
	if person != Owner {
		if address != "" {
			return ErrOwnAddress
		}
		if to = way.Address; to == "" {
			return ErrNoAddress
		}
	}
	if err := checkAddress(to); err != nil {
		return err
	}
	// Only the owner's address is stored here. A person's is read when a
	// message is sent, so a corrected address counts at once.
	if _, err := s.Store.DB().Exec(`INSERT INTO alert_devices (person_id, kind, name, endpoint, address, p256dh, auth, created_at) VALUES (?, 'email', '', ?, ?, '', '', ?)
		ON CONFLICT(endpoint) DO UPDATE SET address = excluded.address, failed_at = ''`,
		person, fmt.Sprintf("email:%d", person), address, s.stamp(s.Now())); err != nil {
		return fmt.Errorf("alerts: save email: %w", err)
	}
	return nil
}
