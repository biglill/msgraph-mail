package msgraph

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer AT" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		if !strings.Contains(r.URL.Path, "/me/messages/abc") {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":                "abc",
			"subject":           "Hi",
			"internetMessageId": "<m@x>",
			"receivedDateTime":  "2026-04-26T10:00:00Z",
			"hasAttachments":    false,
			"parentFolderId":    "inbox-id",
			"bodyPreview":       "preview",
			"body":              map[string]any{"contentType": "html", "content": "<p>hi</p>"},
			"from":              map[string]any{"emailAddress": map[string]any{"address": "from@x", "name": "F"}},
			"toRecipients": []any{
				map[string]any{"emailAddress": map[string]any{"address": "to@x"}},
			},
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	m, err := c.FetchMessage(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Hi" || m.From != "from@x" || len(m.To) != 1 || m.HTMLBody != "<p>hi</p>" {
		t.Errorf("got %+v", m)
	}
}

func TestGetRawMIME(t *testing.T) {
	const raw = "From: from@x\r\nSubject: Hi\r\n\r\nbody"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer AT" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		if !strings.HasSuffix(r.URL.Path, "/me/messages/abc/$value") {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(raw))
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	got, err := c.GetRawMIME(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != raw {
		t.Errorf("GetRawMIME = %q, want %q", got, raw)
	}
}

func TestListRecentMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer AT" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value": []any{
				map[string]any{
					"id":               "m1",
					"subject":          "s1",
					"receivedDateTime": "2026-04-26T10:00:00Z",
					"from":             map[string]any{"emailAddress": map[string]any{"address": "from@x"}},
					"toRecipients": []any{
						map[string]any{"emailAddress": map[string]any{"address": "to1@x"}},
						map[string]any{"emailAddress": map[string]any{"address": "to2@x"}},
					},
				},
			},
		})
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	msgs, err := c.ListRecentMessages(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].From != "from@x" {
		t.Errorf("From not extracted: %+v", msgs)
	}
	if len(msgs[0].To) != 2 || msgs[0].To[0] != "to1@x" {
		t.Errorf("To not extracted: %+v", msgs[0].To)
	}
}

func TestFetchMessage_HeadersAndFlagsAndSize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":               "abc",
			"subject":          "Hi",
			"receivedDateTime": "2026-04-26T10:00:00Z",
			"size":             5432,
			"isRead":           true,
			"body":             map[string]any{"contentType": "text", "content": "hello"},
			"from":             map[string]any{"emailAddress": map[string]any{"address": "from@x"}},
			"internetMessageHeaders": []any{
				map[string]any{"name": "From", "value": "from@x"},
				map[string]any{"name": "Subject", "value": "Hi"},
			},
		})
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL + "/v1.0", TokenSource: StaticToken("AT")}
	m, err := c.FetchMessage(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if m.SizeBytes != 5432 {
		t.Errorf("SizeBytes = %d, want 5432", m.SizeBytes)
	}
	if len(m.Flags) != 1 || m.Flags[0] != `\Seen` {
		t.Errorf("Flags = %v, want [\\Seen]", m.Flags)
	}
	want := "From: from@x\r\nSubject: Hi\r\n"
	if string(m.HeadersRaw) != want {
		t.Errorf("HeadersRaw = %q, want %q", m.HeadersRaw, want)
	}
}
