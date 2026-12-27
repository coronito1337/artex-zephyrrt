package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/llm"
)

// FormatCopilot marks a GitHub Copilot profile. Copilot exposes an
// OpenAI-compatible Chat Completions endpoint, so on the wire it speaks
// llm.FormatOpenAI; the distinct sentinel matters because the credential in
// the API key field is a GitHub token that has to be exchanged for a
// short-lived Copilot API token, and because every request needs the editor
// headers Copilot checks.
const FormatCopilot llm.Format = "copilot"

// DefaultCopilotBaseURL is the public Copilot API root. The provider appends
// /chat/completions to it, and the model list lives at /models.
const DefaultCopilotBaseURL = "https://api.githubcopilot.com"

// DefaultCopilotTokenURL exchanges a GitHub credential for a Copilot API
// token. GitHub documents the Copilot SDK as the supported third-party path;
// this endpoint is what the official clients use and what this profile format
// speaks. It is intentionally a single named constant so it can be changed in
// one place.
const DefaultCopilotTokenURL = "https://api.github.com/copilot_internal/v2/token"

// Copilot requests are attributed to an editor integration. These are the
// values the official VS Code chat client sends; without an integration id
// the API rejects the request.
const (
	copilotEditorVersion = "vscode/1.85.1"
	copilotPluginVersion = "copilot-chat/0.26.7"
	copilotIntegrationID = "vscode-chat"
	copilotUserAgent     = "GitHubCopilotChat/0.26.7"
)

// copilotTokenRefreshMargin refreshes a Copilot token this long before it
// expires, so a request never races the expiry while it is in flight.
const copilotTokenRefreshMargin = 2 * time.Minute

// CopilotHeaders returns the integration headers every Copilot API request
// carries. The caller owns the returned map.
func CopilotHeaders() http.Header {
	h := make(http.Header, 4)
	h.Set("Editor-Version", copilotEditorVersion)
	h.Set("Editor-Plugin-Version", copilotPluginVersion)
	h.Set("Copilot-Integration-Id", copilotIntegrationID)
	h.Set("User-Agent", copilotUserAgent)
	return h
}

// DefaultCopilotTokenURLFor is the exchange endpoint for a GitHub host:
// api.github.com for github.com, api.<host> for GitHub Enterprise Cloud with
// data residency (GHE.com). A self-hosted GitHub Enterprise Server uses a
// different path (/api/v3) and is not covered by this helper.
func DefaultCopilotTokenURLFor(host string) string {
	host = strings.TrimSpace(host)
	if host == "" || strings.EqualFold(host, "github.com") {
		return DefaultCopilotTokenURL
	}
	return "https://api." + strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://") + "/copilot_internal/v2/token"
}

