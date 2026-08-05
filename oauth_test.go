package msgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefresh_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "refresh_token" {
			t.Errorf("grant_type = %s", r.Form.Get("grant_type"))
		}
		if r.Form.Get("refresh_token") != "RT" {
			t.Errorf("refresh_token = %s", r.Form.Get("refresh_token"))
		}
		if r.Form.Get("client_id") != "CID" {
			t.Errorf("client_id = %s", r.Form.Get("client_id"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "AT",
			"refresh_token": "RT2",
			"expires_in":    3600,
			"token_type":    "Bearer",
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/common/oauth2/v2.0/token", BaseURL: "https://graph.example.com/v1.0"}
	tok, err := c.Refresh(context.Background(), "CID", "RT")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "AT" || tok.RefreshToken != "RT2" {
		t.Errorf("got %+v", tok)
	}
	if !tok.ExpiresAt.After(time.Now().Add(50 * time.Minute)) {
		t.Errorf("ExpiresAt too soon: %v", tok.ExpiresAt)
	}
}

func TestExchangeCode_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "authorization_code" {
			t.Errorf("grant_type = %s", r.Form.Get("grant_type"))
		}
		if r.Form.Get("code") != "CODE" {
			t.Errorf("code = %s", r.Form.Get("code"))
		}
		if r.Form.Get("client_id") != "CID" {
			t.Errorf("client_id = %s", r.Form.Get("client_id"))
		}
		if r.Form.Get("redirect_uri") != "https://app.example.com/auth/callback" {
			t.Errorf("redirect_uri = %s", r.Form.Get("redirect_uri"))
		}
		if r.Form.Get("code_verifier") != "VERIFIER" {
			t.Errorf("code_verifier = %s", r.Form.Get("code_verifier"))
		}
		if r.Form.Get("scope") != "offline_access User.Read" {
			t.Errorf("scope = %s", r.Form.Get("scope"))
		}
		// Public client: a client_secret must NEVER be sent.
		if r.Form.Has("client_secret") {
			t.Errorf("client_secret must not be present for a public client")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "AT",
			"refresh_token": "RT",
			"expires_in":    3600,
			"token_type":    "Bearer",
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/common/oauth2/v2.0/token", BaseURL: "https://graph.example.com/v1.0"}
	tok, err := c.ExchangeCode(context.Background(), "CID", "CODE", "https://app.example.com/auth/callback", "VERIFIER", "offline_access User.Read")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "AT" || tok.RefreshToken != "RT" {
		t.Errorf("got %+v", tok)
	}
	if !tok.ExpiresAt.After(time.Now().Add(50 * time.Minute)) {
		t.Errorf("ExpiresAt too soon: %v", tok.ExpiresAt)
	}
}

func TestExchangeCode_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "code expired"})
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/x", BaseURL: "x"}
	_, err := c.ExchangeCode(context.Background(), "CID", "BAD", "ruri", "v", "")
	if err == nil || !IsInvalidGrant(err) {
		t.Errorf("err = %v; IsInvalidGrant=%v", err, IsInvalidGrant(err))
	}
}

func TestRefresh_InvalidGrant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "expired"})
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/x", BaseURL: "x"}
	_, err := c.Refresh(context.Background(), "CID", "RT")
	if err == nil || !IsInvalidGrant(err) {
		t.Errorf("err = %v; IsInvalidGrant=%v", err, IsInvalidGrant(err))
	}
}

