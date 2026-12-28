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
	"strconv"
	"strings"
	"time"
)

type outlookClient struct {
	token string
	http  *http.Client
}

type graphEmailAddress struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

type graphRecipient struct {
	EmailAddress graphEmailAddress `json:"emailAddress"`
}

type graphAttachment struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ContentType  string `json:"contentType"`
	Size         int    `json:"size"`
	IsInline     bool   `json:"isInline"`
	ContentBytes string `json:"contentBytes,omitempty"`
}

type graphMessage struct {
	ID                     string            `json:"id"`
	ConversationID         string            `json:"conversationId"`
	Subject                string            `json:"subject"`
	BodyPreview            string            `json:"bodyPreview"`
	ParentFolderID         string            `json:"parentFolderId"`
	WebLink                string            `json:"webLink"`
	ReceivedDateTime       string            `json:"receivedDateTime"`
	IsRead                 bool              `json:"isRead"`
	HasAttachments         bool              `json:"hasAttachments"`
	From                   *graphRecipient   `json:"from"`
	ToRecipients           []graphRecipient  `json:"toRecipients"`
	CCRecipients           []graphRecipient  `json:"ccRecipients"`
	BCCRecipients          []graphRecipient  `json:"bccRecipients"`
	Body                   graphBody         `json:"body"`
	UniqueBody             graphBody         `json:"uniqueBody"`
	InternetMessageHeaders []graphHeader     `json:"internetMessageHeaders"`
	Attachments            []graphAttachment `json:"attachments"`
}

type graphBody struct {
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
}

type graphHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type graphFolder struct {
	ID              string `json:"id"`
	DisplayName     string `json:"displayName"`
	WellKnownName   string `json:"wellKnownName"`
	TotalItemCount  int    `json:"totalItemCount"`
	UnreadItemCount int    `json:"unreadItemCount"`
}

type graphMessageList struct {
	Value    []graphMessage `json:"value"`
	NextLink string         `json:"@odata.nextLink"`
}

func (c *outlookClient) Provider() string { return ProviderOutlook }

func (c *outlookClient) request(ctx context.Context, method, endpoint string, body []byte, out any) error {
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
		return fmt.Errorf("Microsoft Graph request: %w", err)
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
		return fmt.Errorf("Microsoft Graph HTTP %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode Microsoft Graph response: %w", err)
		}
	}
	return nil
}

func (c *outlookClient) Folders(ctx context.Context) ([]Folder, error) {
	q := url.Values{}
	q.Set("$top", "100")
	q.Set("$select", "id,displayName,wellKnownName,totalItemCount,unreadItemCount")
	var out struct {
		Value []graphFolder `json:"value"`
	}
	if err := c.request(ctx, http.MethodGet, strings.TrimRight(graphAPIBase, "/")+"/me/mailFolders?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	folders := make([]Folder, 0, len(out.Value))
	for _, f := range out.Value {
		folders = append(folders, Folder{
			ID: f.ID, Name: f.DisplayName, Kind: f.WellKnownName,
			Unread: f.UnreadItemCount, Total: f.TotalItemCount,
		})
	}
	return folders, nil
}

const graphMessageSelect = "id,conversationId,subject,bodyPreview,parentFolderId,webLink,receivedDateTime,isRead,hasAttachments,from,toRecipients,ccRecipients"

func (c *outlookClient) ListMessages(ctx context.Context, folder, query, pageToken string, limit int) (*MessagePage, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var endpoint string
	if strings.TrimSpace(pageToken) != "" {
		if !allowedGraphNextLink(pageToken) {
			return nil, fmt.Errorf("Microsoft Graph returned an unexpected next link")
		}
		endpoint = pageToken
	} else {
		q := url.Values{}
		q.Set("$top", strconv.Itoa(limit))
		q.Set("$select", graphMessageSelect)
		if strings.TrimSpace(query) != "" {
			// Graph $search takes a KQL phrase. Quoting keeps spaces together.
			q.Set("$search", strconv.Quote(strings.TrimSpace(query)))
		} else {
			q.Set("$orderby", "receivedDateTime desc")
		}
		if folder != "" && folder != "all" {
			endpoint = strings.TrimRight(graphAPIBase, "/") + "/me/mailFolders/" + url.PathEscape(folder) + "/messages?" + q.Encode()
		} else {
			endpoint = strings.TrimRight(graphAPIBase, "/") + "/me/messages?" + q.Encode()
		}
	}
	var out graphMessageList
	if err := c.request(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, err
	}
	page := &MessagePage{Messages: make([]MessageSummary, 0, len(out.Value)), NextToken: out.NextLink}
	for _, m := range out.Value {
		page.Messages = append(page.Messages, graphSummary(m))
	}
	return page, nil
}

func allowedGraphNextLink(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	base, err := url.Parse(graphAPIBase)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
		return false
	}
	return strings.HasPrefix(u.Path, base.Path)
}

func graphSummary(m graphMessage) MessageSummary {
	date, _ := time.Parse(time.RFC3339, m.ReceivedDateTime)
	s := MessageSummary{
		ID: m.ID, ThreadID: m.ConversationID, Subject: m.Subject,
		To: graphAddresses(m.ToRecipients), CC: graphAddresses(m.CCRecipients),
		Date: date, Snippet: m.BodyPreview, Unread: !m.IsRead,
		HasAttachments: m.HasAttachments, FolderID: m.ParentFolderID, WebLink: m.WebLink,
	}
	if m.From != nil {
		s.From = formatGraphAddress(m.From.EmailAddress)
	}
	return s
}

