package msgraph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// SubscriptionCreate describes a Graph change-notification subscription to
// create. Zero-valued optional fields fall back to sensible defaults.
type SubscriptionCreate struct {
	NotificationURL string
	ClientState     string
	// Defaults: Resource=/me/messages, ChangeType=created, lifetime ~= 3 days.
	Resource   string
	ChangeType string
	Expiration time.Time
}

// Subscription is a created or renewed Graph change-notification subscription.
type Subscription struct {
	ID         string
	Expiration time.Time
}

// CreateSubscription registers a Graph change-notification subscription.
func (c *Client) CreateSubscription(ctx context.Context, p SubscriptionCreate) (Subscription, error) {
	if p.Resource == "" {
		p.Resource = "/me/messages"
	}
	if p.ChangeType == "" {
		p.ChangeType = "created"
	}
	if p.Expiration.IsZero() {
		p.Expiration = time.Now().Add(70 * time.Hour) // < 4230 min cap
	}
	body := map[string]any{
		"changeType":         p.ChangeType,
		"notificationUrl":    p.NotificationURL,
		"resource":           p.Resource,
		"expirationDateTime": p.Expiration.UTC().Format(time.RFC3339),
		"clientState":        p.ClientState,
	}
	b, _ := json.Marshal(body)

	req, err := c.newAuthRequest(ctx, "POST",
		strings.TrimRight(c.BaseURL, "/")+"/subscriptions", bytes.NewReader(b))
	if err != nil {
		return Subscription{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Subscription{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return Subscription{}, decodeAPIError(resp)
	}
	var raw struct {
		ID                 string    `json:"id"`
		ExpirationDateTime time.Time `json:"expirationDateTime"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return Subscription{}, err
	}
	return Subscription{ID: raw.ID, Expiration: raw.ExpirationDateTime}, nil
}

// RenewSubscription extends an existing subscription's lifetime and returns the
// new expiration.
func (c *Client) RenewSubscription(ctx context.Context, id string) (time.Time, error) {
	body := map[string]any{
		"expirationDateTime": time.Now().Add(70 * time.Hour).UTC().Format(time.RFC3339),
	}
	b, _ := json.Marshal(body)
	req, err := c.newAuthRequest(ctx, "PATCH",
		strings.TrimRight(c.BaseURL, "/")+"/subscriptions/"+id, bytes.NewReader(b))
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return time.Time{}, decodeAPIError(resp)
	}
	var raw struct {
		ExpirationDateTime time.Time `json:"expirationDateTime"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return time.Time{}, err
	}
	return raw.ExpirationDateTime, nil
}

// DeleteSubscription removes a subscription. A 404 is treated as success (the
// subscription is already gone).
func (c *Client) DeleteSubscription(ctx context.Context, id string) error {
	req, err := c.newAuthRequest(ctx, "DELETE",
		strings.TrimRight(c.BaseURL, "/")+"/subscriptions/"+id, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != 404 {
		return decodeAPIError(resp)
	}
	return nil
}

// decodeAPIError wraps Microsoft's error envelope from a >=400 subscription
// response, prefixed with the HTTP status.
func decodeAPIError(resp *http.Response) error {
	return fmt.Errorf("graph %d: %w", resp.StatusCode, apiErrorFromResponse(resp))
}
