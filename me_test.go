package msgraph

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetMe_PrefersMail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/me") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer AT" {
			t.Errorf("auth header = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"userPrincipalName": "upn@example.com",
			"mail":              "Mail@Example.com",
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, TokenSource: StaticToken("AT")}
	login, err := c.GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Prefers `mail`, normalized to lowercase.
	if login != "mail@example.com" {
		t.Errorf("login = %q, want mail@example.com", login)
	}
}

func TestGetMe_FallsBackToUPN(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"userPrincipalName": "UPN@Example.com",
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, TokenSource: StaticToken("AT")}
	login, err := c.GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if login != "upn@example.com" {
		t.Errorf("login = %q, want upn@example.com", login)
	}
}

func TestGetMe_NoIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "abc"})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, TokenSource: StaticToken("AT")}
	if _, err := c.GetMe(context.Background()); err == nil {
		t.Errorf("expected error when neither mail nor userPrincipalName present")
	}
}
