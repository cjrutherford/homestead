// Package imageref is the one parser for container image references
// (ADR-068): `[host[:port]/]repository[:tag][@sha256:digest]`. Catalog
// validation, update planning, update discovery and drift comparison all
// split image strings here, so none of them re-derives where the tag ends
// and the digest begins.
package imageref

import (
	"fmt"
	"regexp"
	"strings"
)

// Ref is a parsed image reference. Host is empty when the reference names
// no registry (Docker Hub is implied); it includes a port when given.
type Ref struct {
	Host       string
	Repository string
	Tag        string
	Digest     string // "sha256:<64 hex>" when pinned
}

var (
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	tagPattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

// ValidDigest reports whether s is a sha256 digest in full.
func ValidDigest(s string) bool { return digestPattern.MatchString(s) }

// Parse splits an image reference. An unparsable reference is an error;
// a missing tag or digest is not (callers decide whether they require
// one).
func Parse(s string) (Ref, error) {
	var r Ref
	if s == "" || strings.ContainsAny(s, " \t\n") {
		return r, fmt.Errorf("imageref: %q is not an image reference", s)
	}
	rest := s
	if at := strings.Index(rest, "@"); at >= 0 {
		r.Digest = rest[at+1:]
		rest = rest[:at]
		if !ValidDigest(r.Digest) {
			return Ref{}, fmt.Errorf("imageref: %q has a malformed digest (want sha256:<64 hex>)", s)
		}
	}
	// A colon after the last slash is a tag; one before it is a port.
	if colon := strings.LastIndex(rest, ":"); colon > strings.LastIndex(rest, "/") {
		r.Tag = rest[colon+1:]
		rest = rest[:colon]
		if !tagPattern.MatchString(r.Tag) {
			return Ref{}, fmt.Errorf("imageref: %q has an invalid tag", s)
		}
	}
	if slash := strings.Index(rest, "/"); slash >= 0 {
		first := rest[:slash]
		if strings.ContainsAny(first, ".:") || first == "localhost" {
			r.Host = first
			rest = rest[slash+1:]
		}
	}
	if rest == "" || strings.HasPrefix(rest, "/") || strings.HasSuffix(rest, "/") {
		return Ref{}, fmt.Errorf("imageref: %q has no repository", s)
	}
	r.Repository = rest
	return r, nil
}

// Name is the reference without tag or digest, as written.
func (r Ref) Name() string {
	if r.Host != "" {
		return r.Host + "/" + r.Repository
	}
	return r.Repository
}

// String renders the reference: name, then `:tag`, then `@digest`.
func (r Ref) String() string {
	out := r.Name()
	if r.Tag != "" {
		out += ":" + r.Tag
	}
	if r.Digest != "" {
		out += "@" + r.Digest
	}
	return out
}

// WithTag returns the reference with a new tag and no digest.
func (r Ref) WithTag(tag string) Ref {
	r.Tag, r.Digest = tag, ""
	return r
}

// WithDigest returns the reference pinned to digest.
func (r Ref) WithDigest(digest string) Ref {
	r.Digest = digest
	return r
}

// IsDockerHub reports whether the reference lives on Docker Hub.
func (r Ref) IsDockerHub() bool {
	switch r.Host {
	case "", "docker.io", "index.docker.io", "registry-1.docker.io":
		return true
	}
	return false
}

// Canonical is the registry-neutral comparison name: Docker Hub hosts and
// the implicit `library/` namespace are dropped, so `docker.io/library/x`,
// `library/x` and `x` compare equal.
func (r Ref) Canonical() string {
	if r.IsDockerHub() {
		return strings.TrimPrefix(r.Repository, "library/")
	}
	return r.Name()
}
