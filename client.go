// Package msgraph is a small, focused client for the Microsoft Graph mail API.
//
// It covers the common mailbox operations — reading and listing messages,
// fetching a message's raw MIME, managing change-notification subscriptions —
// together with the OAuth2 grant helpers needed to obtain and renew the access
// tokens those calls require. The caller supplies access tokens through a
// TokenSource; the client holds no token store of its own.
//
// The zero value is not ready for use; construct a Client with New (or set its
// fields directly) and provide a TokenSource before calling the mail methods.
package msgraph

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// DefaultBaseURL is the v1.0 Microsoft Graph service root.
	DefaultBaseURL = "https://graph.microsoft.com/v1.0"
	// DefaultTokenEndpoint is the Azure AD v2.0 token endpoint. /common (rather
	// than a specific tenant id) lets both work-or-school and personal Microsoft
	// accounts obtain tokens through the same app registration.
	DefaultTokenEndpoint = "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	// DefaultAuthorizeEndpoint is the interactive consent endpoint. /common (not
	// a tenant id) so both work-or-school and personal Microsoft accounts can
	// consent through the same app registration.
	DefaultAuthorizeEndpoint = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize"
)

// Client talks to the Microsoft Graph mail API and the Azure AD token endpoint.
// A Client is safe for concurrent use; its fields should not be mutated after
// it starts serving requests.
type Client struct {
	// HTTP is the transport used for every request. If nil, callers should set
	// one; New installs a sensible default.
	HTTP *http.Client
	// BaseURL is the Graph service root (see DefaultBaseURL).
	BaseURL string
	// TokenEndpoint is the Azure AD token endpoint used by the OAuth grant
	// helpers (see DefaultTokenEndpoint).
	TokenEndpoint string
	// TokenSource yields the bearer access token used by the mail methods. It
	// may be left nil when only the OAuth grant helpers are used.
	TokenSource TokenSource
}

// New returns a Client configured for the public Microsoft Graph and Azure AD
// endpoints with a 30-second HTTP timeout. ts supplies the bearer token used by
// the mail methods and may be nil if only the OAuth grant helpers (ExchangeCode,
// Refresh, RefreshWithScope) will be called.
func New(ts TokenSource) *Client {
	return &Client{
		HTTP:          &http.Client{Timeout: 30 * time.Second},
		BaseURL:       DefaultBaseURL,
		TokenEndpoint: DefaultTokenEndpoint,
		TokenSource:   ts,
	}
}

// WithHTTP returns a shallow copy of c with the HTTP client replaced. It lets a
// caller route a particular Client's outbound calls through a custom transport
// (for example an instrumented or specially configured http.Client) without
// mutating the shared template Client.
func (c *Client) WithHTTP(h *http.Client) *Client {
	out := *c
	out.HTTP = h
	return &out
}

// token resolves the bearer access token for a mail request from the configured
// TokenSource.
func (c *Client) token(ctx context.Context) (string, error) {
	if c.TokenSource == nil {
		return "", errors.New("msgraph: Client.TokenSource is nil")
	}
	return c.TokenSource(ctx)
}

// newAuthRequest builds an HTTP request whose Authorization header carries a
// bearer token obtained from the TokenSource.
func (c *Client) newAuthRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return req, nil
}

// APIError is returned for a non-2xx Graph or token-endpoint response. It always
// carries the HTTP status; Code and Description hold Microsoft's error envelope
// when the body could be parsed, and RetryAfter reflects the Retry-After header
// when present.
type APIError struct {
	StatusCode  int
	Code        string
	Description string
	RetryAfter  time.Duration
}

// Error always surfaces the HTTP status. A 4xx/5xx response whose body isn't
// Microsoft's JSON error shape (an intermediary 407/502, an HTML error page, an
// empty body) leaves Code and Description empty — reporting only "Code:
// Description" would then render a useless ": ", hiding the status code that is
// the whole point of the diagnostic.
func (e *APIError) Error() string {
	switch {
	case e.Code != "" && e.Description != "":
		return fmt.Sprintf("http %d: %s: %s", e.StatusCode, e.Code, e.Description)
	case e.Code != "":
		return fmt.Sprintf("http %d: %s", e.StatusCode, e.Code)
	case e.Description != "":
		return fmt.Sprintf("http %d: %s", e.StatusCode, e.Description)
	default:
		return fmt.Sprintf("http %d (no parseable error body)", e.StatusCode)
	}
}

// ErrInvalidGrant is the sentinel matched by IsInvalidGrant.
var ErrInvalidGrant = errors.New("invalid_grant")

// IsInvalidGrant reports whether err represents an OAuth invalid_grant response
// (an expired or revoked refresh token / authorization code).
func IsInvalidGrant(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code == "invalid_grant"
	}
	return errors.Is(err, ErrInvalidGrant)
}
