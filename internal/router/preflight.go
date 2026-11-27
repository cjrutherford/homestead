package router

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Preflight check statuses.
const (
	PreflightOK      = "ok"
	PreflightMissing = "missing"
	PreflightUnknown = "unknown"
)

// PreflightCheck is one capability of the Cloudflare token. Permission is
// the exact Cloudflare permission name to add when the check is missing.
type PreflightCheck struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Permission string `json:"permission,omitempty"`
	Optional   bool   `json:"optional,omitempty"`
	Detail     string `json:"detail"`
}

// Preflight is the token's capability report (S518). TokenType is "user",
// "account", or empty when Cloudflare would not say.
type Preflight struct {
	TokenType string           `json:"token_type"`
	Zone      string           `json:"zone,omitempty"`
	Checks    []PreflightCheck `json:"checks"`

	AccountID string `json:"-"`
	ZoneID    string `json:"-"`
}

// Blocking returns the required checks that are missing: the tunnel
// cannot be planned until they are fixed. Unknown never blocks.
func (p Preflight) Blocking() []PreflightCheck {
	out := []PreflightCheck{}
	for _, c := range p.Checks {
		if c.Status == PreflightMissing && !c.Optional {
			out = append(out, c)
		}
	}
	return out
}

// Warnings returns one sentence per missing check, required or optional.
func (p Preflight) Warnings() []string {
	out := []string{}
	for _, c := range p.Checks {
		if c.Status == PreflightMissing {
			out = append(out, fmt.Sprintf("Cloudflare token: %s. Add %s.", c.Detail, c.Permission))
		}
	}
	return out
}

func permissionRefused(err error) bool {
	var refusal *TunnelError
	return errors.As(err, &refusal) && refusal.IsPermission()
}

// verifyToken calls one tokens/verify endpoint: nil when active.
func (c *TunnelClient) verifyToken(ctx context.Context, token, path string) error {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.call(ctx, token, http.MethodGet, path, nil, &out); err != nil {
		return err
	}
	if out.Status != "active" {
		return fmt.Errorf("router: token status %q", out.Status)
	}
	return nil
}

// TokenPreflight checks the Cloudflare token against what a tunnel needs,
// with cheap reads only. hostname is any name in the zone (the domain).
// It never returns an error: a failed read is reported as a check.
func (c *TunnelClient) TokenPreflight(ctx context.Context, token, hostname string) Preflight {
	out := Preflight{Checks: []PreflightCheck{}}
	add := func(check PreflightCheck) { out.Checks = append(out.Checks, check) }

	userErr := c.verifyToken(ctx, token, "/user/tokens/verify")
	if userErr == nil {
		out.TokenType = "user"
	}

	zone, zoneErr := c.ZoneFor(ctx, token, hostname)
	zoneCheck := PreflightCheck{Name: "zone", Permission: "Zone → Zone → Read"}
	switch {
	case zoneErr == nil:
		zoneCheck.Status, zoneCheck.Detail = PreflightOK, "zone "+zone.Name+" found"
		out.Zone, out.ZoneID, out.AccountID = zone.Name, zone.ID, zone.AccountID
	case errors.Is(zoneErr, ErrNoZone):
		zoneCheck.Status = PreflightMissing
		zoneCheck.Detail = "no zone containing " + hostname + " is visible to the token (add the domain to Cloudflare, or include the zone in the token's zone resources)"
	case permissionRefused(zoneErr):
		zoneCheck.Status, zoneCheck.Detail = PreflightMissing, "the zone lookup was refused (Cloudflare: Authentication error)"
	default:
		zoneCheck.Status, zoneCheck.Detail = PreflightUnknown, "the zone lookup did not complete: "+zoneErr.Error()
	}

	// An account-owned token fails the user endpoint; its own verify
	// endpoint needs the account id the zone lookup found.
	tokenCheck := PreflightCheck{Name: "token", Permission: "a valid, unexpired API token"}
	switch {
	case userErr == nil:
		tokenCheck.Status, tokenCheck.Detail = PreflightOK, "user token, active"
	case out.AccountID != "" && validateAccountID(out.AccountID) == nil:
		if err := c.verifyToken(ctx, token, "/accounts/"+out.AccountID+"/tokens/verify"); err == nil {
			out.TokenType = "account"
			tokenCheck.Status, tokenCheck.Detail = PreflightOK, "account token, active"
		} else {
			// The token already read the zone, so it works; only its
			// verification is unavailable.
			tokenCheck.Status, tokenCheck.Detail = PreflightUnknown, "the token works but Cloudflare would not verify it as a user or account token"
		}
	case permissionRefused(userErr) && zoneCheck.Status == PreflightMissing:
		tokenCheck.Status, tokenCheck.Detail = PreflightMissing, "Cloudflare rejected the token: check it was copied whole, has not expired, and is not revoked"
	default:
		tokenCheck.Status, tokenCheck.Detail = PreflightUnknown, "the token could not be verified yet"
	}
	add(tokenCheck)
	add(zoneCheck)

	dns := PreflightCheck{Name: "dns", Permission: "Zone → DNS → Edit", Status: PreflightUnknown, Detail: "needs the zone first"}
	ssl := PreflightCheck{Name: "ssl", Permission: "Zone → SSL and Certificates → Read", Optional: true, Status: PreflightUnknown, Detail: "needs the zone first"}
	tun := PreflightCheck{Name: "tunnel", Permission: "Account → Cloudflare Tunnel → Edit", Status: PreflightUnknown, Detail: "needs the account first"}
	if out.ZoneID != "" && validateZoneID(out.ZoneID) == nil {
		var records []map[string]any
		err := c.call(ctx, token, http.MethodGet, "/zones/"+out.ZoneID+"/dns_records?per_page=1", nil, &records)
		switch {
		case err == nil:
			dns.Status, dns.Detail = PreflightOK, "DNS records can be read; Edit is confirmed when the tunnel is applied"
		case permissionRefused(err):
			dns.Status, dns.Detail = PreflightMissing, "DNS records cannot be read with this token"
		default:
			dns.Detail = "the DNS read did not complete: " + err.Error()
		}
		var packs []map[string]any
		err = c.call(ctx, token, http.MethodGet, "/zones/"+out.ZoneID+"/ssl/certificate_packs?per_page=1", nil, &packs)
		switch {
		case err == nil:
			ssl.Status, ssl.Detail = PreflightOK, "certificate coverage can be read"
		case permissionRefused(err):
			ssl.Status = PreflightMissing
			ssl.Detail = "certificate coverage cannot be read, so the plan cannot say whether public names have a certificate (not required)"
		default:
			ssl.Detail = "the certificate read did not complete: " + err.Error()
		}
	}
	if out.AccountID != "" && validateAccountID(out.AccountID) == nil {
		var tunnels []map[string]any
		err := c.call(ctx, token, http.MethodGet, "/accounts/"+out.AccountID+"/cfd_tunnel?per_page=1&is_deleted=false", nil, &tunnels)
		switch {
		case err == nil:
			tun.Status, tun.Detail = PreflightOK, "tunnels can be listed; Edit is confirmed when the tunnel is created"
		case permissionRefused(err):
			tun.Status = PreflightMissing
			tun.Detail = "tunnels cannot be listed: the permission is missing, or the token is not scoped to this account"
		default:
			tun.Detail = "the tunnel read did not complete: " + err.Error()
		}
	}
	add(dns)
	add(tun)
	add(ssl)
	return out
}
