package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// GitHub Copilot "sign in with GitHub" uses the OAuth device flow. The device
// flow needs a client ID but no secret and no redirect URI. GitHub's own Copilot
// editor application is used by default, so a normal install registers no OAuth
// App at all: the operator clicks sign-in and types a code. An operator override
// exists for a rotated application and for GitHub Enterprise; the client ID is
// not a secret either way. The resulting user token is exchanged for a Copilot
// API token on every provider build and is only ever stored against the profile
// that uses it.

// settingCopilotClientID holds an operator-supplied OAuth App client ID, used in
// place of the bundled one when set.
const settingCopilotClientID = "llm.copilot.oauth_client_id"

// defaultCopilotClientID is GitHub's own Copilot editor application: the client
// ID every official Copilot client uses for the device flow. It is public, needs
// no registration and no secret. CopilotClientIDEnv overrides it without a
// rebuild, for a rotated application or a GitHub Enterprise deployment.
const (
	defaultCopilotClientID = "Iv1.b507a08c87ecfe98"
	CopilotClientIDEnv     = "ARTEX_COPILOT_CLIENT_ID"
)

// validCopilotClientID accepts the shape of a GitHub client ID: printable ASCII
// only, bounded, so a bad override cannot inject anything into a request.
func validCopilotClientID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, r := range value {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

// GitHub endpoints. The device flow talks to github.com, not the API host.
// The variables are a test seam; production always uses the constants.
const (
	githubDeviceCodeURL  = "https://github.com/login/device/code"
	githubAccessTokenURL = "https://github.com/login/oauth/access_token"
	copilotLoginTTL      = 15 * time.Minute
)

var (
	copilotDeviceCodeURL  = githubDeviceCodeURL
	copilotAccessTokenURL = githubAccessTokenURL
)

// copilotLogin is one in-flight device-flow login. It lives in memory only: the
// authorized token is handed to the profile save and never serialized. It keeps
// the client ID it started with, because the poll must present the same app:
// a change of setting mid-flight would otherwise end in
// incorrect_client_credentials.
type copilotLogin struct {
	ClientID   string
	DeviceCode string
	Interval   time.Duration
	NextPoll   time.Time
	ExpiresAt  time.Time
	Token      string
	Hint       string
	Status     string // "" (pending) | "authorized" | "expired" | "denied"
	LastError  string
}

// copilotHTTPClient talks to github.com. It uses the process default
// transport, which honours the standard proxy environment variables — the
// device flow is operator-facing, not a model call, so it must not be pinned
// to a profile's LLM proxy.
var copilotHTTPClient = &http.Client{Timeout: 20 * time.Second}

// configuredCopilotClientID returns the explicit override, if any:
// ARTEX_COPILOT_CLIENT_ID first, then a client ID saved from the sign-in dialog.
// Empty means "use the bundled Copilot application".
func (s *Server) configuredCopilotClientID() string {
	if value := strings.TrimSpace(os.Getenv(CopilotClientIDEnv)); validCopilotClientID(value) {
		return value
	}
	if s.m == nil || s.m.pg == nil {
		return ""
	}
	value, ok, err := s.m.pg.GetSetting(settingCopilotClientID)
	if err != nil || !ok {
		return ""
	}
	value = strings.TrimSpace(value)
	if !validCopilotClientID(value) {
		return ""
	}
	return value
}

// copilotClientID is the application the device flow talks to. GitHub's own
// Copilot application unless an operator override is configured, so no OAuth App
// has to be registered.
func (s *Server) copilotClientID() string {
	if value := s.configuredCopilotClientID(); value != "" {
		return value
	}
	return defaultCopilotClientID
}

// pgCopilotOAuthSettings tells the UI which application a sign-in will use, so it
// can hide the client-ID field when nothing has to be configured.
func (s *Server) pgCopilotOAuthSettings(w http.ResponseWriter, r *http.Request) {
	configured := s.configuredCopilotClientID()
	writeJSON(w, 200, map[string]any{
		"client_id": s.copilotClientID(),
		// A sign-in can always start: the bundled application is the fallback.
		"configured": true,
		// builtin means "you do not need to think about this"; the UI keeps the
		// override field collapsed in that case.
		"builtin": configured == "",
	})
}

func (s *Server) pgSaveCopilotOAuthSettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// An empty value clears the override and returns to the bundled application.
	clientID := strings.TrimSpace(req.ClientID)
	if !validCopilotClientID(clientID) && clientID != "" {
		writeErr(w, 400, "client ID contains an invalid character")
		return
	}
	if err := pg.SetSetting(settingCopilotClientID, clientID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "configured": true, "builtin": clientID == ""})
}

