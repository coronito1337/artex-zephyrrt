package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/norma/llm"
)

// copilotFixture wires the token exchange and the model endpoint onto one test
// server and installs the exchange URL seam.
func copilotFixture(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	previous := copilotTokenEndpoint
	copilotTokenEndpoint = srv.URL + "/copilot_internal/v2/token"
	t.Cleanup(func() { copilotTokenEndpoint = previous })
	return srv
}

func tokenResponse(token string) string {
	return fmt.Sprintf(`{"token":%q,"expires_at":%d,"refresh_in":1500}`, token, time.Now().Add(time.Hour).Unix())
}

const copilotChatCompletion = `{"id":"cmpl-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`

func TestCopilotProviderMintsTokenAndSendsIntegrationHeaders(t *testing.T) {
	const githubToken = "github_pat_copilot_headers_test"
	const apiToken = "copilot-api-token-headers"
	var mints, chats atomic.Int32
	srv := copilotFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/copilot_internal/v2/token":
			mints.Add(1)
			if got := r.Header.Get("Authorization"); got != "Bearer "+githubToken {
				t.Errorf("exchange auth = %q, want the GitHub token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(tokenResponse(apiToken)))
		case "/chat/completions":
			chats.Add(1)
			if got := r.Header.Get("Authorization"); got != "Bearer "+apiToken {
				t.Errorf("model auth = %q, want the minted Copilot token", got)
			}
			if strings.Contains(r.Header.Get("Authorization"), githubToken) {
				t.Error("the GitHub token reached the model endpoint")
			}
			if got := r.Header.Get("Copilot-Integration-Id"); got != copilotIntegrationID {
				t.Errorf("integration id = %q", got)
			}
			if r.Header.Get("Editor-Version") == "" || r.Header.Get("Editor-Plugin-Version") == "" {
				t.Error("editor headers missing")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(copilotChatCompletion))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	// A pasted full endpoint URL must be tolerated, like the openai format.
	cfg := ConfigFrom("copilot", "gpt-5.4", srv.URL+"/chat/completions", githubToken, "")
	if cfg.Format != FormatCopilot || cfg.BaseURL != srv.URL {
		t.Fatalf("ConfigFrom gave format=%q base=%q", cfg.Format, cfg.BaseURL)
	}
	cfg.Stream = false
	provider, err := cfg.NewProvider()
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	msg, stop, _, err := provider.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{llm.UserText("ping")},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if msg.Text() != "OK" || stop != "end_turn" {
		t.Fatalf("reply=%q stop=%q", msg.Text(), stop)
	}

	// A second provider built from the same GitHub token must reuse the cached
	// Copilot token instead of exchanging again.
	second, err := cfg.NewProvider()
	if err != nil {
		t.Fatalf("NewProvider (second): %v", err)
	}
	if _, _, _, err := second.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{llm.UserText("ping again")},
	}); err != nil {
		t.Fatalf("Complete (second): %v", err)
	}
	if got := mints.Load(); got != 1 {
		t.Fatalf("token exchanges = %d, want 1 (cached)", got)
	}
	if got := chats.Load(); got != 2 {
		t.Fatalf("chat calls = %d, want 2", got)
	}
}

func TestCopilotProviderRefreshesTokenOnUnauthorized(t *testing.T) {
	const githubToken = "github_pat_copilot_refresh_test"
	var mints, chats atomic.Int32
	srv := copilotFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/copilot_internal/v2/token":
			n := mints.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(tokenResponse(fmt.Sprintf("copilot-token-%d", n))))
		case "/chat/completions":
			n := chats.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"token expired"}`))
				return
			}
			if got := r.Header.Get("Authorization"); got != "Bearer copilot-token-2" {
				t.Errorf("retry auth = %q, want the refreshed token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(copilotChatCompletion))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cfg := ConfigFrom("copilot", "gpt-5.4", srv.URL, githubToken, "")
	cfg.Stream = false
	provider, err := cfg.NewProvider()
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if _, _, _, err := provider.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{llm.UserText("ping")},
	}); err != nil {
		t.Fatalf("Complete after refresh: %v", err)
	}
	if got := mints.Load(); got != 2 {
		t.Fatalf("token exchanges = %d, want 2 (initial + forced refresh)", got)
	}
	if got := chats.Load(); got != 2 {
		t.Fatalf("chat calls = %d, want 2 (original + replay)", got)
	}
}

func TestCopilotExchangeFailureIsReportedWithoutTheToken(t *testing.T) {
	const githubToken = "github_pat_should_not_leak"
	copilotFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/copilot_internal/v2/token" {
			// A hostile proxy could echo the credential; the error must not.
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad token ` + githubToken + `"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})

	cfg := ConfigFrom("copilot", "gpt-5.4", "https://api.githubcopilot.com", githubToken, "")
	cfg.Stream = false
	provider, err := cfg.NewProvider()
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	_, _, _, err = provider.Complete(context.Background(), llm.CompletionRequest{
		Messages: []llm.Message{llm.UserText("ping")},
	})
	if err == nil {
		t.Fatal("expected a token exchange failure")
	}
	if strings.Contains(err.Error(), githubToken) {
		t.Fatalf("error leaks the GitHub token: %v", err)
	}
	if !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("error = %v, want a rejected-credential message", err)
	}
}

func TestValidateCopilot(t *testing.T) {
	cases := []struct {
		name   string
		token  string
		base   string
		model  string
		wantOK bool
	}{
		{"fine-grained PAT", "github_pat_abc", "https://api.githubcopilot.com", "gpt-5.4", true},
		{"oauth token", "gho_abc", "https://api.githubcopilot.com", "gpt-5.4", true},
		{"local test server", "github_pat_abc", "http://127.0.0.1:9", "gpt-5.4", true},
		{"classic PAT", "ghp_abc", "https://api.githubcopilot.com", "gpt-5.4", false},
		{"no token", "", "https://api.githubcopilot.com", "gpt-5.4", false},
		{"no model", "github_pat_abc", "https://api.githubcopilot.com", "", false},
		{"plain http", "github_pat_abc", "http://copilot.example", "gpt-5.4", false},
		{"no host", "github_pat_abc", "not a url", "gpt-5.4", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCopilot(tc.token, tc.base, tc.model)
			if tc.wantOK && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestCopilotConfigDefaults(t *testing.T) {
	c := ConfigFrom("copilot", "", "", "", "")
	if c.Format != FormatCopilot {
		t.Fatalf("format = %q", c.Format)
	}
	if c.BaseURL != DefaultCopilotBaseURL {
		t.Fatalf("base = %q, want %q", c.BaseURL, DefaultCopilotBaseURL)
	}
	if c.Provider() != "copilot" {
		t.Fatalf("provider = %q", c.Provider())
	}
	if !c.NeedsAPIKey() {
		t.Fatal("copilot must require a credential")
	}
	// A classic PAT is rejected before any request is made.
	c = ConfigFrom("copilot", "m", "", "ghp_classic", "")
	if _, err := c.NewProvider(); err == nil {
		t.Fatal("expected a classic-PAT rejection")
	}
}
