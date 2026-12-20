package apiclient

import (
	"context"
	"net/url"
)

// ServiceUpdate is one service's version move in review.
type ServiceUpdate struct {
	Service string `json:"Service"`
	Current string `json:"Current"`
	Target  string `json:"Target"`
	Source  string `json:"Source"`
	// Digest is the sha256 digest Target is pinned to (ADR-068).
	Digest string `json:"Digest,omitempty"`
}

// UpdatePlan is the reviewable change set for one package.
type UpdatePlan struct {
	Package    string              `json:"Package"`
	Services   []ServiceUpdate     `json:"Services"`
	Backup     bool                `json:"Backup"`
	BackupWhy  string              `json:"BackupWhy"`
	Affected   []string            `json:"Affected"`
	Warnings   []string            `json:"Warnings"`
	Provenance []ServiceProvenance `json:"Provenance"`
	// DatabaseUpgrades are database major upgrades by dump and restore
	// (ADR-070).
	DatabaseUpgrades []DatabaseUpgrade `json:"DatabaseUpgrades"`
	// DatabaseMajor is true when the plan was made with the owner's opt-in
	// to registry database majors (S562).
	DatabaseMajor bool `json:"DatabaseMajor"`
	// DatabaseMajorsAvailable are registry database majors the owner may
	// opt into.
	DatabaseMajorsAvailable []DatabaseMajorOffer `json:"DatabaseMajorsAvailable"`
}

// DatabaseMajorOffer is a registry database major the owner may opt into.
type DatabaseMajorOffer struct {
	Service string `json:"Service"`
	Current string `json:"Current"`
	Offered string `json:"Offered"`
}

// DatabaseUpgrade is one database service moving to another major version.
type DatabaseUpgrade struct {
	Service     string   `json:"Service"`
	Engine      string   `json:"Engine"`
	FromMajor   int      `json:"FromMajor"`
	ToMajor     int      `json:"ToMajor"`
	DataTarget  string   `json:"DataTarget"`
	DataDir     string   `json:"DataDir"`
	DataBytes   int64    `json:"DataBytes"`
	NeededBytes int64    `json:"NeededBytes"`
	Dependents  []string `json:"Dependents"`
}

// ServiceProvenance records where one service's update discovery came
// from and whether the registry answered (S343).
type ServiceProvenance struct {
	Service    string `json:"Service"`
	Registry   string `json:"Registry"`
	Repository string `json:"Repository"`
	Discovered bool   `json:"Discovered"`
	Local      bool   `json:"Local"`
	Reason     string `json:"Reason"`
}

// CraftUpdate is the build state of one craft move in an update plan.
type CraftUpdate struct {
	Service string        `json:"service"`
	App     string        `json:"app"`
	Version string        `json:"version"`
	Tag     string        `json:"tag"`
	Built   bool          `json:"built"`
	Verdict *CraftVerdict `json:"verdict,omitempty"`
}

// PackageUpdate is one review row: the plan plus whether anything runs.
type PackageUpdate struct {
	Package   string     `json:"package"`
	Installed bool       `json:"installed"`
	Plan      UpdatePlan `json:"plan"`
	// Craft is the build status of any locally built craft image the
	// plan moves (S279).
	Craft []CraftUpdate `json:"craft,omitempty"`
	// Refused is why no plan was made: a proposed tag could not be
	// pinned to a registry digest (ADR-068).
	Refused string `json:"refused,omitempty"`
}

// UpdatesList returns per-package review rows (S243): drift plans
// against running containers with registry maxima.
func (c *Client) UpdatesList(ctx context.Context) ([]PackageUpdate, error) {
	return c.UpdatesListMajor(ctx, "")
}

// UpdatesListMajor is UpdatesList with the database-major opt-in for one
// package (S562); an empty package plans every package in-major.
func (c *Client) UpdatesListMajor(ctx context.Context, databaseMajorFor string) ([]PackageUpdate, error) {
	var out []PackageUpdate
	path := "/api/v1/updates"
	if databaseMajorFor != "" {
		path += "?database_major=" + url.QueryEscape(databaseMajorFor)
	}
	if err := c.get(ctx, path, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []PackageUpdate{}
	}
	return out, nil
}

// ApplyUpdate starts an approved update, returning the operation id
// for progress streams. Backup-gated plans refuse without backup
// requested; current packages report id zero with a detail string.
// targets maps each service to the digest-pinned image the owner
// reviewed; the daemon refuses when the fresh plan differs (ADR-068).
func (c *Client) ApplyUpdate(ctx context.Context, name string, backup bool, dbPassword string, targets map[string]string) (int64, string, error) {
	return c.ApplyUpdateCraft(ctx, name, backup, dbPassword, targets, nil)
}

// CraftApply carries the optional inputs of an update that rebuilds a
// locally built craft image (S279): a manifest and signature other than
// the shipped ones, an owner-supplied artifact (offline use), and the
// audited counter override.
type CraftApply struct {
	Manifest   string `json:"manifest,omitempty"`
	Signature  string `json:"signature,omitempty"`
	Artifact   string `json:"artifact,omitempty"`
	AllowOlder bool   `json:"allow_older,omitempty"`
}

// ApplyUpdateCraft is ApplyUpdate with craft inputs (nil for none).
func (c *Client) ApplyUpdateCraft(ctx context.Context, name string, backup bool, dbPassword string, targets map[string]string, craft *CraftApply) (int64, string, error) {
	return c.ApplyUpdateMajor(ctx, name, backup, dbPassword, targets, craft, false)
}

// ApplyUpdateMajor is ApplyUpdateCraft with the database-major opt-in
// (S562); it must match the opt-in the reviewed targets came from.
func (c *Client) ApplyUpdateMajor(ctx context.Context, name string, backup bool, dbPassword string, targets map[string]string, craft *CraftApply, databaseMajor bool) (int64, string, error) {
	var out struct {
		ID     int64  `json:"id"`
		Detail string `json:"detail"`
	}
	body := map[string]any{"backup": backup, "db_password": dbPassword, "targets": targets}
	if craft != nil {
		body["craft"] = craft
	}
	if databaseMajor {
		body["database_major"] = true
	}
	if err := c.postJSON(ctx, "/api/v1/updates/"+name+"/apply", body, &out); err != nil {
		return 0, "", err
	}
	return out.ID, out.Detail, nil
}
