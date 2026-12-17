package update

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"homestead/internal/imageref"
)

// DigestResolver resolves the registry digest an image tag points at
// (ADR-068). The update plan uses it at plan time; tests substitute a
// fake so nothing touches the network.
type DigestResolver interface {
	// ResolveDigest returns "sha256:<64 hex>" for a `repository:tag`
	// reference. The reference's own digest, if any, is ignored: the tag
	// is what is being asked about.
	ResolveDigest(image string) (string, error)
}

// manifestAccept covers OCI index, Docker manifest list and the
// single-platform forms: the index digest is what a multi-arch pull
// resolves, so it is preferred whenever the tag is an index.
const manifestAccept = "application/vnd.oci.image.index.v1+json, " +
	"application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, " +
	"application/vnd.docker.distribution.manifest.v2+json"

// RegistryResolver resolves tag digests through the registry v2 API with
// anonymous bearer tokens: HEAD the manifest, read Docker-Content-Digest.
// It serves Docker Hub, ghcr.io, lscr.io, quay.io and any registry that
// follows the token challenge. The zero value uses production endpoints.
type RegistryResolver struct {
	HTTP *http.Client
	// Endpoint maps a registry host to its API base URL. Nil uses
	// https://<host>, with Docker Hub mapped to registry-1.docker.io.
	// Tests point it at a local double.
	Endpoint func(host string) string
}

func (r RegistryResolver) client() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: httpTimeout}
}

func (r RegistryResolver) base(host string) string {
	if r.Endpoint != nil {
		return strings.TrimSuffix(r.Endpoint(host), "/")
	}
	return "https://" + host
}

// ResolveDigest implements DigestResolver.
func (r RegistryResolver) ResolveDigest(image string) (string, error) {
	ref, err := imageref.Parse(image)
	if err != nil {
		return "", err
	}
	if ref.Tag == "" {
		return "", fmt.Errorf("update: %q has no tag to resolve", image)
	}
	host, repo := ref.Host, ref.Repository
	if ref.IsDockerHub() {
		host = "registry-1.docker.io"
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	target := r.base(host) + "/v2/" + repo + "/manifests/" + ref.Tag
	token := ""
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequest(http.MethodHead, target, nil)
		if err != nil {
			return "", fmt.Errorf("update: digest request: %w", err)
		}
		req.Header.Set("Accept", manifestAccept)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := r.client().Do(req)
		if err != nil {
			return "", fmt.Errorf("update: resolve %s: %w", image, err)
		}
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusUnauthorized && attempt == 0:
			token, err = r.token(resp.Header.Get("Www-Authenticate"), repo)
			if err != nil {
				return "", fmt.Errorf("update: resolve %s: %w", image, err)
			}
			continue
		case resp.StatusCode == http.StatusNotFound:
			return "", fmt.Errorf("update: resolve %s: the registry has no such tag", image)
		case resp.StatusCode == http.StatusTooManyRequests:
			return "", fmt.Errorf("update: resolve %s: registry rate limited", image)
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return "", fmt.Errorf("update: resolve %s: registry status %s", image, resp.Status)
		}
		digest := resp.Header.Get("Docker-Content-Digest")
		if !imageref.ValidDigest(digest) {
			return "", fmt.Errorf("update: resolve %s: the registry returned no usable digest", image)
		}
		return digest, nil
	}
	return "", fmt.Errorf("update: resolve %s: the registry refused an anonymous pull", image)
}

// token follows a `Bearer realm=...,service=...,scope=...` challenge for
// an anonymous pull token.
func (r RegistryResolver) token(challenge, repo string) (string, error) {
	scheme, params, ok := strings.Cut(challenge, " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return "", fmt.Errorf("the registry refused an anonymous pull")
	}
	values := map[string]string{}
	for _, part := range strings.Split(params, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			values[key] = strings.Trim(value, `"`)
		}
	}
	realm := values["realm"]
	if realm == "" {
		return "", fmt.Errorf("the registry sent no token realm")
	}
	query := url.Values{}
	if values["service"] != "" {
		query.Set("service", values["service"])
	}
	scope := values["scope"]
	if scope == "" {
		scope = "repository:" + repo + ":pull"
	}
	query.Set("scope", scope)
	req, err := http.NewRequest(http.MethodGet, realm+"?"+query.Encode(), nil)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token request: status %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("token read: %w", err)
	}
	var out struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("token decode: %w", err)
	}
	if out.Token == "" {
		out.Token = out.AccessToken
	}
	if out.Token == "" {
		return "", fmt.Errorf("the registry returned no pull token")
	}
	return out.Token, nil
}
