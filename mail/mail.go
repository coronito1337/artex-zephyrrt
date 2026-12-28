// Package mail provides the provider-neutral mailbox layer used by the server
// and the agent tools. It talks only to fixed Gmail/Microsoft endpoints; message
// content never influences a request URL.
package mail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	stdmail "net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	ProviderGmail   = "gmail"
	ProviderOutlook = "outlook"

	WorkspacePentest = "pentest"
	WorkspaceBounty  = "bounty"

	CapabilityRead = "read"
	CapabilitySend = "send"

	// BodyLimit caps a single message body returned to an operator or model.
	BodyLimit = 512 << 10
	// AttachmentLimit is the largest attachment this package will fetch into
	// memory. Larger files need the provider's own client.
	AttachmentLimit = 20 << 20
)

var (
	ErrUnauthorized       = errors.New("mail provider rejected the access token")
	ErrNotFound           = errors.New("mail item not found")
	ErrAttachmentTooLarge = errors.New("mail attachment is larger than the configured limit")
	ErrNoRefreshToken     = errors.New("mail account has no refresh token")
)

// Config is the deployment's OAuth client registration for one provider.
type Config struct {
	ClientID     string
	ClientSecret string
	Tenant       string
}

// Token is the sealed token bundle stored under a mailbox's token_ref.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
}

func (t Token) Expired(now time.Time) bool {
	return t.AccessToken == "" || (!t.Expiry.IsZero() && now.Add(2*time.Minute).After(t.Expiry))
}

// AccountInfo identifies the mailbox behind an access token.
type AccountInfo struct {
	ProviderAccountID string
	Email             string
	DisplayName       string
}

type Folder struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind,omitempty"`
	Unread int    `json:"unread,omitempty"`
	Total  int    `json:"total,omitempty"`
}

type MessageSummary struct {
	ID             string    `json:"id"`
	ThreadID       string    `json:"thread_id,omitempty"`
	Subject        string    `json:"subject"`
	From           string    `json:"from"`
	To             []string  `json:"to,omitempty"`
	CC             []string  `json:"cc,omitempty"`
	Date           time.Time `json:"date"`
	Snippet        string    `json:"snippet,omitempty"`
	Unread         bool      `json:"unread"`
	HasAttachments bool      `json:"has_attachments"`
	FolderID       string    `json:"folder_id,omitempty"`
	WebLink        string    `json:"web_link,omitempty"`
}

