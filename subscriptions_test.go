package msgraph

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCreateSubscription(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/subscriptions") {
			b, _ := io.ReadAll(r.Body)
			var req map[string]any
			_ = json.Unmarshal(b, &req)
			if req["resource"] != "/me/messages" {
				t.Errorf("resource = %v", req["resource"])
			}
			if req["clientState"] != "STATE" {
				t.Errorf("clientState = %v", req["clientState"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 "sub-123",
				"expirationDateTime": time.Now().Add(70 * time.Hour).Format(time.RFC3339),
				"notificationUrl":    req["notificationUrl"],
				"resource":           req["resource"],
				"changeType":         req["changeType"],
				"clientState":        req["clientState"],
			})
			return
		}
		t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	sub, err := c.CreateSubscription(context.Background(), SubscriptionCreate{
		NotificationURL: "https://x/graph/notifications",
		ClientState:     "STATE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sub.ID != "sub-123" {
		t.Errorf("id = %q", sub.ID)
	}
}

func TestRenewSubscription(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" || !strings.Contains(r.URL.Path, "/subscriptions/sub-9") {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":                 "sub-9",
			"expirationDateTime": time.Now().Add(70 * time.Hour).Format(time.RFC3339),
		})
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	exp, err := c.RenewSubscription(context.Background(), "sub-9")
	if err != nil {
		t.Fatal(err)
	}
	if !exp.After(time.Now().Add(60 * time.Hour)) {
		t.Errorf("exp too soon: %v", exp)
	}
}

func TestDeleteSubscription(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != "DELETE" {
			t.Fatalf("method %s", r.Method)
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	if err := c.DeleteSubscription(context.Background(), "sub-x"); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("DELETE not invoked")
	}
}
