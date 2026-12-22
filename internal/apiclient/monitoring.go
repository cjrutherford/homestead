package apiclient

import (
	"context"
	"time"
)

// Monitor is one Uptime Kuma monitor's last known state (S567).
type Monitor struct {
	Ref     string    `json:"ref"`
	Name    string    `json:"name"`
	Type    string    `json:"type"`
	Managed bool      `json:"managed"`
	Status  string    `json:"status"`
	Message string    `json:"message"`
	Since   time.Time `json:"since"`
}

// MonitorAction is one change to a monitor Homestead keeps.
type MonitorAction struct {
	Op   string `json:"op"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Done bool   `json:"done,omitempty"`
}

// MonitorTarget is one monitor Homestead wants in Uptime Kuma.
type MonitorTarget struct {
	Key    string   `json:"key"`
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	URL    string   `json:"url,omitempty"`
	Host   string   `json:"host,omitempty"`
	Accept []string `json:"accept,omitempty"`
}

// MonitoringStatus is the switch, the last run and every monitor.
type MonitoringStatus struct {
	Enabled     bool            `json:"enabled"`
	Installed   bool            `json:"installed"`
	KumaVersion string          `json:"kuma_version"`
	Verified    bool            `json:"verified"`
	Pending     []MonitorAction `json:"pending"`
	SyncedAt    *time.Time      `json:"synced_at"`
	Error       string          `json:"error,omitempty"`
	Monitors    []Monitor       `json:"monitors"`
}

// MonitoringPlan is what turning monitoring on or off changes.
type MonitoringPlan struct {
	Enabled  bool            `json:"enabled"`
	Changes  []string        `json:"changes"`
	Actions  []MonitorAction `json:"actions"`
	Monitors []MonitorTarget `json:"monitors"`
	Warnings []string        `json:"warnings"`
	Blockers []string        `json:"blockers"`
	Digest   string          `json:"digest"`
}

// Monitoring reads the monitoring switch and every monitor's state.
func (c *Client) Monitoring(ctx context.Context) (MonitoringStatus, error) {
	var out MonitoringStatus
	if err := c.get(ctx, "/api/v1/monitoring", &out); err != nil {
		return MonitoringStatus{}, err
	}
	return out, nil
}

// MonitoringPlan previews turning monitoring on or off; it changes nothing.
func (c *Client) MonitoringPlan(ctx context.Context, enabled bool) (MonitoringPlan, error) {
	var out MonitoringPlan
	if err := c.postJSON(ctx, "/api/v1/monitoring/plan", map[string]any{"enabled": enabled}, &out); err != nil {
		return MonitoringPlan{}, err
	}
	return out, nil
}

// MonitoringApply approves a reviewed plan by its digest.
func (c *Client) MonitoringApply(ctx context.Context, enabled bool, digest string) (MonitoringStatus, error) {
	var out MonitoringStatus
	body := map[string]any{"enabled": enabled, "digest": digest}
	if err := c.postJSON(ctx, "/api/v1/monitoring/apply", body, &out); err != nil {
		return MonitoringStatus{}, err
	}
	return out, nil
}