// A personal-Microsoft-account-only app registration is rejected on the default
// /common endpoint with AADSTS9002331 ("use the /consumers endpoint"). The
// client must transparently retry on /consumers, and remember the client_id so
// subsequent refreshes skip the doomed /common round-trip. Regression guard for
// the /consumers fallback path.
func TestRefresh_ConsumersOnlyFallback(t *testing.T) {
	var commonHits, consumersHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/common/"):
			atomic.AddInt32(&commonHits, 1)
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "invalid_request",
				"error_description": "AADSTS9002331: Application 'x'(oauth) is configured for use by " +
					"Microsoft Account users only. Please use the /consumers endpoint to serve this request.",
			})
		case strings.Contains(r.URL.Path, "/consumers/"):
			atomic.AddInt32(&consumersHits, 1)
			if r.Form == nil {
				_ = r.ParseForm()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "AT", "refresh_token": "RT2", "expires_in": 3600,
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	// Unique client_id so the process-wide learned-endpoint cache from other
	// tests can't perturb the hit counts.
	const cid = "consumers-only-fallback-test-cid"
	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/common/oauth2/v2.0/token", BaseURL: "x"}

	tok, err := c.Refresh(context.Background(), cid, "RT")
	if err != nil {
		t.Fatalf("expected /consumers fallback to succeed, got %v", err)
	}
	if tok.AccessToken != "AT" || tok.RefreshToken != "RT2" {
		t.Errorf("got %+v", tok)
	}
	if got := atomic.LoadInt32(&commonHits); got != 1 {
		t.Errorf("first refresh commonHits=%d, want 1", got)
	}
	if got := atomic.LoadInt32(&consumersHits); got != 1 {
		t.Errorf("first refresh consumersHits=%d, want 1", got)
	}

	// Second refresh for the same client must go straight to /consumers.
	if _, err := c.Refresh(context.Background(), cid, "RT"); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&commonHits); got != 1 {
		t.Errorf("second refresh hit /common again: commonHits=%d, want 1 (cached)", got)
	}
	if got := atomic.LoadInt32(&consumersHits); got != 2 {
		t.Errorf("second refresh consumersHits=%d, want 2", got)
	}
}

// resetConsumersOnlyCache clears the package-level learned-endpoint cache so a
// bound test starts from a known-empty state. The cache is a process-wide global
// shared with other tests; package tests run sequentially, and each bound test
// resets on entry and via Cleanup, so ordering is irrelevant.
func resetConsumersOnlyCache(t *testing.T) {
	t.Helper()
	reset := func() {
		consumersOnlyClients.Clear()
		consumersOnlyClientsCount.Store(0)
	}
	reset()
	t.Cleanup(reset)
}

