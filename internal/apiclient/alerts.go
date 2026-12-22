package apiclient

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// AlertChoice is one app or monitor and whether its alerts are on.
type AlertChoice struct {
	Subject string `json:"subject"`
	Title   string `json:"title"`
	On      bool   `json:"on"`
}

// AlertEvent is one alert: up, down or unreachable.
type AlertEvent struct {
	Subject string    `json:"subject"`
	Title   string    `json:"title"`
	State   string    `json:"state"`
	At      time.Time `json:"at"`
}

// AlertsView is what one person can choose, and their recent alerts (S568).
type AlertsView struct {
	Monitoring bool          `json:"monitoring"`
	Choices    []AlertChoice `json:"choices"`
	Recent     []AlertEvent  `json:"recent"`
	Devices    []AlertDevice `json:"devices"`
}

// AlertDevice is one browser, email address or ntfy account that gets the
// alerts (S569, S571, S572).
type AlertDevice struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	FailedAt  *time.Time `json:"failed_at"`
}

// AlertTest is what happened to a test message on one device.
type AlertTest struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

func alertsPath(person int64) string {
	if person == 0 {
		return "/api/v1/me/alerts"
	}
	return peoplePath(person, "/alerts")
}

// Alerts reads a person's alert choices; person 0 is the signed-in user.
func (c *Client) Alerts(ctx context.Context, person int64) (AlertsView, error) {
	var out AlertsView
	if err := c.get(ctx, alertsPath(person), &out); err != nil {
		return AlertsView{}, err
	}
	return out, nil
}

// SetAlert turns one subject's alerts on or off.
func (c *Client) SetAlert(ctx context.Context, person int64, subject string, on bool) (AlertsView, error) {
	var out AlertsView
	if err := c.putJSON(ctx, alertsPath(person), map[string]any{"subject": subject, "on": on}, &out); err != nil {
		return AlertsView{}, err
	}
	return out, nil
}

// RemoveAlertDevice stops alerts to one of your browsers, or by email.
func (c *Client) RemoveAlertDevice(ctx context.Context, id int64) (AlertsView, error) {
	var out AlertsView
	if err := c.sendJSON(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/me/alerts/devices/%d", id), struct{}{}, &out); err != nil {
		return AlertsView{}, err
	}
	return out, nil
}

// TestAlerts sends a test message to each of your browsers and by email.
func (c *Client) TestAlerts(ctx context.Context) ([]AlertTest, error) {
	var out struct {
		Results []AlertTest `json:"results"`
	}
	if err := c.postJSON(ctx, "/api/v1/me/alerts/test", struct{}{}, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}