type Attachment struct {
	ID          string `json:"id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
}

type Message struct {
	MessageSummary
	BCC         []string     `json:"bcc,omitempty"`
	MessageID   string       `json:"message_id,omitempty"`
	InReplyTo   string       `json:"in_reply_to,omitempty"`
	References  string       `json:"references,omitempty"`
	Text        string       `json:"text,omitempty"`
	HTML        string       `json:"html,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

type SendInput struct {
	To         []string
	CC         []string
	BCC        []string
	Subject    string
	Body       string
	InReplyTo  string
	References string
	ThreadID   string
}

type MessagePage struct {
	Messages  []MessageSummary `json:"messages"`
	NextToken string           `json:"next_token,omitempty"`
}

type AttachmentData struct {
	Filename    string
	ContentType string
	Data        []byte
}

// Client is the subset of provider operations the API and agent tools need.
type Client interface {
	Provider() string
	Folders(ctx context.Context) ([]Folder, error)
	ListMessages(ctx context.Context, folder, query, pageToken string, limit int) (*MessagePage, error)
	GetMessage(ctx context.Context, id string) (*Message, error)
	DownloadAttachment(ctx context.Context, messageID, attachmentID string) (*AttachmentData, error)
	Send(ctx context.Context, in SendInput) (string, error)
}

var (
	googleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	googleRevokeURL   = "https://oauth2.googleapis.com/revoke"
	googleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
	gmailAPIBase      = "https://gmail.googleapis.com/gmail/v1"
	microsoftAuthURL  = "https://login.microsoftonline.com"
	graphAPIBase      = "https://graph.microsoft.com/v1.0"

	oauthHTTPClient = &http.Client{Timeout: 30 * time.Second}
)

func NormalizeProvider(provider string) string {
	return strings.ToLower(strings.TrimSpace(provider))
}

func NormalizeWorkspace(workspace string) string {
	return strings.ToLower(strings.TrimSpace(workspace))
}

// ScopesForMode returns the least-privilege scopes for a connection.
func ScopesForMode(provider, mode string) []string {
	switch NormalizeProvider(provider) {
	case ProviderGmail:
		scopes := []string{"openid", "email", "profile", "https://www.googleapis.com/auth/gmail.readonly"}
		if mode == CapabilitySend {
			scopes = append(scopes, "https://www.googleapis.com/auth/gmail.send")
		}
		return scopes
	case ProviderOutlook:
		scopes := []string{"openid", "email", "profile", "offline_access", "User.Read", "Mail.Read"}
		if mode == CapabilitySend {
			scopes = append(scopes, "Mail.Send")
		}
		return scopes
	}
	return nil
}

// Capabilities derives the workspace-facing capabilities from granted scopes.
func Capabilities(provider string, scopes []string) []string {
	joined := " " + strings.ToLower(strings.Join(scopes, " ")) + " "
	caps := []string{}
	switch NormalizeProvider(provider) {
	case ProviderGmail:
		if strings.Contains(joined, "gmail.readonly") || strings.Contains(joined, "gmail.modify") || strings.Contains(joined, "gmail.metadata") {
			caps = append(caps, CapabilityRead)
		}
		if strings.Contains(joined, "gmail.send") || strings.Contains(joined, "gmail.compose") || strings.Contains(joined, "gmail.modify") {
			caps = append(caps, CapabilitySend)
		}
	case ProviderOutlook:
		if strings.Contains(joined, "mail.read") || strings.Contains(joined, "mail.readwrite") {
			caps = append(caps, CapabilityRead)
		}
		if strings.Contains(joined, "mail.send") || strings.Contains(joined, "mail.readwrite") {
			caps = append(caps, CapabilitySend)
		}
	}
	return caps
}

func hasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

// HasRead reports whether a mailbox can be read.
func HasRead(caps []string) bool { return hasCapability(caps, CapabilityRead) }

// HasSend reports whether a mailbox can send.
func HasSend(caps []string) bool { return hasCapability(caps, CapabilitySend) }

// BuildAuthorizeURL builds the browser URL for an authorization-code + PKCE
// login. state and challenge are server-generated.
func BuildAuthorizeURL(provider string, cfg Config, redirectURI, state, challenge, mode, loginHint string) (string, error) {
	provider = NormalizeProvider(provider)
	scopes := ScopesForMode(provider, mode)
	if len(scopes) == 0 {
		return "", errors.New("unknown mail provider")
	}
	q := url.Values{}
	q.Set("client_id", cfg.ClientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if loginHint != "" {
		q.Set("login_hint", loginHint)
	}
	switch provider {
	case ProviderGmail:
		q.Set("access_type", "offline")
		// Force consent so a refresh token is returned on first connect and on
		// a scope upgrade. The provider session still skips the password prompt.
		q.Set("prompt", "consent")
		return googleAuthURL + "?" + q.Encode(), nil
	case ProviderOutlook:
		tenant := strings.TrimSpace(cfg.Tenant)
		if tenant == "" {
			tenant = "common"
		}
		q.Set("response_mode", "query")
		q.Set("prompt", "select_account")
		return strings.TrimRight(microsoftAuthURL, "/") + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/authorize?" + q.Encode(), nil
	}
	return "", errors.New("unknown mail provider")
}

// ExchangeCode exchanges a callback code for tokens using PKCE. The client
// secret is optional: desktop/public clients use PKCE alone.
func ExchangeCode(ctx context.Context, provider string, cfg Config, redirectURI, code, verifier string) (*Token, error) {
	provider = NormalizeProvider(provider)
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", cfg.ClientID)
	form.Set("code_verifier", verifier)
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	switch provider {
	case ProviderGmail:
		return postToken(ctx, googleTokenURL, form)
	case ProviderOutlook:
		tenant := strings.TrimSpace(cfg.Tenant)
		if tenant == "" {
			tenant = "common"
		}
		return postToken(ctx, strings.TrimRight(microsoftAuthURL, "/")+"/"+url.PathEscape(tenant)+"/oauth2/v2.0/token", form)
	}
	return nil, errors.New("unknown mail provider")
}

// Refresh exchanges a refresh token. Outlook may rotate the refresh token; the
// returned bundle always contains a usable refresh token.
func Refresh(ctx context.Context, provider string, cfg Config, refreshToken string) (*Token, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, ErrNoRefreshToken
	}
	provider = NormalizeProvider(provider)
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", cfg.ClientID)
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	var endpoint string
	switch provider {
	case ProviderGmail:
		endpoint = googleTokenURL
	case ProviderOutlook:
		tenant := strings.TrimSpace(cfg.Tenant)
		if tenant == "" {
			tenant = "common"
		}
		endpoint = strings.TrimRight(microsoftAuthURL, "/") + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/token"
	default:
		return nil, errors.New("unknown mail provider")
	}
	tok, err := postToken(ctx, endpoint, form)
	if err != nil {
		return nil, err
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = refreshToken
	}
	return tok, nil
}

func postToken(ctx context.Context, endpoint string, form url.Values) (*Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mail token endpoint: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var raw struct {
		AccessToken      string `json:"access_token"`
		RefreshToken     string `json:"refresh_token"`
		TokenType        string `json:"token_type"`
		Scope            string `json:"scope"`
		ExpiresIn        int64  `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &raw)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || raw.Error != "" || raw.AccessToken == "" {
		msg := strings.TrimSpace(raw.ErrorDescription)
		if msg == "" {
			msg = strings.TrimSpace(raw.Error)
		}
		if msg == "" {
			msg = "mail token exchange failed"
		}
		return nil, fmt.Errorf("%s (HTTP %d)", msg, resp.StatusCode)
	}
	tok := &Token{AccessToken: raw.AccessToken, RefreshToken: raw.RefreshToken, TokenType: raw.TokenType, Scope: raw.Scope}
	if raw.ExpiresIn > 0 {
		tok.Expiry = time.Now().Add(time.Duration(raw.ExpiresIn) * time.Second)
	}
	return tok, nil
}

// Profile reads the stable provider account id and address.
func Profile(ctx context.Context, provider, accessToken string) (*AccountInfo, error) {
	switch NormalizeProvider(provider) {
	case ProviderGmail:
		// The OIDC userinfo endpoint identifies the account with the basic
		// openid/email scopes. Reading Gmail itself is validated separately, so a
		// disabled Gmail API does not lose a token that was just granted.
		var out struct {
			Sub           string `json:"sub"`
			Email         string `json:"email"`
			EmailVerified bool   `json:"email_verified"`
			Name          string `json:"name"`
		}
		if err := getJSON(ctx, googleUserInfoURL, accessToken, &out); err != nil {
			return nil, err
		}
		if strings.TrimSpace(out.Email) == "" {
			return nil, errors.New("Google did not return an email address")
		}
		id := strings.TrimSpace(out.Sub)
		if id == "" {
			id = strings.ToLower(out.Email)
		}
		return &AccountInfo{ProviderAccountID: id, Email: out.Email, DisplayName: out.Name}, nil
	case ProviderOutlook:
		var out struct {
			ID                string `json:"id"`
			Mail              string `json:"mail"`
			UserPrincipalName string `json:"userPrincipalName"`
			DisplayName       string `json:"displayName"`
		}
		if err := getJSON(ctx, strings.TrimRight(graphAPIBase, "/")+"/me?$select=id,mail,userPrincipalName,displayName", accessToken, &out); err != nil {
			return nil, err
		}
		email := strings.TrimSpace(out.Mail)
		if email == "" {
			email = strings.TrimSpace(out.UserPrincipalName)
		}
		if out.ID == "" || email == "" {
			return nil, errors.New("Microsoft Graph did not return an account identity")
		}
		return &AccountInfo{ProviderAccountID: out.ID, Email: email, DisplayName: out.DisplayName}, nil
	}
	return nil, errors.New("unknown mail provider")
}

// RevokeBestEffort revokes a Google token. Microsoft has no equivalent token
// endpoint, so the local sealed token is simply deleted there.
func RevokeBestEffort(ctx context.Context, provider, token string) {
	if NormalizeProvider(provider) != ProviderGmail || strings.TrimSpace(token) == "" {
		return
	}
	form := url.Values{"token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleRevokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if resp, err := oauthHTTPClient.Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

// NewClient builds the provider API client for an access token.
func NewClient(provider, accessToken string) (Client, error) {
	switch NormalizeProvider(provider) {
	case ProviderGmail:
		return &gmailClient{token: accessToken, http: oauthHTTPClient}, nil
	case ProviderOutlook:
		return &outlookClient{token: accessToken, http: oauthHTTPClient}, nil
	}
	return nil, errors.New("unknown mail provider")
}

func getJSON(ctx context.Context, endpoint, accessToken string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("mail provider request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providerStatusError(resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode mail provider response: %w", err)
	}
	return nil
}

// providerStatusError keeps the provider's own message (for example "Gmail API
// has not been used in project ... or it is disabled") so the operator can fix
// the OAuth project. It never includes a request header or token.
func providerStatusError(status int, body []byte) error {
	message := providerMessage(body)
	if message == "" {
		message = fmt.Sprintf("mail provider HTTP %d", status)
	}
	if status == http.StatusUnauthorized {
		return fmt.Errorf("%w: %s", ErrUnauthorized, message)
	}
	return errors.New(message)
}

func providerMessage(body []byte) string {
	var out struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
		ErrorDescription string `json:"error_description"`
		Message          string `json:"message"`
	}
	if json.Unmarshal(body, &out) == nil {
		for _, s := range []string{out.Error.Message, out.ErrorDescription, out.Message} {
			if strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return truncate(strings.TrimSpace(string(body)), 300)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

type header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func headerValue(headers []header, name string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func splitAddresses(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parser := newAddressParser()
	addrs, err := parser.ParseList(raw)
	if err != nil {
		return []string{strings.TrimSpace(raw)}
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out
}

func validEmailList(in []string) []string {
	addrs, err := parseRecipientList(in)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.String())
	}
	return out
}

func parseRecipientList(in []string) ([]*stdmail.Address, error) {
	out := make([]*stdmail.Address, 0, len(in))
	for _, raw := range in {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.ContainsAny(part, "\r\n") {
				return nil, errors.New("recipient address must not contain line breaks")
			}
			a, err := stdmail.ParseAddress(part)
			if err != nil || a.Address == "" {
				return nil, fmt.Errorf("invalid recipient address %q", part)
			}
			out = append(out, a)
		}
	}
	return out, nil
}

func recipientAddresses(in []string) ([]string, error) {
	addrs, err := parseRecipientList(in)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, a.Address)
	}
	return out, nil
}

type addressParser interface {
	ParseList(string) ([]*stdmail.Address, error)
}

func newAddressParser() addressParser { return &stdmail.AddressParser{} }

func cleanHeader(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", errors.New("mail headers must not contain line breaks")
	}
	return strings.TrimSpace(value), nil
}

func encodeHeader(value string) string {
	return mime.QEncoding.Encode("utf-8", value)
}

func newMessageID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("zephyr-%d@localhost", time.Now().UnixNano())
	}
	return fmt.Sprintf("zephyr-%x@zephyr.local", b[:])
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// PKCEVerifier returns a new high-entropy PKCE verifier and its S256 challenge.
func PKCEVerifier() (string, string, error) {
	var b [48]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	v := base64.RawURLEncoding.EncodeToString(b[:])
	return v, pkceChallenge(v), nil
}

func parseMessageDate(value string) time.Time {
	if strings.TrimSpace(value) == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t
		}
	}
	return time.Time{}
}

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return n
}
