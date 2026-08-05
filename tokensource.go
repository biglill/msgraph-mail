package msgraph

import "context"

// TokenSource supplies an OAuth2 bearer access token for Microsoft Graph
// requests. The Client calls it immediately before each API request, so an
// implementation is free to cache a token and transparently refresh it once it
// nears expiry. The request context is passed through for deadline and
// cancellation propagation.
//
// The library never persists tokens itself: obtaining, caching, and renewing
// access tokens is entirely the caller's responsibility, expressed through this
// function. The OAuth grant helpers (Client.ExchangeCode, Client.Refresh,
// Client.RefreshWithScope) are provided to make building such a source easy.
type TokenSource func(ctx context.Context) (string, error)

// StaticToken adapts a fixed access token into a TokenSource. It is handy for
// one-shot calls and tests; production callers typically supply a source that
// refreshes an expiring token.
func StaticToken(accessToken string) TokenSource {
	return func(context.Context) (string, error) { return accessToken, nil }
}
