package msgraph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Message is a normalized view of a Graph mail message.
type Message struct {
	GraphID           string
	Subject           string
	InternetMessageID string
	ReceivedAt        time.Time
	From              string
	To                []string
	HTMLBody          string
	TextBody          string
	BodyPreview       string
	HasAttachments    bool
	ParentFolderID    string
	SizeBytes         int
	HeadersRaw        []byte   // RFC 822 internetMessageHeaders rendered as `Name: Value\r\n`
	Flags             []string // \Seen when isRead == true
}

// apiErrorFromResponse decodes Microsoft's JSON error envelope from a >=400
// response into an *APIError, capturing the status code and any Retry-After.
func apiErrorFromResponse(resp *http.Response) *APIError {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	ae := &APIError{StatusCode: resp.StatusCode, Code: body.Error.Code, Description: body.Error.Message}
	if ra := resp.Header.Get("Retry-After"); ra != "" {
		if d, err := time.ParseDuration(ra + "s"); err == nil {
			ae.RetryAfter = d
		}
	}
	return ae
}

// doJSON performs a Graph request authorized from the TokenSource and decodes a
// successful JSON response into out.
func (c *Client) doJSON(ctx context.Context, method, urlStr string, out any) error {
	req, err := c.newAuthRequest(ctx, method, urlStr, nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return apiErrorFromResponse(resp)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GetRawMIME returns the original RFC822/MIME bytes of a message via Graph's
// /messages/{id}/$value endpoint. This is the real message (multipart
// structure, all parts, real headers) — Microsoft re-signs with ARC and strips
// the original DKIM, but the body and structure are faithful, which is what a
// downstream MIME/IMAP parser needs.
func (c *Client) GetRawMIME(ctx context.Context, messageID string) ([]byte, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/me/messages/" + url.PathEscape(messageID) + "/$value"
	req, err := c.newAuthRequest(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("getRawMIME: %w", apiErrorFromResponse(resp))
	}
	return io.ReadAll(resp.Body)
}

// FetchMessage retrieves a single message by id with its headers and body.
func (c *Client) FetchMessage(ctx context.Context, messageID string) (Message, error) {
	// Note: 'size' is dropped from $select because personal Outlook accounts are
	// routed to the legacy Outlook REST backend, which does not expose 'size' on
	// Microsoft.OutlookServices.Message and rejects the entire request. We fall
	// back to len(body.content) for SizeBytes when 'size' is absent.
	u := strings.TrimRight(c.BaseURL, "/") + "/me/messages/" + url.PathEscape(messageID) +
		"?$select=id,subject,internetMessageId,receivedDateTime,hasAttachments,parentFolderId,bodyPreview,body,from,toRecipients,internetMessageHeaders,isRead"
	var raw struct {
		ID                string    `json:"id"`
		Subject           string    `json:"subject"`
		InternetMessageID string    `json:"internetMessageId"`
		ReceivedAt        time.Time `json:"receivedDateTime"`
		HasAttachments    bool      `json:"hasAttachments"`
		ParentFolderID    string    `json:"parentFolderId"`
		BodyPreview       string    `json:"bodyPreview"`
		Body              struct {
			ContentType string `json:"contentType"`
			Content     string `json:"content"`
		} `json:"body"`
		From struct {
			EmailAddress struct {
				Address string `json:"address"`
				Name    string `json:"name"`
			} `json:"emailAddress"`
		} `json:"from"`
		ToRecipients []struct {
			EmailAddress struct {
				Address string `json:"address"`
			} `json:"emailAddress"`
		} `json:"toRecipients"`
		Size                   int  `json:"size"`
		IsRead                 bool `json:"isRead"`
		InternetMessageHeaders []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"internetMessageHeaders"`
	}
	if err := c.doJSON(ctx, "GET", u, &raw); err != nil {
		return Message{}, fmt.Errorf("fetchMessage: %w", err)
	}
	m := Message{
		GraphID:           raw.ID,
		Subject:           raw.Subject,
		InternetMessageID: raw.InternetMessageID,
		ReceivedAt:        raw.ReceivedAt,
		HasAttachments:    raw.HasAttachments,
		ParentFolderID:    raw.ParentFolderID,
		BodyPreview:       raw.BodyPreview,
		From:              raw.From.EmailAddress.Address,
	}
	for _, t := range raw.ToRecipients {
		m.To = append(m.To, t.EmailAddress.Address)
	}
	if strings.EqualFold(raw.Body.ContentType, "html") {
		m.HTMLBody = raw.Body.Content
	} else {
		m.TextBody = raw.Body.Content
	}
	if raw.Size > 0 {
		m.SizeBytes = raw.Size
	} else {
		m.SizeBytes = len(raw.Body.Content)
	}
	if raw.IsRead {
		m.Flags = []string{`\Seen`}
	}
	if len(raw.InternetMessageHeaders) > 0 {
		var buf bytes.Buffer
		for _, h := range raw.InternetMessageHeaders {
			buf.WriteString(h.Name)
			buf.WriteString(": ")
			buf.WriteString(h.Value)
			buf.WriteString("\r\n")
		}
		m.HeadersRaw = buf.Bytes()
	}
	return m, nil
}

// ListRecentMessages returns up to top messages, most-recent first, across all folders.
func (c *Client) ListRecentMessages(ctx context.Context, top int) ([]Message, error) {
	q := url.Values{}
	q.Set("$orderby", "receivedDateTime desc")
	q.Set("$top", fmt.Sprintf("%d", top))
	q.Set("$select", "id,subject,internetMessageId,receivedDateTime,parentFolderId,from,toRecipients,bodyPreview,hasAttachments")
	u := strings.TrimRight(c.BaseURL, "/") + "/me/messages?" + q.Encode()
	var raw struct {
		Value []struct {
			ID                string    `json:"id"`
			Subject           string    `json:"subject"`
			InternetMessageID string    `json:"internetMessageId"`
			ReceivedAt        time.Time `json:"receivedDateTime"`
			ParentFolderID    string    `json:"parentFolderId"`
			HasAttachments    bool      `json:"hasAttachments"`
			BodyPreview       string    `json:"bodyPreview"`
			From              struct {
				EmailAddress struct {
					Address string `json:"address"`
				} `json:"emailAddress"`
			} `json:"from"`
			ToRecipients []struct {
				EmailAddress struct {
					Address string `json:"address"`
				} `json:"emailAddress"`
			} `json:"toRecipients"`
		} `json:"value"`
	}
	if err := c.doJSON(ctx, "GET", u, &raw); err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(raw.Value))
	for _, r := range raw.Value {
		m := Message{
			GraphID: r.ID, Subject: r.Subject, InternetMessageID: r.InternetMessageID,
			ReceivedAt: r.ReceivedAt, ParentFolderID: r.ParentFolderID,
			HasAttachments: r.HasAttachments, BodyPreview: r.BodyPreview,
			From: r.From.EmailAddress.Address,
		}
		for _, t := range r.ToRecipients {
			m.To = append(m.To, t.EmailAddress.Address)
		}
		out = append(out, m)
	}
	return out, nil
}
