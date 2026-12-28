package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
)

func TestMailOAuthStartBuildsRedirectAndBindsLoginToUser(t *testing.T) {
	pg := openToolsPG(t)
	suffix := time.Now().UnixNano()
	u, err := pg.CreateUser(db.NewUser{Username: fmt.Sprintf("mail-oauth-%d", suffix)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pg.Exec(`DELETE FROM users WHERE id=$1`, u.ID) }()
	t.Setenv("ARTEX_GMAIL_CLIENT_ID", "test-client-id")
	t.Setenv("ARTEX_GMAIL_CLIENT_SECRET", "")
	t.Setenv("ARTEX_MAIL_PUBLIC_URL", "https://zephyr.example.test")

	s := &Server{m: &Manager{pg: pg}}
	body, _ := json.Marshal(map[string]any{"provider": "gmail", "workspace": "pentest", "mode": "read"})
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/mail/oauth/start", bytes.NewReader(body)), Principal{UserID: u.ID, Username: "tester"})
	rec := httptest.NewRecorder()
	s.pgStartMailOAuth(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	var start struct {
		LoginID      string `json:"login_id"`
		AuthorizeURL string `json:"authorize_url"`
		RedirectURI  string `json:"redirect_uri"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	if start.LoginID == "" || start.RedirectURI != "https://zephyr.example.test/api/mail/oauth/callback/gmail" {
		t.Fatalf("start = %+v", start)
	}
	authorize, err := url.Parse(start.AuthorizeURL)
	if err != nil {
		t.Fatal(err)
	}
	if authorize.Query().Get("client_id") != "test-client-id" || authorize.Query().Get("redirect_uri") != start.RedirectURI {
		t.Fatalf("authorize query = %v", authorize.Query())
	}
	if authorize.Query().Get("state") == "" || authorize.Query().Get("code_challenge") == "" {
		t.Fatal("authorize URL lacks state or PKCE challenge")
	}

	s.mailMu.Lock()
	login := s.mailLogins[start.LoginID]
	s.mailMu.Unlock()
	if login == nil || login.UserID != u.ID || login.Workspace != "pentest" || login.Verifier == "" {
		t.Fatalf("login = %+v", login)
	}

	// Another user cannot read this login's status; it looks expired to them.
	other, err := pg.CreateUser(db.NewUser{Username: fmt.Sprintf("mail-oauth-other-%d", suffix)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pg.Exec(`DELETE FROM users WHERE id=$1`, other.ID) }()
	poll := withPrincipal(httptest.NewRequest(http.MethodGet, "/api/mail/oauth/status/"+start.LoginID, nil), Principal{UserID: other.ID})
	poll.SetPathValue("id", start.LoginID)
	prec := httptest.NewRecorder()
	s.pgPollMailOAuth(prec, poll)
	if prec.Code != http.StatusOK || !bytes.Contains(prec.Body.Bytes(), []byte(`"expired"`)) {
		t.Fatalf("cross-user poll = %d %s", prec.Code, prec.Body.String())
	}
}
