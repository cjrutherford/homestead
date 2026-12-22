package alerts

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode"

	"homestead/internal/catalog"
	"homestead/internal/firstrun"
	"homestead/internal/store"
)

const (
	ntfyContainer = "ntfy-ntfy"
	ntfyLocal     = "http://127.0.0.1:2586/"
	ntfyTimeout   = 20 * time.Second
	// ntfySweepEvery is how often accounts of removed people are looked for.
	ntfySweepEvery = time.Hour
	// ntfyRelay takes the signal that wakes the ntfy app on an iPhone.
	ntfyRelay = "https://ntfy.sh/"
	// ntfyAccounts starts the name of every account made here. The sweep
	// deletes only those, never one the owner made.
	ntfyAccounts = "homestead-"
)

// The refusals and failures of ntfy. None names an address or a topic.
var (
	ErrNoNtfy      = errors.New("ntfy is not set up; the owner installs it from the catalog first")
	ErrNtfyDown    = errors.New("ntfy did not answer; check that it is running")
	errNtfyAccount = errors.New("the ntfy account is missing; turn on alerts through ntfy again")
	errNtfyRefused = errors.New("ntfy did not accept the message")
	// errNtfySignal means the message is in ntfy, so it is not sent again.
	errNtfySignal = errors.New("sent, but the signal for iPhones did not reach ntfy.sh")
)

// Ntfy sends through the installed ntfy app. Everything goes through docker
// exec, so ntfy needs no other way in, and passwords only over stdin.
//
// VERIFIED AGAINST ntfy 2.38.4 (catalog/ntfy.yaml): the scripts below, and
// that a reader's account can read its own topic and nothing else.
type Ntfy struct {
	Store   *store.Store
	Secrets Secrets
	// Exec runs a command in the ntfy container and returns its output.
	Exec func(ctx context.Context, stdin string, args ...string) (string, error)
	// Address is where phones reach ntfy; empty while it is not installed.
	Address func() (address string, public bool, err error)
	// Client posts the iPhone signal; nil uses one that follows no redirect.
	Client *http.Client

	mu sync.Mutex // accounts are changed by one caller at a time
}

// ntfyAddReader makes a read-only account for one topic; the password is on
// stdin. An old account of that name goes first, which ends its phones.
const ntfyAddReader = `IFS= read -r NTFY_PASSWORD; export NTFY_PASSWORD
ntfy user del "$1" </dev/null >/dev/null 2>&1
ntfy user add "$1" </dev/null && ntfy access "$1" "$2" read-only </dev/null`

// ntfyPublish reads the administrator, the topic and the title as lines and
// the message as the rest. ntfy takes a message for a topic nobody can read,
// so a missing account is looked for first.
const ntfyPublish = `IFS= read -r NTFY_USER; IFS= read -r NTFY_TOPIC; IFS= read -r NTFY_TITLE
export NTFY_USER NTFY_TOPIC NTFY_TITLE
ntfy access "$1" </dev/null >/dev/null 2>&1 || { echo no-account; exit 0; }
exec ntfy publish`

// NtfyExec runs a command in the ntfy container.
func NtfyExec(ctx context.Context, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", ntfyContainer}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("alerts: ntfy: %w: %s", err, clip(strings.TrimSpace(stderr.String()), 200))
	}
	return stdout.String(), nil
}

func ntfyAccount(person int64) string {
	if person == Owner {
		return ntfyAccounts + "owner"
	}
	return fmt.Sprintf("%sperson-%d", ntfyAccounts, person)
}

// NtfyWay is whether a person can get alerts through ntfy.
type NtfyWay struct {
	Ready   bool   `json:"ready"`
	Address string `json:"address"`
	// Public is false while phones reach ntfy only at home.
	Public bool `json:"public"`
	// IPhone is the owner's choice to send iPhones a signal.
	IPhone bool `json:"iphone"`
}

// Way reads where ntfy is and the owner's choice.
func (n *Ntfy) Way() (NtfyWay, error) {
	var w NtfyWay
	var err error
	if w.Address, w.Public, err = n.Address(); err != nil {
		return w, err
	}
	w.Address = strings.TrimSuffix(w.Address, "/")
	w.Ready = w.Address != ""
	err = n.Store.DB().QueryRow(`SELECT iphone FROM ntfy_settings WHERE id = 1`).Scan(&w.IPhone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return w, fmt.Errorf("alerts: read ntfy settings: %w", err)
	}
	return w, nil
}

// SetIPhone stores the owner's choice.
func (n *Ntfy) SetIPhone(on bool) error {
	if _, err := n.Store.DB().Exec(`INSERT INTO ntfy_settings (id, iphone) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET iphone = excluded.iphone`, on); err != nil {
		return fmt.Errorf("alerts: save ntfy settings: %w", err)
	}
	return nil
}

// NtfyLogin is what a person enters in the ntfy app. The password is shown
// once and kept only by ntfy.
type NtfyLogin struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
	Topic    string `json:"topic"`
}

