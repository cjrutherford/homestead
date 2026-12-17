package imageref

import "testing"

const d = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParse(t *testing.T) {
	cases := []struct {
		in                      string
		host, repo, tag, digest string
		canonical               string
	}{
		{"nginx", "", "nginx", "", "", "nginx"},
		{"nginx:1.27", "", "nginx", "1.27", "", "nginx"},
		{"linuxserver/jellyfin:10.9.1", "", "linuxserver/jellyfin", "10.9.1", "", "linuxserver/jellyfin"},
		{"ghcr.io/immich-app/immich-server:v1.119.0", "ghcr.io", "immich-app/immich-server", "v1.119.0", "", "ghcr.io/immich-app/immich-server"},
		{"registry.local:5000/team/app", "registry.local:5000", "team/app", "", "", "registry.local:5000/team/app"},
		{"registry.local:5000/team/app:2.0", "registry.local:5000", "team/app", "2.0", "", "registry.local:5000/team/app"},
		{"localhost/app:1", "localhost", "app", "1", "", "localhost/app"},
		{"docker.io/library/redis:7", "docker.io", "library/redis", "7", "", "redis"},
		{"redis:7@" + d, "", "redis", "7", d, "redis"},
		{"quay.io/x/y@" + d, "quay.io", "x/y", "", d, "quay.io/x/y"},
		{"registry.local:5000/a/b:3@" + d, "registry.local:5000", "a/b", "3", d, "registry.local:5000/a/b"},
	}
	for _, c := range cases {
		r, err := Parse(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if r.Host != c.host || r.Repository != c.repo || r.Tag != c.tag || r.Digest != c.digest {
			t.Errorf("%s: got %+v", c.in, r)
		}
		if r.Canonical() != c.canonical {
			t.Errorf("%s: canonical %q want %q", c.in, r.Canonical(), c.canonical)
		}
		if r.String() != c.in {
			t.Errorf("%s: round trip %q", c.in, r.String())
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, in := range []string{"", "a b", "x@sha256:abc", "x:", "x:-bad", "ghcr.io/", "@" + d} {
		if _, err := Parse(in); err == nil {
			t.Errorf("%q should be refused", in)
		}
	}
}

func TestWith(t *testing.T) {
	r, _ := Parse("redis:7@" + d)
	if got := r.WithTag("8").String(); got != "redis:8" {
		t.Fatal(got)
	}
	if got := r.WithTag("8").WithDigest(d).String(); got != "redis:8@"+d {
		t.Fatal(got)
	}
}
