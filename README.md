# msgraph-mail

A focused, zero-dependency Go client for the **Microsoft Graph mail API** — read messages, manage
change-notification subscriptions, and run the OAuth grants that get you a token. You supply the
access token (via a `TokenSource`); the client does the rest.

Extracted and generalized from a production Microsoft 365 mail integration.

## What it covers

- **Mail** — `GetMe`, `FetchMessage`, `ListRecentMessages`, and `GetRawMIME` (the RFC-822 bytes),
  with `\Seen` mapping and a size fallback.
- **Subscriptions** — `CreateSubscription` / `RenewSubscription` / `DeleteSubscription` for Graph
  change-notification webhooks.
- **OAuth grants** — `Refresh`, `RefreshWithScope`, and `ExchangeCode` (auth-code + PKCE, public
  client) for minting tokens.
- **Robustness** — `Retry-After` handling (`HonorRetryAfter`), rich `APIError` diagnostics,
  `ErrInvalidGrant`/`IsInvalidGrant`, and the AADSTS `/common` → `/consumers` learned-endpoint
  fallback (bounded, concurrency-safe cache).
- **Zero dependencies** — standard library only.

## Usage

```go
import "github.com/biglill/msgraph-mail" // package msgraph

// Bring your own token. StaticToken wraps a fixed one; supply your own TokenSource
// to refresh transparently.
c := msgraph.New(msgraph.StaticToken(accessToken))

me, err := c.GetMe(ctx)
msgs, err := c.ListRecentMessages(ctx, 25)
raw, err := c.GetRawMIME(ctx, msgs[0].ID)
```

Refresh tokens yourself and feed a live `TokenSource`:

```go
c := msgraph.New(func(ctx context.Context) (string, error) {
    tok, err := c.Refresh(ctx, clientID, refreshToken) // or cache and only refresh near expiry
    if err != nil { return "", err }
    return tok.AccessToken, nil
})
```

Subscribe to change notifications:

```go
sub, err := c.CreateSubscription(ctx, msgraph.SubscriptionCreate{
    Resource:           "me/mailFolders('Inbox')/messages",
    ChangeType:         "created",
    NotificationURL:    "https://your.app/webhooks/graph",
    ClientState:        clientState,           // your secret, echoed back for verification
    ExpirationDateTime: time.Now().Add(60 * time.Minute),
})
```

`TokenSource` is the one seam:

```go
type TokenSource func(ctx context.Context) (string, error)
```

## Configuration

`Client` exposes `HTTP`, `BaseURL`, and `TokenEndpoint` (sensible Microsoft defaults via
`DefaultBaseURL` / `DefaultTokenEndpoint`), plus `WithHTTP` to inject your own `*http.Client`.

## Testing

```bash
go test ./...        # 27 tests against httptest servers
go test -race ./...
```

## License

MIT — see [LICENSE](LICENSE).
