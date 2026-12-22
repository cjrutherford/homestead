package apiclient

import (
	"context"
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