// pgStartCopilotDevice begins a device-flow login and returns the code the
// operator types into github.com/login/device.
func (s *Server) pgStartCopilotDevice(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID != "" {
		// A client ID entered in the sign-in dialog becomes the operator override,
		// so the next login does not ask again.
		if !validCopilotClientID(clientID) {
			writeErr(w, 400, "client ID contains an invalid character")
			return
		}
		if err := pg.SetSetting(settingCopilotClientID, clientID); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	} else {
		clientID = s.copilotClientID()
	}
	start, err := githubStartDeviceFlow(r.Context(), clientID)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	loginID, err := newCopilotLoginID()
	if err != nil {
		writeErr(w, 500, "could not start a login session")
		return
	}
	s.copilotMu.Lock()
	if s.copilotLogins == nil {
		s.copilotLogins = map[string]*copilotLogin{}
	}
	s.pruneCopilotLoginsLocked()
	s.copilotLogins[loginID] = &copilotLogin{
		ClientID:   clientID,
		DeviceCode: start.DeviceCode,
		Interval:   time.Duration(start.Interval) * time.Second,
		ExpiresAt:  time.Now().Add(min(time.Duration(start.ExpiresIn)*time.Second, copilotLoginTTL)),
	}
	s.copilotMu.Unlock()
	writeJSON(w, 200, map[string]any{
		"ok":               true,
		"login_id":         loginID,
		"user_code":        start.UserCode,
		"verification_uri": start.VerificationURI,
		"expires_in":       start.ExpiresIn,
		"interval":         start.Interval,
	})
}

// pgPollCopilotDevice reports the state of one login and, once authorized,
// the mask of the token that is ready to be saved with a profile.
func (s *Server) pgPollCopilotDevice(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	loginID := strings.TrimSpace(r.PathValue("id"))
	s.copilotMu.Lock()
	login := s.copilotLogins[loginID]
	s.copilotMu.Unlock()
	if loginID == "" || login == nil {
		writeJSON(w, 200, map[string]any{"status": "expired"})
		return
	}
	s.copilotMu.Lock()
	switch login.Status {
	case "authorized":
		out := map[string]any{"status": "authorized", "login_id": loginID, "hint": login.Hint}
		s.copilotMu.Unlock()
		writeJSON(w, 200, out)
		return
	case "expired", "denied":
		status := login.Status
		s.copilotMu.Unlock()
		writeJSON(w, 200, map[string]any{"status": status})
		return
	}
	if time.Now().After(login.ExpiresAt) {
		login.Status = "expired"
		s.copilotMu.Unlock()
		writeJSON(w, 200, map[string]any{"status": "expired"})
		return
	}
	if time.Now().Before(login.NextPoll) {
		s.copilotMu.Unlock()
		writeJSON(w, 200, map[string]any{"status": "pending"})
		return
	}
	login.NextPoll = time.Now().Add(login.Interval)
	deviceCode := login.DeviceCode
	clientID := login.ClientID
	s.copilotMu.Unlock()

	token, hint, status, wait, err := githubPollDeviceFlow(r.Context(), clientID, deviceCode)
	s.copilotMu.Lock()
	defer s.copilotMu.Unlock()
	// The entry may have been pruned while the request was in flight.
	if current := s.copilotLogins[loginID]; current == nil {
		writeJSON(w, 200, map[string]any{"status": "expired"})
		return
	}
	if wait > 0 {
		login.NextPoll = time.Now().Add(wait)
	}
	switch {
	case err != nil:
		login.LastError = err.Error()
		writeJSON(w, 200, map[string]any{"status": "error", "error": login.LastError})
		return
	case status == "authorized":
		login.Status = "authorized"
		login.Token = token
		login.Hint = hint
		writeJSON(w, 200, map[string]any{"status": "authorized", "login_id": loginID, "hint": hint})
	case status == "denied":
		login.Status = "denied"
		writeJSON(w, 200, map[string]any{"status": "denied"})
	case status == "expired":
		login.Status = "expired"
		writeJSON(w, 200, map[string]any{"status": "expired"})
	default:
		writeJSON(w, 200, map[string]any{"status": "pending"})
	}
}

