package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type gmailClient struct {
	token string
	http  *http.Client
}

type gmailHeader = header

type gmailPart struct {
	PartID   string        `json:"partId"`
	MimeType string        `json:"mimeType"`
	Filename string        `json:"filename"`
	Headers  []gmailHeader `json:"headers"`
	Body     gmailBody     `json:"body"`
	Parts    []gmailPart   `json:"parts"`
}

type gmailBody struct {
	AttachmentID string `json:"attachmentId"`
	Size         int    `json:"size"`
	Data         string `json:"data"`
}

type gmailMessage struct {
	ID           string    `json:"id"`
	ThreadID     string    `json:"threadId"`
	LabelIDs     []string  `json:"labelIds"`
	Snippet      string    `json:"snippet"`
	InternalDate string    `json:"internalDate"`
	Payload      gmailPart `json:"payload"`
	SizeEstimate int       `json:"sizeEstimate"`
	HistoryID    string    `json:"historyId"`
	Raw          string    `json:"raw"`
}

type gmailListResponse struct {
	Messages []struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	} `json:"messages"`
	NextPageToken string `json:"nextPageToken"`
}

func (c *gmailClient) Provider() string { return ProviderGmail }

func (c *gmailClient) endpoint(path string) string {
	return strings.TrimRight(gmailAPIBase, "/") + "/users/me/" + strings.TrimLeft(path, "/")
}

func (c *gmailClient) request(ctx context.Context, method, endpoint string, body []byte, out any) error {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Gmail request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Gmail HTTP %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode Gmail response: %w", err)
		}
	}
	return nil
}

func (c *gmailClient) Folders(ctx context.Context) ([]Folder, error) {
	var out struct {
		Labels []struct {
			ID             string `json:"id"`
			Name           string `json:"name"`
			Type           string `json:"type"`
			MessagesUnread int    `json:"messagesUnread"`
			MessagesTotal  int    `json:"messagesTotal"`
		} `json:"labels"`
	}
	if err := c.request(ctx, http.MethodGet, c.endpoint("labels"), nil, &out); err != nil {
		return nil, err
	}
	folders := make([]Folder, 0, len(out.Labels))
	for _, l := range out.Labels {
		folders = append(folders, Folder{
			ID: l.ID, Name: l.Name, Kind: strings.ToLower(l.Type),
			Unread: l.MessagesUnread, Total: l.MessagesTotal,
		})
	}
	return folders, nil
}

