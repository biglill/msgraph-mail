package msgraph

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// RefreshedToken is the result of an OAuth2 token grant.
type RefreshedToken struct {
	AccessToken  string
	RefreshToken string // may be unchanged from input; Microsoft sometimes rotates it
	ExpiresAt    time.Time
}

// Refresh exchanges a refresh token for a fresh access token using the
// refresh_token grant. Scope is left to whatever the original consent covered.
func (c *Client) Refresh(ctx context.Context, clientID, refreshToken string) (RefreshedToken, error) {
	return c.RefreshWithScope(ctx, clientID, refreshToken, "")
}

// ExchangeCode trades an OAuth2 authorization code for an access + refresh
// token (the authorization_code grant). This is the inbound half of the
// interactive consent flow; the refresh token it returns is later renewed by
// Refresh/RefreshWithScope on the same client_id.
//
// PUBLIC CLIENT ONLY: no client_secret is sent. The exchange is secured by
// PKCE (codeVerifier), which is why Refresh — which also omits the secret —
// stays compatible with tokens minted here. If the app registration is ever
// reconfigured as a confidential client in Azure, both this method AND Refresh
// would have to thread a client_secret, so keep them symmetric.
//
// redirectURI MUST be byte-identical to the one used in the authorize request
// and registered in the portal, or Microsoft returns AADSTS50011.
func (c *Client) ExchangeCode(ctx context.Context, clientID, code, redirectURI, codeVerifier, scope string) (RefreshedToken, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", clientID)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", codeVerifier)
	if scope != "" {
		form.Set("scope", scope)
	}
	return c.postToken(ctx, form, "")
}

// RefreshWithScope is Refresh with an explicit OAuth scope. It is used to
// request an access token whose audience targets a specific resource — for
// example outlook.office.com for the Outlook REST API. An empty scope behaves
// identically to Refresh: Microsoft returns whatever scopes the original
// consent covered.
func (c *Client) RefreshWithScope(ctx context.Context, clientID, refreshToken, scope string) (RefreshedToken, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", clientID)
	if scope != "" {
		form.Set("scope", scope)
	}
	// Scope omitted: uses the originally consented scopes.

	// fallbackRefreshToken = the input token: Microsoft sometimes returns no
	// refresh_token on a refresh, meaning "keep using the one you have".
	return c.postToken(ctx, form, refreshToken)
}

// consumersOnlyClients remembers client_ids that Microsoft has rejected on the
// default (/common) token endpoint with AADSTS9002331 — the app registration is
// scoped to personal Microsoft accounts only and MUST use /consumers. We learn
// this from Microsoft's own error rather than hardcoding client ids, and cache
// it so we don't pay a doubled round-trip on every later refresh for that
// client. Shared across all Client copies (WithHTTP clones a Client), hence
// package-level.
//
// Bounded: a client_id is arbitrary caller-supplied input, so in a pathological
// stream of distinct client_ids this otherwise process-lifetime map could grow
// without limit. It is capped at maxConsumersOnlyClients entries via
// rememberConsumersOnly; past the cap the optimization simply stops applying and
// new personal-MSA-only clients pay the extra /common round-trip on every refresh
// (correct, if slower — graceful degradation). consumersOnlyClientsCount tracks
// the size because sync.Map has none.
var (
	consumersOnlyClients      sync.Map     // client_id string -> struct{}
	consumersOnlyClientsCount atomic.Int64 // live entry count in consumersOnlyClients, for the cap check
	consumersOnlyCapOnce      sync.Once    // logs at most once, when the cap is first reached
)

// maxConsumersOnlyClients caps the consumersOnlyClients cache so an unbounded
// stream of distinct client_ids cannot grow it without limit. 4096 is far above
// the handful of distinct public app registrations seen in practice.
const maxConsumersOnlyClients = 4096