func (c *outlookClient) GetMessage(ctx context.Context, id string) (*Message, error) {
	q := url.Values{}
	q.Set("$select", "id,conversationId,subject,bodyPreview,parentFolderId,webLink,receivedDateTime,isRead,hasAttachments,from,toRecipients,ccRecipients,bccRecipients,body,uniqueBody,internetMessageHeaders")
	endpoint := strings.TrimRight(graphAPIBase, "/") + "/me/messages/" + url.PathEscape(id) + "?" + q.Encode()
	var raw graphMessage
	if err := c.request(ctx, http.MethodGet, endpoint, nil, &raw); err != nil {
		return nil, err
	}
	msg := &Message{MessageSummary: graphSummary(raw)}
	msg.BCC = graphAddresses(raw.BCCRecipients)
	msg.MessageID = graphHeaderValue(raw.InternetMessageHeaders, "Message-ID")
	msg.InReplyTo = graphHeaderValue(raw.InternetMessageHeaders, "In-Reply-To")
	msg.References = graphHeaderValue(raw.InternetMessageHeaders, "References")
	body := raw.Body
	if body.Content == "" {
		body = raw.UniqueBody
	}
	if strings.EqualFold(body.ContentType, "html") {
		msg.HTML = truncate(body.Content, BodyLimit)
		msg.Text = truncate(htmlToText(body.Content), BodyLimit)
	} else {
		msg.Text = truncate(body.Content, BodyLimit)
	}
	atts, err := c.attachments(ctx, id)
	if err != nil {
		return nil, err
	}
	msg.Attachments = atts
	msg.HasAttachments = len(atts) > 0
	return msg, nil
}

func (c *outlookClient) attachments(ctx context.Context, messageID string) ([]Attachment, error) {
	q := url.Values{}
	q.Set("$select", "id,name,contentType,size,isInline")
	endpoint := strings.TrimRight(graphAPIBase, "/") + "/me/messages/" + url.PathEscape(messageID) + "/attachments?" + q.Encode()
	var out struct {
		Value []graphAttachment `json:"value"`
	}
	if err := c.request(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, err
	}
	atts := make([]Attachment, 0, len(out.Value))
	for _, a := range out.Value {
		if a.IsInline {
			continue
		}
		atts = append(atts, Attachment{ID: a.ID, Filename: a.Name, ContentType: a.ContentType, Size: a.Size})
	}
	return atts, nil
}

func (c *outlookClient) DownloadAttachment(ctx context.Context, messageID, attachmentID string) (*AttachmentData, error) {
	endpoint := strings.TrimRight(graphAPIBase, "/") + "/me/messages/" + url.PathEscape(messageID) + "/attachments/" + url.PathEscape(attachmentID)
	var out graphAttachment
	if err := c.request(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, err
	}
	if out.Size > AttachmentLimit {
		return nil, ErrAttachmentTooLarge
	}
	if out.ContentBytes == "" {
		return nil, fmt.Errorf("attachment is not a file attachment")
	}
	data, err := base64.StdEncoding.DecodeString(out.ContentBytes)
	if err != nil {
		return nil, err
	}
	if len(data) > AttachmentLimit {
		return nil, ErrAttachmentTooLarge
	}
	return &AttachmentData{Filename: out.Name, ContentType: out.ContentType, Data: data}, nil
}

func (c *outlookClient) Send(ctx context.Context, in SendInput) (string, error) {
	if len(validEmailList(in.To)) == 0 {
		return "", fmt.Errorf("at least one recipient is required")
	}
	subject, err := cleanHeader(in.Subject)
	if err != nil {
		return "", err
	}
	to, err := graphRecipients(in.To)
	if err != nil {
		return "", err
	}
	cc, err := graphRecipients(in.CC)
	if err != nil {
		return "", err
	}
	bcc, err := graphRecipients(in.BCC)
	if err != nil {
		return "", err
	}
	message := map[string]any{
		"subject": subject,
		"body": map[string]any{
			"contentType": "Text",
			"content":     in.Body,
		},
		"toRecipients": to,
	}
	if len(cc) > 0 {
		message["ccRecipients"] = cc
	}
	if len(bcc) > 0 {
		message["bccRecipients"] = bcc
	}
	payload, _ := json.Marshal(map[string]any{"message": message, "saveToSentItems": true})
	endpoint := strings.TrimRight(graphAPIBase, "/") + "/me/sendMail"
	if err := c.request(ctx, http.MethodPost, endpoint, payload, nil); err != nil {
		return "", err
	}
	return "", nil
}

func graphAddresses(in []graphRecipient) []string {
	out := make([]string, 0, len(in))
	for _, r := range in {
		if v := formatGraphAddress(r.EmailAddress); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func formatGraphAddress(a graphEmailAddress) string {
	if strings.TrimSpace(a.Address) == "" {
		return ""
	}
	if strings.TrimSpace(a.Name) == "" {
		return strings.TrimSpace(a.Address)
	}
	return fmt.Sprintf("%s <%s>", strings.TrimSpace(a.Name), strings.TrimSpace(a.Address))
}

func graphRecipients(in []string) ([]map[string]any, error) {
	addresses, err := recipientAddresses(in)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(addresses))
	for _, addr := range addresses {
		out = append(out, map[string]any{"emailAddress": map[string]string{"address": addr}})
	}
	return out, nil
}

func graphHeaderValue(headers []graphHeader, name string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}