func (c *gmailClient) ListMessages(ctx context.Context, folder, query, pageToken string, limit int) (*MessagePage, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := url.Values{}
	q.Set("maxResults", fmt.Sprintf("%d", limit))
	if folder != "" && folder != "all" {
		q.Add("labelIds", folder)
	}
	if strings.TrimSpace(query) != "" {
		q.Set("q", strings.TrimSpace(query))
	}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	var list gmailListResponse
	if err := c.request(ctx, http.MethodGet, c.endpoint("messages")+"?"+q.Encode(), nil, &list); err != nil {
		return nil, err
	}
	page := &MessagePage{Messages: make([]MessageSummary, 0, len(list.Messages)), NextToken: list.NextPageToken}
	for _, item := range list.Messages {
		msg, err := c.metadata(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		if msg.ThreadID == "" {
			msg.ThreadID = item.ThreadID
		}
		if msg.FolderID == "" {
			msg.FolderID = folder
		}
		page.Messages = append(page.Messages, msg)
	}
	return page, nil
}

func (c *gmailClient) metadata(ctx context.Context, id string) (MessageSummary, error) {
	q := url.Values{}
	q.Set("format", "metadata")
	for _, h := range []string{"From", "To", "Cc", "Subject", "Date", "Message-ID"} {
		q.Add("metadataHeaders", h)
	}
	var raw gmailMessage
	if err := c.request(ctx, http.MethodGet, c.endpoint("messages/"+url.PathEscape(id))+"?"+q.Encode(), nil, &raw); err != nil {
		return MessageSummary{}, err
	}
	return gmailSummary(raw), nil
}

func gmailSummary(raw gmailMessage) MessageSummary {
	date := parseMessageDate(headerValue(raw.Payload.Headers, "Date"))
	if date.IsZero() && raw.InternalDate != "" {
		if ms, err := time.ParseDuration(raw.InternalDate + "ms"); err == nil {
			date = time.Unix(0, ms.Nanoseconds())
		}
	}
	return MessageSummary{
		ID:             raw.ID,
		ThreadID:       raw.ThreadID,
		Subject:        headerValue(raw.Payload.Headers, "Subject"),
		From:           headerValue(raw.Payload.Headers, "From"),
		To:             splitAddresses(headerValue(raw.Payload.Headers, "To")),
		CC:             splitAddresses(headerValue(raw.Payload.Headers, "Cc")),
		Date:           date,
		Snippet:        raw.Snippet,
		Unread:         containsString(raw.LabelIDs, "UNREAD"),
		HasAttachments: gmailHasAttachments(raw.Payload),
	}
}

func (c *gmailClient) GetMessage(ctx context.Context, id string) (*Message, error) {
	var raw gmailMessage
	if err := c.request(ctx, http.MethodGet, c.endpoint("messages/"+url.PathEscape(id))+"?format=full", nil, &raw); err != nil {
		return nil, err
	}
	msg := &Message{MessageSummary: gmailSummary(raw)}
	msg.MessageID = headerValue(raw.Payload.Headers, "Message-ID")
	msg.InReplyTo = headerValue(raw.Payload.Headers, "In-Reply-To")
	msg.References = headerValue(raw.Payload.Headers, "References")
	msg.BCC = splitAddresses(headerValue(raw.Payload.Headers, "Bcc"))
	text, html, atts := gmailExtractBody(&raw.Payload)
	msg.Text = truncate(text, BodyLimit)
	msg.HTML = truncate(html, BodyLimit)
	msg.Attachments = atts
	msg.HasAttachments = len(atts) > 0
	return msg, nil
}

func gmailHasAttachments(p gmailPart) bool {
	if strings.TrimSpace(p.Filename) != "" && p.Body.AttachmentID != "" {
		return true
	}
	for _, part := range p.Parts {
		if gmailHasAttachments(part) {
			return true
		}
	}
	return false
}

func gmailExtractBody(p *gmailPart) (string, string, []Attachment) {
	var text, html string
	var atts []Attachment
	var walk func(*gmailPart)
	walk = func(part *gmailPart) {
		if part == nil {
			return
		}
		if strings.TrimSpace(part.Filename) != "" && part.Body.AttachmentID != "" {
			atts = append(atts, Attachment{
				ID: part.Body.AttachmentID, Filename: part.Filename,
				ContentType: part.MimeType, Size: part.Body.Size,
			})
			return
		}
		switch strings.ToLower(part.MimeType) {
		case "text/plain":
			if text == "" && part.Body.Data != "" {
				text = string(decodeGmailData(part.Body.Data))
			}
		case "text/html":
			if html == "" && part.Body.Data != "" {
				html = string(decodeGmailData(part.Body.Data))
			}
		}
		for i := range part.Parts {
			walk(&part.Parts[i])
		}
	}
	walk(p)
	if text == "" && html != "" {
		text = htmlToText(html)
	}
	return text, html, atts
}

func decodeGmailData(data string) []byte {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(data); err == nil {
			return b
		}
	}
	return nil
}