// rememberConsumersOnly records clientID as a personal-MSA-only ("use /consumers")
// app registration, unless the cache is already at its cap or clientID is empty.
// Safe for concurrent use: LoadOrStore makes the insert atomic, so the counter is
// incremented exactly once per newly stored client_id and never double-counts a
// concurrent store of the same id. Concurrent stores while just under the cap may
// overshoot it by at most the number of racing goroutines; the map stays bounded
// near the cap and no eviction is needed.
func rememberConsumersOnly(clientID string) {
	if clientID == "" {
		return
	}
	// Already cached: nothing to store, and leave the counter untouched.
	if _, ok := consumersOnlyClients.Load(clientID); ok {
		return
	}
	// At the cap: stop caching new client_ids. They keep working — they just pay
	// the /common → /consumers retry on every refresh. Log the first time only.
	if consumersOnlyClientsCount.Load() >= maxConsumersOnlyClients {
		consumersOnlyCapOnce.Do(func() {
			slog.Warn("msgraph: consumersOnlyClients cache reached cap; further personal-MSA-only client_ids will retry /common on every refresh",
				"cap", maxConsumersOnlyClients)
		})
		return
	}
	if _, loaded := consumersOnlyClients.LoadOrStore(clientID, struct{}{}); !loaded {
		consumersOnlyClientsCount.Add(1)
	}
}

// consumersTokenEndpoint rewrites a /common token URL to its /consumers sibling.
// A no-op for endpoints that don't contain /common (e.g. test/mock URLs).
func consumersTokenEndpoint(commonURL string) string {
	return strings.Replace(commonURL, "/common/", "/consumers/", 1)
}

// isConsumersOnlyError reports whether err is Microsoft's AADSTS9002331 —
// "Application ... is configured for use by Microsoft Account users only.
// Please use the /consumers endpoint to serve this request."
func isConsumersOnlyError(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return strings.Contains(ae.Description, "AADSTS9002331")
	}
	return false
}

// postToken POSTs a token-endpoint form and decodes the standard Microsoft
// token response, shared by the refresh_token and authorization_code grants.
// fallbackRefreshToken is substituted when the response omits a refresh_token
// (the refresh grant's "unchanged" signal); pass "" for the code grant, where
// a refresh_token is always present.
//
// Personal-MSA-only app registrations reject the default /common endpoint with
// AADSTS9002331; we transparently retry such a client on /consumers and cache
// the client_id so subsequent refreshes skip the doomed /common attempt. This
// keeps every other client_id on /common untouched (no global endpoint flip).
func (c *Client) postToken(ctx context.Context, form url.Values, fallbackRefreshToken string) (RefreshedToken, error) {
	clientID := form.Get("client_id")
	if _, ok := consumersOnlyClients.Load(clientID); ok {
		return c.postTokenTo(ctx, consumersTokenEndpoint(c.TokenEndpoint), form, fallbackRefreshToken)
	}
	out, err := c.postTokenTo(ctx, c.TokenEndpoint, form, fallbackRefreshToken)
	if isConsumersOnlyError(err) {
		rememberConsumersOnly(clientID)
		return c.postTokenTo(ctx, consumersTokenEndpoint(c.TokenEndpoint), form, fallbackRefreshToken)
	}
	return out, err
}

// postTokenTo POSTs the form to a specific token endpoint URL.
func (c *Client) postTokenTo(ctx context.Context, endpoint string, form url.Values, fallbackRefreshToken string) (RefreshedToken, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return RefreshedToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return RefreshedToken{}, err
	}
	defer resp.Body.Close()

	var body struct {
		AccessToken      string `json:"access_token"`
		RefreshToken     string `json:"refresh_token"`
		ExpiresIn        int    `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return RefreshedToken{}, err
	}
	if resp.StatusCode != 200 {
		ae := &APIError{StatusCode: resp.StatusCode, Code: body.Error, Description: body.ErrorDescription}
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if s, err := strconv.Atoi(ra); err == nil {
				ae.RetryAfter = time.Duration(s) * time.Second
			}
		}
		return RefreshedToken{}, ae
	}
	out := RefreshedToken{
		AccessToken:  body.AccessToken,
		RefreshToken: body.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(body.ExpiresIn) * time.Second),
	}
	if out.RefreshToken == "" {
		out.RefreshToken = fallbackRefreshToken
	}
	return out, nil
}