// copilotLoginToken resolves a one-time login handle to the authorized GitHub
// token. Only an authorized, unexpired login yields a token.
func (s *Server) copilotLoginToken(loginID string) (string, string, bool) {
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return "", "", false
	}
	s.copilotMu.Lock()
	defer s.copilotMu.Unlock()
	login := s.copilotLogins[loginID]
	if login == nil || login.Status != "authorized" || login.Token == "" || time.Now().After(login.ExpiresAt) {
		return "", "", false
	}
	return login.Token, login.Hint, true
}

func (s *Server) dropCopilotLogin(loginID string) {
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return
	}
	s.copilotMu.Lock()
	delete(s.copilotLogins, loginID)
	s.copilotMu.Unlock()
}

// pruneCopilotLoginsLocked drops finished and expired logins. Called with the
// mutex held.
func (s *Server) pruneCopilotLoginsLocked() {
	now := time.Now()
	for id, login := range s.copilotLogins {
		if login == nil || now.After(login.ExpiresAt) {
			delete(s.copilotLogins, id)
		}
	}
	// Bound the map even if every entry looks fresh.
	if len(s.copilotLogins) > 32 {
		for id := range s.copilotLogins {
			delete(s.copilotLogins, id)
			if len(s.copilotLogins) <= 16 {
				break
			}
		}
	}
}

func newCopilotLoginID() (string, error) {
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// ---------- GitHub device flow ----------

type githubDeviceStart struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

func githubStartDeviceFlow(ctx context.Context, clientID string) (githubDeviceStart, error) {
	var out githubDeviceStart
	body, _ := json.Marshal(map[string]string{"client_id": clientID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, copilotDeviceCodeURL, bytes.NewReader(body))
	if err != nil {
		return out, errors.New("could not build the GitHub device request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := copilotHTTPClient.Do(req)
	if err != nil {
		return out, errors.New("could not reach github.com for the device login")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("GitHub returned HTTP %d for the device login", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.DeviceCode == "" || out.UserCode == "" {
		return out, errors.New("GitHub returned an unexpected device-login response")
	}
	if out.VerificationURI == "" {
		out.VerificationURI = "https://github.com/login/device"
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 900
	}
	if out.Interval <= 0 {
		out.Interval = 5
	}
	return out, nil
}

// githubPollDeviceFlow asks GitHub whether the user finished the device
// login. status is one of authorized/pending/denied/expired; wait is an
// updated poll interval when GitHub asks the client to slow down.
func githubPollDeviceFlow(ctx context.Context, clientID, deviceCode string) (token, hint, status string, wait time.Duration, err error) {
	body, _ := json.Marshal(map[string]string{
		"client_id":   clientID,
		"device_code": deviceCode,
		"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
	})
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, copilotAccessTokenURL, bytes.NewReader(body))
	if reqErr != nil {
		return "", "", "", 0, errors.New("could not build the GitHub device request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, doErr := copilotHTTPClient.Do(req)
	if doErr != nil {
		return "", "", "", 0, errors.New("could not reach github.com to complete the login")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var doc struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Error       string `json:"error"`
		Interval    int    `json:"interval"`
	}
	_ = json.Unmarshal(raw, &doc)
	if doc.AccessToken != "" {
		if strings.HasPrefix(doc.AccessToken, "ghp_") {
			return "", "", "", 0, errors.New("GitHub returned a classic personal access token, which Copilot does not accept")
		}
		return doc.AccessToken, tokenHint(doc.AccessToken), "authorized", 0, nil
	}
	switch doc.Error {
	case "authorization_pending":
		return "", "", "pending", 0, nil
	case "slow_down":
		interval := time.Duration(doc.Interval) * time.Second
		if interval <= 0 {
			interval = 10 * time.Second
		}
		return "", "", "pending", interval, nil
	case "expired_token":
		return "", "", "expired", 0, nil
	case "access_denied":
		return "", "", "denied", 0, nil
	case "":
		return "", "", "", 0, errors.New("GitHub returned an unexpected token response")
	default:
		return "", "", "", 0, fmt.Errorf("GitHub rejected the login (%s)", doc.Error)
	}
}

// tokenHint mirrors db.SaveProfile's hint so the signed-in token and a pasted
// one are described the same way in the UI.
func tokenHint(token string) string {
	if len(token) < 4 {
		return ""
	}
	return "…" + token[len(token)-4:]
}