func (c *gmailClient) DownloadAttachment(ctx context.Context, messageID, attachmentID string) (*AttachmentData, error) {
	var msg gmailMessage
	if err := c.request(ctx, http.MethodGet, c.endpoint("messages/"+url.PathEscape(messageID))+"?format=full", nil, &msg); err != nil {
		return nil, err
	}
	var find func(*gmailPart) *gmailPart
	find = func(part *gmailPart) *gmailPart {
		if part == nil {
			return nil
		}
		if part.Body.AttachmentID == attachmentID {
			return part
		}
		for i := range part.Parts {
			if found := find(&part.Parts[i]); found != nil {
				return found
			}
		}
		return nil
	}
	part := find(&msg.Payload)
	if part == nil {
		return nil, ErrNotFound
	}
	if part.Body.Size > AttachmentLimit {
		return nil, ErrAttachmentTooLarge
	}
	var out struct {
		Data string `json:"data"`
		Size int    `json:"size"`
	}
	endpoint := c.endpoint("messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID))
	if err := c.request(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, err
	}
	if out.Size > AttachmentLimit {
		return nil, ErrAttachmentTooLarge
	}
	data := decodeGmailData(out.Data)
	if len(data) > AttachmentLimit {
		return nil, ErrAttachmentTooLarge
	}
	return &AttachmentData{Filename: part.Filename, ContentType: part.MimeType, Data: data}, nil
}

func (c *gmailClient) Send(ctx context.Context, in SendInput) (string, error) {
	raw, err := buildRFC822(in)
	if err != nil {
		return "", err
	}
	payload := map[string]any{"raw": base64.RawURLEncoding.EncodeToString(raw)}
	if strings.TrimSpace(in.ThreadID) != "" {
		payload["threadId"] = strings.TrimSpace(in.ThreadID)
	}
	body, _ := json.Marshal(payload)
	var out struct {
		ID       string `json:"id"`
		ThreadID string `json:"threadId"`
	}
	if err := c.request(ctx, http.MethodPost, c.endpoint("messages/send"), body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

func buildRFC822(in SendInput) ([]byte, error) {
	toAddrs, err := recipientAddresses(in.To)
	if err != nil {
		return nil, err
	}
	if len(toAddrs) == 0 {
		return nil, fmt.Errorf("at least one recipient is required")
	}
	ccAddrs, err := recipientAddresses(in.CC)
	if err != nil {
		return nil, err
	}
	bccAddrs, err := recipientAddresses(in.BCC)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	writeHeader := func(name, value string) error {
		clean, err := cleanHeader(value)
		if err != nil {
			return err
		}
		if clean == "" {
			return nil
		}
		b.WriteString(name)
		b.WriteString(": ")
		b.WriteString(clean)
		b.WriteString("\r\n")
		return nil
	}
	to := strings.Join(toAddrs, ", ")
	cc := strings.Join(ccAddrs, ", ")
	bcc := strings.Join(bccAddrs, ", ")
	subject, err := cleanHeader(in.Subject)
	if err != nil {
		return nil, err
	}
	if err := writeHeader("To", to); err != nil {
		return nil, err
	}
	if err := writeHeader("Cc", cc); err != nil {
		return nil, err
	}
	if err := writeHeader("Bcc", bcc); err != nil {
		return nil, err
	}
	if err := writeHeader("Subject", encodeHeader(subject)); err != nil {
		return nil, err
	}
	if err := writeHeader("Message-ID", "<"+newMessageID()+">"); err != nil {
		return nil, err
	}
	if err := writeHeader("In-Reply-To", in.InReplyTo); err != nil {
		return nil, err
	}
	if err := writeHeader("References", in.References); err != nil {
		return nil, err
	}
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(in.Body, "\r\n", "\n")))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76])
		b.WriteString("\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded)
	b.WriteString("\r\n")
	return []byte(b.String()), nil
}

var gmailTagRE = regexp.MustCompile(`(?is)<[^>]+>`)

func htmlToText(s string) string {
	s = gmailTagRE.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	return strings.Join(strings.Fields(s), " ")
}

func containsString(items []string, want string) bool {
	for _, v := range items {
		if v == want {
			return true
		}
	}
	return false
}
