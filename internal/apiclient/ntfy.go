package apiclient

import "context"

// Ntfy is where phones reach the ntfy app, and whether iPhones get a signal.
type Ntfy struct {
	Ready   bool   `json:"ready"`
	Address string `json:"address"`
	Public  bool   `json:"public"`
	IPhone  bool   `json:"iphone"`
}

// NtfyLogin is what to enter in the ntfy app; it is given once.
type NtfyLogin struct {
	Server   string `json:"server"`
	Username string `json:"username"`
	Password string `json:"password"`
	Topic    string `json:"topic"`
}

// Ntfy reads the ntfy settings (S572).
func (c *Client) Ntfy(ctx context.Context) (Ntfy, error) {
	var out Ntfy
	if err := c.get(ctx, "/api/v1/ntfy", &out); err != nil {
		return Ntfy{}, err
	}
	return out, nil
}

// SetNtfyIPhone turns the signal for iPhones on or off.
func (c *Client) SetNtfyIPhone(ctx context.Context, on bool) (Ntfy, error) {
	var out Ntfy
	if err := c.putJSON(ctx, "/api/v1/ntfy", map[string]bool{"iphone": on}, &out); err != nil {
		return Ntfy{}, err
	}
	return out, nil
}

// AddAlertNtfy turns alerts through ntfy on for the signed-in user. Again
// makes a new password.
func (c *Client) AddAlertNtfy(ctx context.Context) (NtfyLogin, error) {
	var out struct {
		Login NtfyLogin `json:"login"`
	}
	if err := c.postJSON(ctx, "/api/v1/me/alerts/ntfy", struct{}{}, &out); err != nil {
		return NtfyLogin{}, err
	}
	return out.Login, nil
}
