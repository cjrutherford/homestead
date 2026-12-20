package router

import (
	"strings"
	"testing"
)

func toLowerTrim(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// FuzzParseConnectorConfig: never panics; accepted hostnames come back
// lowercase and trimmed.
func FuzzParseConnectorConfig(f *testing.F) {
	f.Add([]byte("tunnel: abc\ningress:\n  - hostname: App.Example.com\n    service: http://localhost:80\n  - service: http_status:404\n"))
	f.Add([]byte("ingress: [1,2"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			t.Skip()
		}
		cfg, err := ParseConnectorConfig(data)
		if err != nil {
			return
		}
		for _, in := range cfg.Ingress {
			if in.Hostname != toLowerTrim(in.Hostname) {
				t.Fatalf("hostname %q not normalised", in.Hostname)
			}
		}
	})
}
