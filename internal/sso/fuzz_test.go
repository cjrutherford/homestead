package sso

import (
	"crypto/ecdsa"
	"testing"
)

// FuzzParseJWKS feeds arbitrary bodies to the JWKS parser. It must never
// panic, and every EC key it accepts must lie on P-256.
func FuzzParseJWKS(f *testing.F) {
	f.Add([]byte(`{"keys":[]}`))
	f.Add([]byte(`{"keys":[{"kty":"EC","kid":"a","use":"sig","crv":"P-256","x":"AQ","y":"AQ"}]}`))
	f.Add([]byte(`{"keys":[{"kty":"RSA","kid":"r","alg":"RS256","n":"AQAB","e":"AQAB"}]}`))
	f.Add([]byte(`{"keys":[{"kty":"oct","kid":"o"},{"kty":"EC","crv":"P-384"}]}`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(t *testing.T, body []byte) {
		if len(body) > 1<<16 {
			t.Skip()
		}
		keys, err := parseJWKS(body)
		if err != nil {
			return
		}
		for kid, k := range keys {
			if k.pub == nil {
				t.Fatalf("key %q accepted with nil public key", kid)
			}
			if ec, ok := k.pub.(*ecdsa.PublicKey); ok {
				if _, err := ec.Bytes(); err != nil {
					t.Fatalf("key %q accepted off curve", kid)
				}
			}
		}
	})
}
