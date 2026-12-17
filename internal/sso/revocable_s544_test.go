package sso

import (
	"encoding/json"
	"testing"
)

// S544: a row's owner may be a bare pk or a nested object; any other shape
// leaves it unknown, and unknown owners are never revoked.
func TestRevocableUserShapes(t *testing.T) {
	cases := []struct {
		in    string
		pk    int
		known bool
	}{
		{`{"uuid":"a","user":7}`, 7, true},
		{`{"pk":1,"user":{"pk":7,"username":"x"}}`, 7, true},
		{`{"uuid":"a"}`, 0, false},
		{`{"uuid":"a","user":null}`, 0, false},
		{`{"uuid":"a","user":"seven"}`, 0, false},
		{`{"uuid":"a","user":{"username":"x"}}`, 0, false},
	}
	for _, c := range cases {
		var r remoteRevocable
		if err := json.Unmarshal([]byte(c.in), &r); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if r.User.Known != c.known || r.User.PK != c.pk {
			t.Errorf("%s: got %+v, want pk %d known %v", c.in, r.User, c.pk, c.known)
		}
	}
}
