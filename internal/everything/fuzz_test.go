package everything

import (
	"crypto/ecdsa"
	"testing"
)

// FuzzParseJWK feeds arbitrary JWK fields to parseJWK. It must never
// panic, accepted keys must be non-nil, and accepted EC keys on-curve.
func FuzzParseJWK(f *testing.F) {
	f.Add("EC", "P-256", "AQ", "AQ", "", "")
	f.Add("RSA", "", "", "", "AQAB", "AQAB")
	f.Add("EC", "P-384", "", "", "", "")
	f.Add("oct", "", "", "", "", "")
	f.Fuzz(func(t *testing.T, kty, crv, x, y, n, e string) {
		if len(kty)+len(crv)+len(x)+len(y)+len(n)+len(e) > 1<<16 {
			t.Skip()
		}
		pub, err := parseJWK(jwk{Kty: kty, Crv: crv, X: x, Y: y, N: n, E: e})
		if err != nil {
			return
		}
		if pub == nil {
			t.Fatal("accepted a nil key")
		}
		if ec, ok := pub.(*ecdsa.PublicKey); ok {
			if _, err := ec.Bytes(); err != nil {
				t.Fatal("accepted EC key is off curve")
			}
		}
	})
}
