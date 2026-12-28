package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	mailx "github.com/Autumn-27/artex/mail"
)

const (
	settingMailGmailClientID       = "mail.gmail.client_id"
	settingMailGmailClientSecret   = "mail.gmail.client_secret_ref"
	settingMailOutlookClientID     = "mail.outlook.client_id"
	settingMailOutlookClientSecret = "mail.outlook.client_secret_ref"
	settingMailOutlookTenant       = "mail.outlook.tenant"
	settingMailPublicBaseURL       = "mail.public_base_url"

	mailLoginTTL = 15 * time.Minute
)

// mailLogin is one in-flight OAuth login. It never contains a token; only the
// callback exchange holds the token long enough to seal it.
type mailLogin struct {
	ID               string
	State            string
	UserID           int64
	Workspace        string
	Provider         string
	Mode             string
	Label            string
	LoginHint        string
	AccountID        int64
	RedirectURI      string
	Config           mailx.Config
	Scopes           []string
	Verifier         string
	CreatedAt        time.Time
	ExpiresAt        time.Time
	Status           string // "" pending | authorized | denied | expired | error
	AccountMailboxID int64
	Error            string
}

func mailUserID(r *http.Request) (int64, bool) {
	p, ok := requestPrincipal(r)
	if !ok || p.UserID <= 0 {
		return 0, false
	}
	return p.UserID, true
}

