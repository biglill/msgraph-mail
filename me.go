package msgraph

import (
	"context"
	"errors"
	"strings"
)

// GetMe calls Graph /me and returns the signed-in mailbox's login address,
// preferring the routable `mail` and falling back to `userPrincipalName`.
// Requires the User.Read scope. The result is lowercased and trimmed so callers
// can use it as a stable, normalized identifier for the mailbox.
func (c *Client) GetMe(ctx context.Context) (string, error) {
	var body struct {
		Mail              string `json:"mail"`
		UserPrincipalName string `json:"userPrincipalName"`
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/me?$select=mail,userPrincipalName"
	if err := c.doJSON(ctx, "GET", u, &body); err != nil {
		return "", err
	}
	login := body.Mail
	if login == "" {
		login = body.UserPrincipalName
	}
	login = strings.ToLower(strings.TrimSpace(login))
	if login == "" {
		return "", errors.New("graph /me returned no mail or userPrincipalName")
	}
	return login, nil
}
