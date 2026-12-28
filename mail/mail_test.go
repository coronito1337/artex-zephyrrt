package mail

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBuildAuthorizeURLGmailUsesPKCEAndOfflineAccess(t *testing.T) {
	u, err := BuildAuthorizeURL(ProviderGmail, Config{ClientID: "client"}, "http://127.0.0.1:8787/api/mail/oauth/callback/gmail", "state-1", "challenge-1", CapabilitySend, "user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	if q.Get("client_id") != "client" || q.Get("state") != "state-1" || q.Get("code_challenge") != "challenge-1" {
		t.Fatalf("authorize query = %v", q)
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" {
		t.Fatalf("PKCE/offline params = %v", q)
	}
	if !strings.Contains(q.Get("scope"), "gmail.send") {
		t.Fatalf("send scope missing: %q", q.Get("scope"))
	}
	if q.Get("login_hint") != "user@example.com" {
		t.Fatalf("login hint = %q", q.Get("login_hint"))
	}
}

func TestCapabilitiesFromScopes(t *testing.T) {
	read := Capabilities(ProviderGmail, []string{"https://www.googleapis.com/auth/gmail.readonly"})
	if !HasRead(read) || HasSend(read) {
		t.Fatalf("gmail read capabilities = %v", read)
	}
	send := Capabilities(ProviderOutlook, []string{"Mail.Read", "Mail.Send"})
	if !HasRead(send) || !HasSend(send) {
		t.Fatalf("outlook capabilities = %v", send)
	}
}

func TestRefreshKeepsOldRefreshTokenWhenProviderRotatesSilently(t *testing.T) {
	oldClient := oauthHTTPClient
	oldURL := googleTokenURL
	t.Cleanup(func() {
		oauthHTTPClient = oldClient
		googleTokenURL = oldURL
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old-refresh" {
			t.Fatalf("refresh form = %v", r.Form)
		}
		_, _ = w.Write([]byte(`{"access_token":"new-access","expires_in":3600,"token_type":"Bearer","scope":"https://www.googleapis.com/auth/gmail.readonly"}`))
	}))
	defer srv.Close()
	googleTokenURL = srv.URL
	oauthHTTPClient = srv.Client()

	tok, err := Refresh(context.Background(), ProviderGmail, Config{ClientID: "id", ClientSecret: "secret"}, "old-refresh")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "new-access" || tok.RefreshToken != "old-refresh" {
		t.Fatalf("refreshed token = %+v", tok)
	}
	if tok.Expired(time.Now()) {
		t.Fatal("fresh token marked expired")
	}
}

func TestGmailBodyExtractsTextAndAttachment(t *testing.T) {
	text := base64.RawURLEncoding.EncodeToString([]byte("verification code 123456"))
	html := base64.RawURLEncoding.EncodeToString([]byte("<p>Hello <b>there</b></p>"))
	part := &gmailPart{
		MimeType: "multipart/mixed",
		Parts: []gmailPart{
			{MimeType: "text/plain", Body: gmailBody{Data: text}},
			{MimeType: "text/html", Body: gmailBody{Data: html}},
			{MimeType: "application/pdf", Filename: "report.pdf", Body: gmailBody{AttachmentID: "att-1", Size: 42}},
		},
	}
	gotText, gotHTML, atts := gmailExtractBody(part)
	if gotText != "verification code 123456" {
		t.Fatalf("text = %q", gotText)
	}
	if !strings.Contains(gotHTML, "<b>there</b>") {
		t.Fatalf("html = %q", gotHTML)
	}
	if len(atts) != 1 || atts[0].ID != "att-1" || atts[0].Filename != "report.pdf" {
		t.Fatalf("attachments = %+v", atts)
	}
}

func TestBuildRFC822RejectsHeaderInjection(t *testing.T) {
	_, err := buildRFC822(SendInput{
		To:      []string{"victim@example.com\r\nBcc: attacker@example.com"},
		Subject: "hello",
		Body:    "body",
	})
	if err == nil {
		t.Fatal("header injection in a recipient was accepted")
	}
	_, err = buildRFC822(SendInput{
		To:      []string{"victim@example.com"},
		Subject: "hello\r\nBcc: attacker@example.com",
		Body:    "body",
	})
	if err == nil {
		t.Fatal("header injection in a subject was accepted")
	}
	raw, err := buildRFC822(SendInput{To: []string{"victim@example.com"}, Subject: "hello", Body: "body"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "To: <victim@example.com>") && !strings.Contains(string(raw), "To: victim@example.com") {
		t.Fatalf("RFC822 missing To header:\n%s", raw)
	}
}

func TestGmailProfileUsesUserInfoInsteadOfGmailAPI(t *testing.T) {
	oldClient := oauthHTTPClient
	oldURL := googleUserInfoURL
	t.Cleanup(func() {
		oauthHTTPClient = oldClient
		googleUserInfoURL = oldURL
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			t.Fatalf("authorization header = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"sub":"google-sub","email":"User@Example.test","email_verified":true}`))
	}))
	defer srv.Close()
	googleUserInfoURL = srv.URL
	oauthHTTPClient = srv.Client()
	info, err := Profile(context.Background(), ProviderGmail, "access")
	if err != nil {
		t.Fatal(err)
	}
	if info.ProviderAccountID != "google-sub" || info.Email != "User@Example.test" {
		t.Fatalf("profile = %+v", info)
	}
}

func TestProviderStatusErrorKeepsProviderMessage(t *testing.T) {
	err := providerStatusError(http.StatusForbidden, []byte(`{"error":{"code":403,"message":"Gmail API has not been used in project 1 before or it is disabled.","status":"PERMISSION_DENIED"}}`))
	if err == nil || !strings.Contains(err.Error(), "Gmail API has not been used") {
		t.Fatalf("provider error = %v", err)
	}
	if errors.Is(err, ErrUnauthorized) {
		t.Fatal("a disabled API was misclassified as an expired token")
	}
	unauth := providerStatusError(http.StatusUnauthorized, []byte(`{"error":{"message":"Invalid Credentials"}}`))
	if !errors.Is(unauth, ErrUnauthorized) || !strings.Contains(unauth.Error(), "Invalid Credentials") {
		t.Fatalf("401 error = %v", unauth)
	}
}

func TestGraphNextLinkIsPinnedToGraphHost(t *testing.T) {
	oldBase := graphAPIBase
	t.Cleanup(func() { graphAPIBase = oldBase })
	graphAPIBase = "https://graph.microsoft.com/v1.0"
	if !allowedGraphNextLink("https://graph.microsoft.com/v1.0/me/messages?$skiptoken=x") {
		t.Fatal("valid Graph next link rejected")
	}
	if allowedGraphNextLink("https://graph.microsoft.com.evil.test/v1.0/me/messages") {
		t.Fatal("foreign host accepted as a Graph next link")
	}
	if allowedGraphNextLink("http://graph.microsoft.com/v1.0/me/messages") {
		t.Fatal("non-HTTPS Graph next link accepted")
	}
}