func newMailRandom(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func mailProviderFromString(provider string) (string, bool) {
	p := mailx.NormalizeProvider(provider)
	return p, p == mailx.ProviderGmail || p == mailx.ProviderOutlook
}

func mailWorkspaceFromString(workspace string) (string, bool) {
	w := mailx.NormalizeWorkspace(workspace)
	return w, w == mailx.WorkspacePentest || w == mailx.WorkspaceBounty
}

// mailProviderConfig returns the OAuth client registration. Environment
// variables win over saved settings so a container deployment can rotate a
// secret without writing it through the UI.
func mailProviderConfig(ctx context.Context, pg *db.DB, provider string) (mailx.Config, string, bool) {
	var cfg mailx.Config
	provider = mailx.NormalizeProvider(provider)
	if pg != nil {
		switch provider {
		case mailx.ProviderGmail:
			cfg.ClientID, _ = settingValue(ctx, pg, settingMailGmailClientID)
			if ref, _ := settingValue(ctx, pg, settingMailGmailClientSecret); ref != "" {
				if raw, err := pg.GetBlob(ctx, ref); err == nil {
					cfg.ClientSecret = string(raw)
				}
			}
		case mailx.ProviderOutlook:
			cfg.ClientID, _ = settingValue(ctx, pg, settingMailOutlookClientID)
			cfg.Tenant, _ = settingValue(ctx, pg, settingMailOutlookTenant)
			if ref, _ := settingValue(ctx, pg, settingMailOutlookClientSecret); ref != "" {
				if raw, err := pg.GetBlob(ctx, ref); err == nil {
					cfg.ClientSecret = string(raw)
				}
			}
		}
	}
	source := "settings"
	if strings.TrimSpace(cfg.ClientID) != "" || strings.TrimSpace(cfg.ClientSecret) != "" {
		source = "settings"
	} else {
		source = "none"
	}
	envID, envSecret, envTenant := "", "", ""
	switch provider {
	case mailx.ProviderGmail:
		envID = strings.TrimSpace(os.Getenv("ARTEX_GMAIL_CLIENT_ID"))
		envSecret = strings.TrimSpace(os.Getenv("ARTEX_GMAIL_CLIENT_SECRET"))
	case mailx.ProviderOutlook:
		envID = strings.TrimSpace(os.Getenv("ARTEX_OUTLOOK_CLIENT_ID"))
		envSecret = strings.TrimSpace(os.Getenv("ARTEX_OUTLOOK_CLIENT_SECRET"))
		envTenant = strings.TrimSpace(os.Getenv("ARTEX_OUTLOOK_TENANT"))
	}
	if envID != "" || envSecret != "" || envTenant != "" {
		source = "environment"
		if envID != "" {
			cfg.ClientID = envID
		}
		if envSecret != "" {
			cfg.ClientSecret = envSecret
		}
		if envTenant != "" {
			cfg.Tenant = envTenant
		}
	}
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.Tenant = strings.TrimSpace(cfg.Tenant)
	if cfg.Tenant == "" {
		cfg.Tenant = "common"
	}
	return cfg, source, cfg.ClientID != ""
}

func settingValue(ctx context.Context, pg *db.DB, key string) (string, bool) {
	if pg == nil {
		return "", false
	}
	v, ok, err := pg.GetSetting(key)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(v), ok
}

func validMailBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("public base URL must be an absolute http(s) URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("public base URL must use http or https")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", errors.New("public base URL must not contain credentials, a query or a fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return strings.TrimRight(u.String(), "/"), nil
}

// mailPublicBaseURL resolves the externally visible origin used in OAuth
// redirect URIs. A configured value wins; otherwise the browser's Origin is
// used (same-origin API calls carry it), then the request Host.
func (s *Server) mailPublicBaseURL(r *http.Request) string {
	if v := strings.TrimSpace(os.Getenv("ARTEX_MAIL_PUBLIC_URL")); v != "" {
		if normalized, err := validMailBaseURL(v); err == nil && normalized != "" {
			return normalized
		}
	}
	if s.m != nil && s.m.pg != nil {
		if v, _ := settingValue(r.Context(), s.m.pg, settingMailPublicBaseURL); v != "" {
			if normalized, err := validMailBaseURL(v); err == nil && normalized != "" {
				return normalized
			}
		}
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != "null" {
		if normalized, err := validMailBaseURL(origin); err == nil && normalized != "" {
			return normalized
		}
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); proto == "https" {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1:8787"
	}
	return scheme + "://" + host
}

func mailRedirectURI(base, provider string) string {
	return strings.TrimRight(base, "/") + "/api/mail/oauth/callback/" + provider
}

func (s *Server) pgMailConfig(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	base := s.mailPublicBaseURL(r)
	type providerView struct {
		Provider    string `json:"provider"`
		ClientID    string `json:"client_id"`
		Configured  bool   `json:"configured"`
		SecretSet   bool   `json:"secret_set"`
		Source      string `json:"source"`
		Tenant      string `json:"tenant,omitempty"`
		RedirectURI string `json:"redirect_uri"`
		EnvClientID bool   `json:"env_client_id,omitempty"`
		EnvSecret   bool   `json:"env_secret,omitempty"`
	}
	out := []providerView{}
	for _, provider := range []string{mailx.ProviderGmail, mailx.ProviderOutlook} {
		cfg, source, configured := mailProviderConfig(r.Context(), pg, provider)
		v := providerView{
			Provider: provider, ClientID: cfg.ClientID, Configured: configured,
			SecretSet: cfg.ClientSecret != "", Source: source,
			RedirectURI: mailRedirectURI(base, provider),
		}
		if provider == mailx.ProviderOutlook {
			v.Tenant = cfg.Tenant
			v.EnvClientID = strings.TrimSpace(os.Getenv("ARTEX_OUTLOOK_CLIENT_ID")) != ""
			v.EnvSecret = strings.TrimSpace(os.Getenv("ARTEX_OUTLOOK_CLIENT_SECRET")) != ""
		} else {
			v.EnvClientID = strings.TrimSpace(os.Getenv("ARTEX_GMAIL_CLIENT_ID")) != ""
			v.EnvSecret = strings.TrimSpace(os.Getenv("ARTEX_GMAIL_CLIENT_SECRET")) != ""
		}
		out = append(out, v)
	}
	writeJSON(w, 200, map[string]any{
		"public_base_url":     base,
		"public_base_url_env": strings.TrimSpace(os.Getenv("ARTEX_MAIL_PUBLIC_URL")) != "",
		"providers":           out,
	})
}

type mailProviderSave struct {
	ClientID     *string `json:"client_id"`
	ClientSecret *string `json:"client_secret"`
	Tenant       *string `json:"tenant"`
}

func (s *Server) pgSaveMailConfig(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		PublicBaseURL *string           `json:"public_base_url"`
		Gmail         *mailProviderSave `json:"gmail"`
		Outlook       *mailProviderSave `json:"outlook"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.PublicBaseURL != nil {
		value, err := validMailBaseURL(*req.PublicBaseURL)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if err := pg.SetSetting(settingMailPublicBaseURL, value); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	type saveProvider struct {
		provider  string
		body      *mailProviderSave
		idKey     string
		secretKey string
		tenantKey string
	}
	for _, sp := range []saveProvider{
		{mailx.ProviderGmail, req.Gmail, settingMailGmailClientID, settingMailGmailClientSecret, ""},
		{mailx.ProviderOutlook, req.Outlook, settingMailOutlookClientID, settingMailOutlookClientSecret, settingMailOutlookTenant},
	} {
		if sp.body == nil {
			continue
		}
		if sp.body.ClientID != nil {
			value := strings.TrimSpace(*sp.body.ClientID)
			if len(value) > 256 || strings.ContainsAny(value, "\r\n") {
				writeErr(w, 400, "client ID contains an invalid character")
				return
			}
			if err := pg.SetSetting(sp.idKey, value); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		if sp.tenantKey != "" && sp.body.Tenant != nil {
			tenant := strings.TrimSpace(*sp.body.Tenant)
			if tenant == "" {
				tenant = "common"
			}
			if len(tenant) > 120 || strings.ContainsAny(tenant, "/\\\r\n") {
				writeErr(w, 400, "tenant must be common, consumers, organizations or a tenant id")
				return
			}
			if err := pg.SetSetting(sp.tenantKey, tenant); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		if sp.body.ClientSecret != nil {
			oldRef, _ := settingValue(r.Context(), pg, sp.secretKey)
			secret := strings.TrimSpace(*sp.body.ClientSecret)
			if secret == "" {
				if err := pg.SetSetting(sp.secretKey, ""); err != nil {
					writeErr(w, 500, err.Error())
					return
				}
				if oldRef != "" {
					_ = pg.DeleteBlob(r.Context(), oldRef)
				}
				continue
			}
			ref, err := newMailRandom(16)
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			ref = "mail-oauth-secret-" + ref
			if _, _, err := pg.PutBlob(r.Context(), ref, "mail_oauth_secret", []byte(secret)); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			if err := pg.SetSetting(sp.secretKey, ref); err != nil {
				_ = pg.DeleteBlob(r.Context(), ref)
				writeErr(w, 500, err.Error())
				return
			}
			if oldRef != "" && oldRef != ref {
				_ = pg.DeleteBlob(r.Context(), oldRef)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pruneMailLoginsLocked() {
	now := time.Now()
	for id, login := range s.mailLogins {
		if now.After(login.ExpiresAt.Add(5 * time.Minute)) {
			delete(s.mailLogins, id)
		}
	}
	if len(s.mailLogins) > 256 {
		for id := range s.mailLogins {
			delete(s.mailLogins, id)
			if len(s.mailLogins) <= 128 {
				break
			}
		}
	}
}

func (s *Server) pgStartMailOAuth(w http.ResponseWriter, r *http.Request) {
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Provider  string `json:"provider"`
		Workspace string `json:"workspace"`
		Mode      string `json:"mode"`
		Label     string `json:"label"`
		AccountID int64  `json:"account_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	provider, ok := mailProviderFromString(req.Provider)
	if !ok {
		writeErr(w, 400, "provider must be gmail or outlook")
		return
	}
	workspace, ok := mailWorkspaceFromString(req.Workspace)
	if !ok {
		writeErr(w, 400, "workspace must be pentest or bounty")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = mailx.CapabilityRead
	}
	if mode != mailx.CapabilityRead && mode != mailx.CapabilitySend {
		writeErr(w, 400, "mode must be read or send")
		return
	}
	cfg, _, configured := mailProviderConfig(r.Context(), pg, provider)
	if !configured {
		writeErr(w, 400, "OAuth client is not configured for "+provider)
		return
	}
	loginHint := ""
	accountID := int64(0)
	if req.AccountID > 0 {
		m, err := s.m.pg.MailboxForUser(r.Context(), req.AccountID, userID)
		if err != nil {
			writeErr(w, 404, "mailbox not found")
			return
		}
		if m.Provider != provider || m.Workspace != workspace {
			writeErr(w, 400, "reconnect must keep the mailbox provider and workspace")
			return
		}
		accountID = m.ID
		loginHint = m.EmailAddress
	}
	if len(strings.TrimSpace(req.Label)) > 100 {
		writeErr(w, 400, "label is too long")
		return
	}
	state, err := newMailRandom(32)
	if err != nil {
		writeErr(w, 500, "could not start a login")
		return
	}
	loginID, err := newMailRandom(16)
	if err != nil {
		writeErr(w, 500, "could not start a login")
		return
	}
	verifier, challenge, err := mailx.PKCEVerifier()
	if err != nil {
		writeErr(w, 500, "could not start a login")
		return
	}
	base := s.mailPublicBaseURL(r)
	redirect := mailRedirectURI(base, provider)
	scopes := mailx.ScopesForMode(provider, mode)
	authorize, err := mailx.BuildAuthorizeURL(provider, cfg, redirect, state, challenge, mode, loginHint)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	login := &mailLogin{
		ID: loginID, State: state, UserID: userID, Workspace: workspace, Provider: provider,
		Mode: mode, Label: strings.TrimSpace(req.Label), LoginHint: loginHint, AccountID: accountID,
		RedirectURI: redirect, Config: cfg, Scopes: scopes, Verifier: verifier,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(mailLoginTTL),
	}
	s.mailMu.Lock()
	if s.mailLogins == nil {
		s.mailLogins = map[string]*mailLogin{}
	}
	s.pruneMailLoginsLocked()
	s.mailLogins[loginID] = login
	s.mailMu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok": true, "login_id": loginID, "authorize_url": authorize,
		"redirect_uri": redirect, "expires_in": int(mailLoginTTL.Seconds()),
	})
}

func (s *Server) pgPollMailOAuth(w http.ResponseWriter, r *http.Request) {
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	s.mailMu.Lock()
	login := s.mailLogins[id]
	if login != nil && login.UserID != userID {
		login = nil
	}
	if login != nil && login.Status == "" && time.Now().After(login.ExpiresAt) {
		login.Status = "expired"
		login.Error = "the login expired; start again"
	}
	var out map[string]any
	if login == nil {
		out = map[string]any{"status": "expired"}
	} else {
		out = map[string]any{"status": login.Status}
		if login.Status == "" {
			out["status"] = "pending"
		}
		if login.AccountMailboxID > 0 {
			out["account_id"] = login.AccountMailboxID
		}
		if login.Error != "" {
			out["error"] = login.Error
		}
	}
	s.mailMu.Unlock()
	writeJSON(w, 200, out)
}

// pgMailOAuthCallback is public: the provider redirects the operator's browser
// here without a bearer token. The single-use state selects the login and the
// PKCE verifier stays server-side.
func (s *Server) pgMailOAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider, ok := mailProviderFromString(r.PathValue("provider"))
	if !ok {
		mailOAuthPage(w, http.StatusBadRequest, "Unknown mail provider", "", false)
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	providerErr := strings.TrimSpace(r.URL.Query().Get("error_description"))
	if providerErr == "" {
		providerErr = strings.TrimSpace(r.URL.Query().Get("error"))
	}
	s.mailMu.Lock()
	var login *mailLogin
	for _, candidate := range s.mailLogins {
		if candidate.State != "" && candidate.State == state && candidate.Provider == provider {
			login = candidate
			break
		}
	}
	if login == nil || time.Now().After(login.ExpiresAt) {
		s.mailMu.Unlock()
		mailOAuthPage(w, http.StatusBadRequest, "This sign-in link has expired", "", false)
		return
	}
	login.State = ""
	if providerErr != "" {
		login.Status = "denied"
		login.Error = truncateForMail(providerErr, 300)
		login.Verifier = ""
		s.mailMu.Unlock()
		mailOAuthPage(w, http.StatusOK, "The provider did not authorize the mailbox", login.Error, false)
		return
	}
	if code == "" {
		login.Status = "error"
		login.Error = "the provider returned no authorization code"
		login.Verifier = ""
		s.mailMu.Unlock()
		mailOAuthPage(w, http.StatusBadRequest, "The provider returned no authorization code", "", false)
		return
	}
	// Copy the values needed after releasing the lock. The login row is mutated
	// under mailMu only for status.
	loginCtx := *login
	s.mailMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	token, err := mailx.ExchangeCode(ctx, loginCtx.Provider, loginCtx.Config, loginCtx.RedirectURI, code, loginCtx.Verifier)
	if err != nil {
		s.finishMailLogin(loginCtx.ID, "error", 0, "token exchange failed: "+truncateForMail(err.Error(), 250))
		log.Printf("[mail] %s token exchange failed for login %s: %v", loginCtx.Provider, loginCtx.ID, err)
		mailOAuthPage(w, http.StatusBadGateway, "Zephyr could not complete the sign-in", "Check the OAuth client and redirect URI, then try again.", false)
		return
	}
	info, err := mailx.Profile(ctx, loginCtx.Provider, token.AccessToken)
	if err != nil {
		detail := truncateForMail(err.Error(), 500)
		detail += mailAccessHint(loginCtx.Provider, detail)
		s.finishMailLogin(loginCtx.ID, "error", 0, "could not read the mailbox identity: "+truncateForMail(detail, 400))
		log.Printf("[mail] %s profile check failed for login %s (granted scopes %q): %v", loginCtx.Provider, loginCtx.ID, token.Scope, err)
		mailOAuthPage(w, http.StatusBadGateway, "Zephyr could not read the mailbox", detail, false)
		return
	}
	scopes := loginCtx.Scopes
	if strings.TrimSpace(token.Scope) != "" {
		scopes = strings.Fields(token.Scope)
	}
	caps := mailx.Capabilities(loginCtx.Provider, scopes)
	if len(caps) == 0 {
		s.finishMailLogin(loginCtx.ID, "error", 0, "the mailbox did not grant a usable mail scope")
		mailOAuthPage(w, http.StatusBadRequest, "The mailbox did not grant a usable mail scope", "Reconnect and accept the requested permissions.", false)
		return
	}
	status := "connected"
	lastErr := ""
	if client, clientErr := mailx.NewClient(loginCtx.Provider, token.AccessToken); clientErr == nil {
		if _, folderErr := client.Folders(ctx); folderErr != nil {
			status = "needs_reauth"
			lastErr = truncateForMail(folderErr.Error(), 500)
		}
	} else {
		status = "needs_reauth"
		lastErr = clientErr.Error()
	}
	if loginCtx.AccountID > 0 {
		existing, err := s.m.pg.GetMailbox(ctx, loginCtx.AccountID)
		if err == nil && existing != nil && existing.ProviderAccountID != info.ProviderAccountID {
			s.finishMailLogin(loginCtx.ID, "error", 0, "a different mailbox account was authorized")
			mailOAuthPage(w, http.StatusBadRequest, "A different mailbox account was authorized", "Start a new connection for that account instead of reconnecting this one.", false)
			return
		}
	}
	bundle, err := json.Marshal(token)
	if err != nil {
		s.finishMailLogin(loginCtx.ID, "error", 0, "could not store the token")
		mailOAuthPage(w, http.StatusInternalServerError, "Zephyr could not store the mailbox token", "", false)
		return
	}
	ref, err := newMailRandom(16)
	if err != nil {
		s.finishMailLogin(loginCtx.ID, "error", 0, "could not store the token")
		mailOAuthPage(w, http.StatusInternalServerError, "Zephyr could not store the mailbox token", "", false)
		return
	}
	ref = "mail-token-" + ref
	if _, _, err := s.m.pg.PutBlob(ctx, ref, "mail_token", bundle); err != nil {
		s.finishMailLogin(loginCtx.ID, "error", 0, "could not seal the token")
		mailOAuthPage(w, http.StatusInternalServerError, "Zephyr could not store the mailbox token", "", false)
		return
	}
	label := loginCtx.Label
	if label == "" {
		label = info.Email
	}
	mailbox, oldRef, err := s.m.pg.UpsertMailbox(ctx, loginCtx.UserID, loginCtx.Workspace, loginCtx.Provider,
		info.ProviderAccountID, info.Email, label, ref, scopes, caps)
	if err != nil {
		_ = s.m.pg.DeleteBlob(ctx, ref)
		s.finishMailLogin(loginCtx.ID, "error", 0, "could not save the mailbox")
		mailOAuthPage(w, http.StatusInternalServerError, "Zephyr could not save the mailbox", "", false)
		return
	}
	if oldRef != "" && oldRef != ref {
		_ = s.m.pg.DeleteBlob(ctx, oldRef)
	}
	if status != "connected" {
		_ = s.m.pg.SetMailboxStatus(ctx, mailbox.ID, status, lastErr)
		mailbox.Status = status
		mailbox.LastError = lastErr
	}
	s.finishMailLogin(loginCtx.ID, "authorized", mailbox.ID, lastErr)
	log.Printf("[mail] connected %s mailbox %d for workspace %s (status %s)", loginCtx.Provider, mailbox.ID, loginCtx.Workspace, mailbox.Status)
	title := "Mailbox connected"
	detail := info.Email
	successPage := true
	if status != "connected" {
		title = "Mailbox saved, but mail access needs attention"
		detail = info.Email + " — " + lastErr + mailAccessHint(loginCtx.Provider, lastErr)
	}
	mailOAuthPage(w, http.StatusOK, title, detail, successPage)
}

// mailAccessHint adds the deployment step an operator normally has to take
// after a provider returns a configuration error. It never echoes a token.
func mailAccessHint(provider, errText string) string {
	lower := strings.ToLower(errText)
	switch {
	case strings.Contains(lower, "gmail api has not been used") || strings.Contains(lower, "accessnotconfigured"):
		return " Enable the Gmail API for the Google Cloud project, then click Test on the mailbox."
	case strings.Contains(lower, "insufficient authentication scopes"):
		return " Reconnect and accept the Gmail read scope."
	case strings.Contains(lower, "consent") || strings.Contains(lower, "aadsts65001"):
		return " A Microsoft tenant administrator may need to grant consent for this application."
	}
	return " Fix the provider configuration, then click Test on the mailbox."
}

func (s *Server) finishMailLogin(id, status string, mailboxID int64, message string) {
	s.mailMu.Lock()
	defer s.mailMu.Unlock()
	if login := s.mailLogins[id]; login != nil {
		login.Status = status
		login.AccountMailboxID = mailboxID
		login.Error = message
		login.Verifier = ""
	}
}

func (s *Server) mailReturnURL(login *mailLogin) string {
	base := s.mailPublicBaseURLForLogin(login)
	return strings.TrimRight(base, "/") + "/" + login.Workspace + "/mailboxes"
}

func (s *Server) mailPublicBaseURLForLogin(login *mailLogin) string {
	if u, err := url.Parse(login.RedirectURI); err == nil {
		u.Path = strings.TrimSuffix(u.Path, "/api/mail/oauth/callback/"+login.Provider)
		return strings.TrimRight(u.String(), "/")
	}
	return ""
}

func truncateForMail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// mailOAuthPage returns a self-contained callback page. It carries no secret
// and sets no cookies.
func mailOAuthPage(w http.ResponseWriter, status int, title, detail string, success bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	color := "#dc2626"
	if success {
		color = "#16a34a"
	}
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head>
<body style="font-family:system-ui,sans-serif;background:#0b0b0c;color:#e5e5e5;display:grid;place-items:center;min-height:100vh;margin:0">
<main style="max-width:32rem;padding:2rem;border:1px solid #333;border-radius:12px;background:#141416">
<h1 style="font-size:1.25rem;color:%s;margin-top:0">%s</h1>`, html.EscapeString(title), color, html.EscapeString(title))
	if detail != "" {
		_, _ = fmt.Fprintf(w, `<p style="color:#a3a3a3;line-height:1.5">%s</p>`, html.EscapeString(detail))
	}
	if success {
		_, _ = fmt.Fprintf(w, `<p style="color:#a3a3a3">You can close this tab and return to Zephyr. The mailbox appears in the workspace once the original tab finishes polling.</p>`)
	}
	_, _ = fmt.Fprintf(w, `<p><a href="/" style="color:#60a5fa">Return to Zephyr</a></p></main></body></html>`)
}