// A newly learned personal-MSA-only client_id must be cached below the cap, so a
// subsequent postToken goes straight to /consumers without re-probing /common.
func TestConsumersOnly_CachedBelowCap(t *testing.T) {
	resetConsumersOnlyCache(t)

	var commonHits, consumersHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/common/"):
			atomic.AddInt32(&commonHits, 1)
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "invalid_request",
				"error_description": "AADSTS9002331: Application 'x'(oauth) is configured for use by " +
					"Microsoft Account users only. Please use the /consumers endpoint to serve this request.",
			})
		case strings.Contains(r.URL.Path, "/consumers/"):
			atomic.AddInt32(&consumersHits, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "AT", "refresh_token": "RT2", "expires_in": 3600,
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	const cid = "cached-below-cap-cid"
	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/common/oauth2/v2.0/token", BaseURL: "x"}

	// First refresh: probes /common (rejected), retries /consumers, caches cid.
	if _, err := c.Refresh(context.Background(), cid, "RT"); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if _, ok := consumersOnlyClients.Load(cid); !ok {
		t.Fatalf("client_id %q was not cached after AADSTS9002331", cid)
	}
	if got := consumersOnlyClientsCount.Load(); got != 1 {
		t.Errorf("count after caching one client = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&commonHits); got != 1 {
		t.Errorf("first refresh commonHits=%d, want 1", got)
	}

	// Second refresh: must skip /common entirely and go straight to /consumers.
	if _, err := c.Refresh(context.Background(), cid, "RT"); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if got := atomic.LoadInt32(&commonHits); got != 1 {
		t.Errorf("second refresh re-probed /common: commonHits=%d, want 1 (cached)", got)
	}
	if got := atomic.LoadInt32(&consumersHits); got != 2 {
		t.Errorf("consumersHits=%d, want 2", got)
	}
	// Storing the same id again must not double-count.
	rememberConsumersOnly(cid)
	if got := consumersOnlyClientsCount.Load(); got != 1 {
		t.Errorf("re-storing same client_id changed count to %d, want 1", got)
	}
}

// Once the cache holds maxConsumersOnlyClients entries, a further distinct
// client_id must NOT be cached: it keeps working but degrades to re-probing
// /common on every refresh. The map must not grow past the cap.
func TestConsumersOnly_Bounded(t *testing.T) {
	resetConsumersOnlyCache(t)

	// Fill the cache to exactly the cap with distinct client_ids.
	for i := 0; i < maxConsumersOnlyClients; i++ {
		rememberConsumersOnly(fmt.Sprintf("filler-%d", i))
	}
	if got := consumersOnlyClientsCount.Load(); got != maxConsumersOnlyClients {
		t.Fatalf("count after filling to cap = %d, want %d", got, maxConsumersOnlyClients)
	}

	// A further distinct client_id must be rejected by the cap.
	const overflow = "over-the-cap-cid"
	rememberConsumersOnly(overflow)
	if _, ok := consumersOnlyClients.Load(overflow); ok {
		t.Errorf("client_id %q was cached despite the cap being full", overflow)
	}
	if got := consumersOnlyClientsCount.Load(); got != maxConsumersOnlyClients {
		t.Errorf("count grew past the cap: %d, want %d", got, maxConsumersOnlyClients)
	}

	// Graceful degradation: an over-cap personal-MSA-only client still succeeds
	// via /consumers, but re-probes /common on every refresh (not cached).
	var commonHits, consumersHits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/common/"):
			atomic.AddInt32(&commonHits, 1)
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "invalid_request",
				"error_description": "AADSTS9002331: configured for Microsoft Account users only. " +
					"Please use the /consumers endpoint to serve this request.",
			})
		case strings.Contains(r.URL.Path, "/consumers/"):
			atomic.AddInt32(&consumersHits, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "AT", "refresh_token": "RT2", "expires_in": 3600,
			})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), TokenEndpoint: srv.URL + "/common/oauth2/v2.0/token", BaseURL: "x"}
	for i := 0; i < 2; i++ {
		if _, err := c.Refresh(context.Background(), overflow, "RT"); err != nil {
			t.Fatalf("refresh %d for over-cap client: %v", i, err)
		}
	}
	// Both refreshes re-probed /common because the client_id was never cached.
	if got := atomic.LoadInt32(&commonHits); got != 2 {
		t.Errorf("over-cap client commonHits=%d, want 2 (uncached, re-probes each time)", got)
	}
	if got := atomic.LoadInt32(&consumersHits); got != 2 {
		t.Errorf("over-cap client consumersHits=%d, want 2", got)
	}
}

// Concurrent stores from many goroutines must be race-clean and must respect the
// cap. Run under -race. Two phases: (1) at the cap, concurrent distinct stores
// must not grow the map; (2) below the cap, concurrent stores of the SAME id
// must increment the counter exactly once (LoadOrStore atomicity).
func TestConsumersOnly_ConcurrentStoreRespectsCap(t *testing.T) {
	resetConsumersOnlyCache(t)

	// Phase 1: fill to the cap, then hammer with distinct over-cap ids.
	for i := 0; i < maxConsumersOnlyClients; i++ {
		rememberConsumersOnly(fmt.Sprintf("filler-%d", i))
	}
	const goroutines = 256
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rememberConsumersOnly(fmt.Sprintf("concurrent-overcap-%d", i))
		}(i)
	}
	wg.Wait()
	if got := consumersOnlyClientsCount.Load(); got != maxConsumersOnlyClients {
		t.Errorf("phase 1: count changed under concurrent over-cap stores = %d, want %d", got, maxConsumersOnlyClients)
	}

	// Phase 2: reset, then have many goroutines store the SAME new id.
	resetConsumersOnlyCache(t)
	const sameID = "concurrent-same-id"
	wg = sync.WaitGroup{}
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rememberConsumersOnly(sameID)
		}()
	}
	wg.Wait()
	if got := consumersOnlyClientsCount.Load(); got != 1 {
		t.Errorf("phase 2: concurrent same-id stores double-counted = %d, want 1", got)
	}
	if _, ok := consumersOnlyClients.Load(sameID); !ok {
		t.Errorf("phase 2: %q was not stored", sameID)
	}
}
