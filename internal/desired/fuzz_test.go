package desired

import "testing"

// FuzzParseExport: never panics; an accepted export has a positive version.
func FuzzParseExport(f *testing.F) {
	f.Add([]byte("version: 1\nhomestead: 0.0.9\nstore_schema: 3\ndesired_version: 1\nsettings:\n  domain: example.com\nsecrets:\n  - dns_api_token\n"))
	f.Add([]byte(`{"version":1,"settings":{"a":1}}`))
	f.Add([]byte("version: 99\n"))
	f.Add([]byte("unknown: field\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			t.Skip()
		}
		first, err := ParseExport(data)
		if err != nil {
			return
		}
		if first.Version <= 0 {
			t.Fatalf("accepted export with version %d", first.Version)
		}
	})
}
