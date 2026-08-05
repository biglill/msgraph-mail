package msgraph

import (
	"context"
	"strings"
	"testing"
)

// TestAPIError_Error_IncludesStatusCode is the regression test for the
// diagnostic-blindness bug. A 4xx/5xx response with a non-Microsoft-JSON body
// (an intermediary 407/502, an HTML error page, an empty body) produces an
// APIError with empty Code/Description. An Error() that returned only
// `Code + ": " + Description` would render literally ": ", discarding the one
// fact that matters: the HTTP status. Error() must always surface the status.
func TestAPIError_Error_IncludesStatusCode(t *testing.T) {
	e := &APIError{StatusCode: 407} // intermediary auth required — empty Code/Description
	got := e.Error()
	if !strings.Contains(got, "407") {
		t.Errorf("Error() = %q, want it to contain the HTTP status 407", got)
	}
	if strings.TrimSpace(strings.ReplaceAll(got, ":", "")) == "" {
		t.Errorf("Error() = %q, want a non-empty diagnostic string, not punctuation", got)
	}
}

// TestAPIError_Error_KeepsCodeAndDescription confirms the normal MS-JSON path
// still surfaces Code and Description alongside the status.
func TestAPIError_Error_KeepsCodeAndDescription(t *testing.T) {
	e := &APIError{StatusCode: 429, Code: "TooManyRequests", Description: "throttled"}
	got := e.Error()
	for _, want := range []string{"429", "TooManyRequests", "throttled"} {
		if !strings.Contains(got, want) {
			t.Errorf("Error() = %q, want it to contain %q", got, want)
		}
	}
}

// TestClient_NilTokenSource verifies a mail call fails clearly when no
// TokenSource is configured, rather than sending an unauthenticated request.
func TestClient_NilTokenSource(t *testing.T) {
	c := New(nil)
	if _, err := c.GetMe(context.Background()); err == nil {
		t.Fatal("expected an error when TokenSource is nil")
	}
}

// TestNew_Defaults confirms New wires the public endpoints and the supplied
// TokenSource.
func TestNew_Defaults(t *testing.T) {
	tok, _ := StaticToken("AT")(context.Background())
	if tok != "AT" {
		t.Errorf("StaticToken yielded %q, want AT", tok)
	}
	c := New(StaticToken("AT"))
	if c.BaseURL != DefaultBaseURL || c.TokenEndpoint != DefaultTokenEndpoint {
		t.Errorf("New defaults = %q / %q", c.BaseURL, c.TokenEndpoint)
	}
	if c.HTTP == nil || c.TokenSource == nil {
		t.Error("New should populate HTTP and TokenSource")
	}
}