// AddNtfy turns ntfy on and returns the login. Doing it again keeps the topic
// and makes a new password, which signs out the phones that had the old one.
func (s *Service) AddNtfy(ctx context.Context, person int64) (NtfyLogin, error) {
	n := s.Ntfy
	way, err := n.Way()
	if err != nil {
		return NtfyLogin{}, err
	}
	if !way.Ready {
		return NtfyLogin{}, ErrNoNtfy
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	login := NtfyLogin{Server: way.Address, Username: ntfyAccount(person), Password: rand.Text()}
	endpoint := fmt.Sprintf("ntfy:%d", person)
	err = n.Store.DB().QueryRow(`SELECT address FROM alert_devices WHERE endpoint = ?`, endpoint).Scan(&login.Topic)
	if errors.Is(err, sql.ErrNoRows) {
		login.Topic = "alerts-" + strings.ToLower(rand.Text())
	} else if err != nil {
		return NtfyLogin{}, fmt.Errorf("alerts: read ntfy: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, ntfyTimeout)
	defer cancel()
	if _, err := n.Exec(ctx, login.Password+"\n", "sh", "-c", ntfyAddReader, "sh", login.Username, login.Topic); err != nil {
		return NtfyLogin{}, ErrNtfyDown
	}
	if _, err := n.Store.DB().Exec(`INSERT INTO alert_devices (person_id, kind, name, endpoint, address, p256dh, auth, created_at) VALUES (?, 'ntfy', 'ntfy app', ?, ?, '', '', ?)
		ON CONFLICT(endpoint) DO UPDATE SET failed_at = ''`, person, endpoint, login.Topic, s.stamp(s.Now())); err != nil {
		return NtfyLogin{}, fmt.Errorf("alerts: save ntfy: %w", err)
	}
	return login, nil
}

// Sweep deletes the accounts whose alerts were turned off, or whose person
// was removed. It runs after a removal and once an hour.
func (n *Ntfy) Sweep(ctx context.Context) error {
	way, err := n.Way()
	if err != nil || !way.Ready {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	keep, err := n.accounts()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, ntfyTimeout)
	defer cancel()
	out, err := n.Exec(ctx, "", "ntfy", "user", "list")
	if err != nil {
		return ErrNtfyDown
	}
	for line := range strings.Lines(out) {
		words := strings.Fields(line)
		if len(words) < 2 || words[0] != "user" || keep[words[1]] {
			continue
		}
		if name := words[1]; name == ntfyAccount(Owner) || strings.HasPrefix(name, ntfyAccounts+"person-") {
			if _, err := n.Exec(ctx, "", "ntfy", "user", "del", name); err != nil {
				return ErrNtfyDown
			}
		}
	}
	return nil
}

func (n *Ntfy) accounts() (map[string]bool, error) {
	rows, err := n.Store.DB().Query(`SELECT person_id FROM alert_devices WHERE kind = 'ntfy'`)
	if err != nil {
		return nil, fmt.Errorf("alerts: read ntfy: %w", err)
	}
	defer rows.Close()
	keep := map[string]bool{}
	for rows.Next() {
		var person int64
		if err := rows.Scan(&person); err != nil {
			return nil, fmt.Errorf("alerts: read ntfy: %w", err)
		}
		keep[ntfyAccount(person)] = true
	}
	return keep, rows.Err()
}

// Send puts one message on a person's topic, and tells ntfy.sh to wake
// iPhones if the owner turned that on.
func (n *Ntfy) Send(ctx context.Context, person int64, topic string, msg message, now time.Time) error {
	way, err := n.Way()
	if err != nil {
		return err
	}
	if !way.Ready {
		return ErrNoNtfy
	}
	password, err := n.Secrets.Get(catalog.SecretStoreName("ntfy", "admin_password"))
	if err != nil {
		return fmt.Errorf("alerts: read ntfy password: %w", err)
	}
	title, lines := msg.words(now, "through ntfy")
	// The title is one line of stdin, so it must not hold a line break.
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
	stdin := strings.Join([]string{firstrun.NtfyAdminAccount + ":" + password, ntfyLocal + topic, title, strings.Join(lines, "\n")}, "\n")
	ctx, cancel := context.WithTimeout(ctx, ntfyTimeout)
	defer cancel()
	out, err := n.Exec(ctx, stdin, "sh", "-c", ntfyPublish, "sh", ntfyAccount(person))
	if err != nil {
		return ErrNtfyDown
	}
	if strings.TrimSpace(out) == "no-account" {
		return errNtfyAccount
	}
	var sent struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(out), &sent) != nil || sent.ID == "" {
		return errNtfyRefused
	}
	if way.IPhone && n.signal(ctx, way.Address+"/"+topic, sent.ID) != nil {
		return errNtfySignal
	}
	return nil
}

// signal does what ntfy's upstream-base-url does, from here so the owner can
// switch it without changing the app. ntfy.sh gets the message ID and a hash
// of the topic's address. The iPhone then reads the message from home.
func (n *Ntfy) signal(ctx context.Context, topicURL, id string) error {
	sum := sha256.Sum256([]byte(topicURL))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ntfyRelay+hex.EncodeToString(sum[:]), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ntfy-relay")
	req.Header.Set("X-Poll-ID", id)
	client := n.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ntfy.sh answered %d", res.StatusCode)
	}
	return nil
}
