package apiclient

import (
	"context"
	"net/http"
)

// MailServer is the owner's mail server for alerts, without its password.
type MailServer struct {
	Configured bool   `json:"configured"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Security   string `json:"security"`
	Username   string `json:"username"`
	From       string `json:"from"`
}

// MailServer reads the mail server (S571).
func (c *Client) MailServer(ctx context.Context) (MailServer, error) {
	var out MailServer
	if err := c.get(ctx, "/api/v1/mail", &out); err != nil {
		return MailServer{}, err
	}
	return out, nil
}

// SetMailServer signs in to the server and saves it. An empty password keeps
// the stored one for the same account.
func (c *Client) SetMailServer(ctx context.Context, m MailServer, password string) (MailServer, error) {
	var out MailServer
	body := map[string]any{"host": m.Host, "port": m.Port, "security": m.Security, "username": m.Username, "from": m.From, "password": password}
	if err := c.putJSON(ctx, "/api/v1/mail", body, &out); err != nil {
		return MailServer{}, err
	}
	return out, nil
}

// RemoveMailServer forgets the server and turns email off for everyone.
func (c *Client) RemoveMailServer(ctx context.Context) (MailServer, error) {
	var out MailServer
	if err := c.sendJSON(ctx, http.MethodDelete, "/api/v1/mail", struct{}{}, &out); err != nil {
		return MailServer{}, err
	}
	return out, nil
}

// AddAlertEmail turns alerts by email on for the signed-in user. Only the
// owner names an address.
func (c *Client) AddAlertEmail(ctx context.Context, address string) (AlertsView, error) {
	var out AlertsView
	if err := c.postJSON(ctx, "/api/v1/me/alerts/email", map[string]string{"address": address}, &out); err != nil {
		return AlertsView{}, err
	}
	return out, nil
}