// ValidateCopilot fails closed on a Copilot profile that cannot work: a
// missing token, a token type Copilot rejects, or a non-HTTPS endpoint.
func ValidateCopilot(githubToken, baseURL, model string) error {
	token := strings.TrimSpace(githubToken)
	if token == "" {
		return errors.New("GitHub Copilot requires a GitHub token: sign in with GitHub or paste a fine-grained token (github_pat_)")
	}
	// Copilot explicitly does not accept classic personal access tokens. Say so
	// instead of letting the exchange fail with a generic 401 later.
	if strings.HasPrefix(token, "ghp_") {
		return errors.New("GitHub Copilot does not accept classic personal access tokens (ghp_): use a fine-grained token (github_pat_) or sign in with GitHub")
	}
	if strings.TrimSpace(model) == "" {
		return errors.New("GitHub Copilot requires a model")
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("GitHub Copilot requires a valid base URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackHost(u.Hostname())) {
		return errors.New("GitHub Copilot requires an HTTPS base URL (HTTP only for localhost)")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// normalizeCopilotBaseURL maps a typed value onto the API root the
// OpenAI-compatible provider expects: a pasted /chat/completions suffix is
// stripped and an empty value becomes the public Copilot root. It must never
// stay empty: an empty BaseURL would let the SDK fall back to OpenAI's public
// endpoint and send a Copilot token there.
func normalizeCopilotBaseURL(raw string) string {
	b := strings.TrimRight(strings.TrimSpace(raw), "/")
	b = strings.TrimSuffix(b, "/chat/completions")
	b = strings.TrimRight(b, "/")
	if b == "" {
		return DefaultCopilotBaseURL
	}
	return b
}

func firstNonEmptyEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

// copilotGitHubHost is the GitHub host whose API mints Copilot tokens. Empty
// means github.com; a GitHub Enterprise Cloud deployment with data residency
// (GHE.com) sets ARTEX_COPILOT_GITHUB_HOST and gets api.<host>.
func copilotGitHubHost() string {
	return strings.TrimSpace(os.Getenv("ARTEX_COPILOT_GITHUB_HOST"))
}

// ---------- token cache ----------

// copilotTokenCache shares one Copilot API token per GitHub credential, so a
// pool of agents, the connection test and the model list all reuse a single
// exchange. The key is a hash: the GitHub token itself is never used as a map
// key that could show up in a profile dump.
var copilotTokenCache sync.Map // string -> *copilotTokenEntry

type copilotTokenEntry struct {
	mu      sync.Mutex
	token   string
	expires time.Time
}

type copilotTokenSource struct {
	githubToken string
	tokenURL    string
	client      *http.Client
	entry       *copilotTokenEntry
}

// copilotTokenEndpoint overrides the exchange URL in tests. Production leaves
// it empty so DefaultCopilotTokenURLFor decides.
var copilotTokenEndpoint string

func copilotTokenURLFor(host string) string {
	if copilotTokenEndpoint != "" {
		return copilotTokenEndpoint
	}
	return DefaultCopilotTokenURLFor(host)
}

func newCopilotTokenSource(githubToken, proxy, githubHost string) *copilotTokenSource {
	tokenURL := copilotTokenURLFor(githubHost)
	sum := sha256.Sum256([]byte(strings.TrimSpace(githubToken) + "\x00" + tokenURL))
	key := hex.EncodeToString(sum[:16])
	entry, _ := copilotTokenCache.LoadOrStore(key, &copilotTokenEntry{})
	return &copilotTokenSource{
		githubToken: strings.TrimSpace(githubToken),
		tokenURL:    tokenURL,
		client:      copilotTokenHTTPClient(proxy),
		entry:       entry.(*copilotTokenEntry),
	}
}

// copilotTokenHTTPClient builds the client used only for the token exchange.
// It deliberately bypasses the request-recording transport: an exchange is
// not a model call, and mixing it into llm_usage or the connection-test log
// would make both lie about what the endpoint returned.
func copilotTokenHTTPClient(proxy string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // empty = direct; no fallback to HTTP_PROXY/HTTPS_PROXY
	transport.ResponseHeaderTimeout = 20 * time.Second
	if p := strings.TrimSpace(proxy); p != "" {
		if u, err := url.Parse(p); err == nil && u.Host != "" {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

// token returns a usable Copilot API token, minting one when the cached value
// is missing, close to expiry, or force is set (a 401 already happened).
func (s *copilotTokenSource) token(ctx context.Context, force bool) (string, error) {
	s.entry.mu.Lock()
	defer s.entry.mu.Unlock()
	if !force && s.entry.token != "" && time.Until(s.entry.expires) > copilotTokenRefreshMargin {
		return s.entry.token, nil
	}
	token, expires, err := s.mint(ctx)
	if err != nil {
		// A forced refresh that fails must not throw away a token that is still
		// valid for a little while: the 401 may have been about the request, not
		// the credential.
		if !force && s.entry.token != "" && time.Now().Before(s.entry.expires) {
			return s.entry.token, nil
		}
		return "", err
	}
	s.entry.token, s.entry.expires = token, expires
	return token, nil
}

func (s *copilotTokenSource) mint(ctx context.Context) (string, time.Time, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, s.tokenURL, nil)
	if err != nil {
		return "", time.Time{}, errors.New("GitHub Copilot: could not build the token request")
	}
	req.Header = CopilotHeaders()
	req.Header.Set("Authorization", "Bearer "+s.githubToken)
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", time.Time{}, errors.New("GitHub Copilot: token exchange failed (network error or timeout)")
	}
	defer resp.Body.Close()
	// Never surface the body: a proxy or GitHub itself may echo the credential.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", time.Time{}, errors.New("GitHub Copilot: the GitHub token was rejected; sign in again and check that the account has Copilot access")
	case resp.StatusCode != http.StatusOK:
		return "", time.Time{}, fmt.Errorf("GitHub Copilot: token exchange returned HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
		RefreshIn int64  `json:"refresh_in"`
	}
	if json.Unmarshal(body, &doc) != nil || strings.TrimSpace(doc.Token) == "" {
		return "", time.Time{}, errors.New("GitHub Copilot: token exchange returned an unexpected response")
	}
	expires := time.Time{}
	if doc.ExpiresAt > 0 {
		expires = time.Unix(doc.ExpiresAt, 0)
	}
	if doc.RefreshIn > 0 {
		refresh := time.Now().Add(time.Duration(doc.RefreshIn) * time.Second)
		if expires.IsZero() || refresh.Before(expires) {
			expires = refresh
		}
	}
	if expires.IsZero() {
		expires = time.Now().Add(10 * time.Minute)
	}
	return doc.Token, expires, nil
}

// CopilotAPIToken mints (or reuses) a Copilot API token for a GitHub
// credential. The model-list endpoint uses it; providers mint through the
// transport below. An empty githubHost follows ARTEX_COPILOT_GITHUB_HOST, the
// same rule provider construction uses.
func CopilotAPIToken(ctx context.Context, githubToken, proxy, githubHost string) (string, error) {
	if strings.TrimSpace(githubToken) == "" {
		return "", errors.New("GitHub Copilot requires a GitHub token")
	}
	if strings.TrimSpace(githubHost) == "" {
		githubHost = copilotGitHubHost()
	}
	return newCopilotTokenSource(githubToken, proxy, githubHost).token(ctx, false)
}

// ---------- transport ----------

// copilotTransport swaps the GitHub credential for a Copilot API token and
// adds the integration headers Copilot requires. It wraps the timeout
// transport, so the token exchange itself never passes through the recording
// layer.
type copilotTransport struct {
	base http.RoundTripper
	src  *copilotTokenSource
}

func (t *copilotTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := t.src.token(req.Context(), false)
	if err != nil {
		return nil, err
	}
	resp, err := t.send(req, token)
	if err != nil {
		return nil, err
	}
	// A Copilot token can be revoked before its expiry. Replay the request once
	// with a fresh token when the body can be rebuilt.
	if resp.StatusCode != http.StatusUnauthorized || req.GetBody == nil {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	_ = resp.Body.Close()
	fresh, err := t.src.token(req.Context(), true)
	if err != nil {
		return nil, err
	}
	retry := req.Clone(req.Context())
	body, err := req.GetBody()
	if err != nil {
		return nil, err
	}
	retry.Body = body
	return t.send(retry, fresh)
}

func (t *copilotTransport) send(req *http.Request, token string) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.Header = req.Header.Clone()
	for name, values := range CopilotHeaders() {
		out.Header[name] = values
	}
	out.Header.Set("Authorization", "Bearer "+token)
	return t.base.RoundTrip(out)
}
