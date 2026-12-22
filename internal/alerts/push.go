package alerts

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"homestead/internal/secret"
)

// PushKeyName holds the key that signs browser push messages (RFC 8292).
// Browsers bind their subscription to it, so a new key ends all of them.
const PushKeyName = secret.SystemSecretPrefix + "push_key"

// pushSubject is the contact RFC 8292 asks for. It is the same for every
// Homestead and says nothing about the owner or the server.
const pushSubject = "mailto:homestead@example.com"

const (
	pushTTL = 24 * time.Hour
	// pushRecord is the one record a message uses; services refuse more.
	pushRecord = 4096
	// pushOverhead is the header, the end mark and the seal of that record.
	pushOverhead = 16 + 4 + 1 + 65 + 1 + 16
)

// The refusals of a push subscription and of a send.
var (
	ErrPushAddress = errors.New("this browser's push service is not one Homestead knows")
	ErrPushKeys    = errors.New("the browser's push keys are not valid")
	// errPushGone: the browser dropped the subscription.
	errPushGone = errors.New("the browser no longer accepts messages")
)

var b64 = base64.RawURLEncoding

// Secrets is the part of the secret store delivery needs.
type Secrets interface {
	Get(name string) (string, error)
	SetSystem(name, value string) error
	Delete(name string) error
}

// Push signs, encrypts and posts browser push messages.
type Push struct {
	Secrets Secrets
	// Client posts the messages; nil uses one that follows no redirect.
	Client *http.Client
	Now    func() time.Time

	mu sync.Mutex // one key is made
}

// Subscription is what the browser hands over: where to post, and its keys.
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256DH   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// checkPushAddress accepts only the push services of the common browsers. The
// address comes from a user, and the daemon posts to it from inside the home.
func checkPushAddress(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return ErrPushAddress
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com":
		return nil
	}
	if strings.HasSuffix(host, ".push.apple.com") || strings.HasSuffix(host, ".notify.windows.com") {
		return nil
	}
	return ErrPushAddress
}

func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	raw, err := b64.DecodeString(strings.TrimRight(s.P256DH, "="))
	if err != nil {
		return nil, nil, ErrPushKeys
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, ErrPushKeys
	}
	auth, err := b64.DecodeString(strings.TrimRight(s.Auth, "="))
	if err != nil || len(auth) != 16 {
		return nil, nil, ErrPushKeys
	}
	return pub, auth, nil
}

func (s Subscription) check() error {
	if err := checkPushAddress(s.Endpoint); err != nil {
		return err
	}
	_, _, err := s.keys()
	return err
}

// key returns the signing key and makes it the first time.
func (p *Push) key() (*ecdsa.PrivateKey, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	stored, err := p.Secrets.Get(PushKeyName)
	if errors.Is(err, secret.ErrNotFound) {
		fresh, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("alerts: make push key: %w", err)
		}
		raw, err := fresh.Bytes()
		if err != nil {
			return nil, fmt.Errorf("alerts: make push key: %w", err)
		}
		if err := p.Secrets.SetSystem(PushKeyName, b64.EncodeToString(raw)); err != nil {
			return nil, fmt.Errorf("alerts: store push key: %w", err)
		}
		return fresh, nil
	}
	if err != nil {
		return nil, fmt.Errorf("alerts: read push key: %w", err)
	}
	raw, err := b64.DecodeString(stored)
	if err != nil {
		return nil, errors.New("alerts: the stored push key is not valid")
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, errors.New("alerts: the stored push key is not valid")
	}
	return key, nil
}

// PublicKey is what a browser needs to subscribe.
func (p *Push) PublicKey() (string, error) {
	key, err := p.key()
	if err != nil {
		return "", err
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return "", fmt.Errorf("alerts: push key: %w", err)
	}
	return b64.EncodeToString(pub), nil
}

// authorization proves to the push service at endpoint that this Homestead,
// and not someone who learned the address, sends the message (RFC 8292).
func (p *Push) authorization(endpoint string) (string, error) {
	key, err := p.key()
	if err != nil {
		return "", err
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", ErrPushAddress
	}
	claims, err := json.Marshal(map[string]any{
		"aud": "https://" + u.Host, "exp": p.Now().Add(12 * time.Hour).Unix(), "sub": pushSubject})
	if err != nil {
		return "", err
	}
	signed := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", fmt.Errorf("alerts: sign push: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return "", fmt.Errorf("alerts: push key: %w", err)
	}
	return "vapid t=" + signed + "." + b64.EncodeToString(sig) + ", k=" + b64.EncodeToString(pub), nil
}

// sealPush encrypts text so that only the browser can read it, not its push
// service (RFC 8291, one aes128gcm record).
func sealPush(text []byte, to *ecdh.PublicKey, auth []byte, from *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(text) > pushRecord-pushOverhead {
		return nil, errors.New("alerts: the push message is too long")
	}
	shared, err := from.ECDH(to)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	sender := from.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(to.Bytes()) + string(sender)
	ikm, err := hkdf.Key(sha256.New, shared, auth, info, 32)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("alerts: seal push: %w", err)
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, pushRecord)
	out = append(out, byte(len(sender)))
	out = append(out, sender...)
	return gcm.Seal(out, nonce, append(append([]byte{}, text...), 2), nil), nil
}

// Send posts one message. The key pair and the salt are new each time.
func (p *Push) Send(ctx context.Context, sub Subscription, text []byte) error {
	if err := checkPushAddress(sub.Endpoint); err != nil {
		return err
	}
	to, auth, err := sub.keys()
	if err != nil {
		return err
	}
	from, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("alerts: seal push: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("alerts: seal push: %w", err)
	}
	body, err := sealPush(text, to, auth, from, salt)
	if err != nil {
		return err
	}
	authorization, err := p.authorization(sub.Endpoint)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrPushAddress
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(pushTTL.Seconds())))
	req.Header.Set("Urgency", "high")
	client := p.Client
	if client == nil {
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		// The full error has the address, which stays out of logs and audit.
		return errors.New("the push service did not answer")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return errPushGone
	case res.StatusCode < 200 || res.StatusCode > 299:
		return fmt.Errorf("the push service answered %d", res.StatusCode)
	}
	return nil
}
