package docker

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

// FuzzHostnameValidate: never panics; an accepted hostname is lowercase,
// has no wildcard, no empty label and is at most 253 bytes.
func FuzzHostnameValidate(f *testing.F) {
	for _, s := range []string{"jellyfin.example.com", "homestead.local", "server", "*.example.com", "Foo.com", "a..b", ".a", "a-.b", "xn--bcher-kva.example", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1<<12 {
			t.Skip()
		}
		if Hostname(s).Validate() != nil {
			return
		}
		if s != strings.ToLower(s) || strings.Contains(s, "*") || strings.Contains(s, "..") ||
			strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || len(s) == 0 || len(s) > 253 {
			t.Fatalf("accepted bad hostname %q", s)
		}
	})
}

// FuzzValidateCertPair: arbitrary PEM never panics.
func FuzzValidateCertPair(f *testing.F) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		f.Fatal(err)
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"app.example.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &k.PublicKey, k)
	if err != nil {
		f.Fatal(err)
	}
	kd, _ := x509.MarshalECPrivateKey(k)
	f.Add("app.example.com", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}))
	f.Add("app.example.com", []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"), []byte("-----BEGIN EC PRIVATE KEY-----\nAAAA\n-----END EC PRIVATE KEY-----\n"))
	f.Add("", []byte{}, []byte{})
	f.Fuzz(func(t *testing.T, name string, chainPEM, keyPEM []byte) {
		if len(chainPEM)+len(keyPEM) > 1<<16 {
			t.Skip()
		}
		leaf, err := ValidateCertPair([]string{name}, chainPEM, keyPEM)
		if err == nil && leaf == nil {
			t.Fatal("nil leaf without error")
		}
	})
}
