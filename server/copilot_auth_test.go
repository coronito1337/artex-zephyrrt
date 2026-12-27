package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deviceFlowFixture points the GitHub endpoints at one stub server.
func deviceFlowFixture(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	oldDevice, oldToken := copilotDeviceCodeURL, copilotAccessTokenURL
	copilotDeviceCodeURL, copilotAccessTokenURL = srv.URL+"/device/code", srv.URL+"/access_token"
	t.Cleanup(func() {
		copilotDeviceCodeURL, copilotAccessTokenURL = oldDevice, oldToken
	})
	return srv
}

func TestGitHubStartDeviceFlow(t *testing.T) {
	srv := deviceFlowFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/device/code" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["client_id"] != "client-123" {
			t.Errorf("client_id = %q", body["client_id"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"device_code":"dev-1","user_code":"ABCD-1234","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`))
	})
	start, err := githubStartDeviceFlow(context.Background(), "client-123")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if start.DeviceCode != "dev-1" || start.UserCode != "ABCD-1234" || start.Interval != 5 || start.ExpiresIn != 900 {
		t.Fatalf("unexpected start: %+v", start)
	}
	_ = srv
}

func TestGitHubStartDeviceFlowRejectsErrors(t *testing.T) {
	deviceFlowFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"incorrect_client_credentials"}`))
	})
	if _, err := githubStartDeviceFlow(context.Background(), "bad"); err == nil {
		t.Fatal("expected an error for a non-200 response")
	}
}

func TestGitHubPollDeviceFlow(t *testing.T) {
	cases := []struct {
		name       string
		response   string
		wantStatus string
		wantWait   time.Duration
		wantToken  string
		wantErr    bool
	}{
		{
			name:       "authorized",
			response:   `{"access_token":"gho_user_token_abcd","token_type":"bearer","scope":""}`,
			wantStatus: "authorized",
			wantToken:  "gho_user_token_abcd",
		},
		{
			name:       "pending",
			response:   `{"error":"authorization_pending"}`,
			wantStatus: "pending",
		},
		{
			name:       "slow down",
			response:   `{"error":"slow_down","interval":10}`,
			wantStatus: "pending",
			wantWait:   10 * time.Second,
		},
		{
			name:       "expired",
			response:   `{"error":"expired_token"}`,
			wantStatus: "expired",
		},
		{
			name:       "denied",
			response:   `{"error":"access_denied"}`,
			wantStatus: "denied",
		},
		{
			name:     "classic token rejected",
			response: `{"access_token":"ghp_classic"}`,
			wantErr:  true,
		},
		{
			name:     "unexpected body",
			response: `{}`,
			wantErr:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deviceFlowFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/access_token" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				var body map[string]string
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["device_code"] != "dev-9" {
					t.Errorf("device_code = %q", body["device_code"])
				}
				if body["grant_type"] != "urn:ietf:params:oauth:grant-type:device_code" {
					t.Errorf("grant_type = %q", body["grant_type"])
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.response))
			})
			token, hint, status, wait, err := githubPollDeviceFlow(context.Background(), "client-1", "dev-9")
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("poll: %v", err)
			}
			if status != tc.wantStatus {
				t.Fatalf("status = %q, want %q", status, tc.wantStatus)
			}
			if wait != tc.wantWait {
				t.Fatalf("wait = %v, want %v", wait, tc.wantWait)
			}
			if token != tc.wantToken {
				t.Fatalf("token = %q, want %q", token, tc.wantToken)
			}
			if status == "authorized" && !strings.HasPrefix(hint, "…") {
				t.Fatalf("hint = %q, want a mask", hint)
			}
		})
	}
}

func TestCopilotLoginHandlesAreSingleUse(t *testing.T) {
	s := &Server{}
	// An unknown handle never yields a token.
	if _, _, ok := s.copilotLoginToken("nope"); ok {
		t.Fatal("unknown login handle returned a token")
	}
	// A pending (not yet authorized) login yields nothing.
	s.copilotLogins = map[string]*copilotLogin{
		"pending":    {DeviceCode: "d", ExpiresAt: time.Now().Add(time.Minute), Interval: time.Second},
		"authorized": {Status: "authorized", Token: "gho_token", Hint: "…oken", ExpiresAt: time.Now().Add(time.Minute)},
		"expired":    {Status: "authorized", Token: "gho_stale", ExpiresAt: time.Now().Add(-time.Second)},
	}
	if _, _, ok := s.copilotLoginToken("pending"); ok {
		t.Fatal("pending login returned a token")
	}
	if _, _, ok := s.copilotLoginToken("expired"); ok {
		t.Fatal("expired login returned a token")
	}
	token, hint, ok := s.copilotLoginToken("authorized")
	if !ok || token != "gho_token" || hint != "…oken" {
		t.Fatalf("authorized login = %q/%q/%v", token, hint, ok)
	}
	s.dropCopilotLogin("authorized")
	if _, _, ok := s.copilotLoginToken("authorized"); ok {
		t.Fatal("dropped login still yields a token")
	}
}

func TestCopilotLoginPruneDropsExpiredEntries(t *testing.T) {
	s := &Server{copilotLogins: map[string]*copilotLogin{
		"live":    {ExpiresAt: time.Now().Add(time.Minute)},
		"expired": {ExpiresAt: time.Now().Add(-time.Minute)},
	}}
	s.copilotMu.Lock()
	s.pruneCopilotLoginsLocked()
	s.copilotMu.Unlock()
	if _, ok := s.copilotLogins["expired"]; ok {
		t.Fatal("expired login survived the prune")
	}
	if _, ok := s.copilotLogins["live"]; !ok {
		t.Fatal("live login was pruned")
	}
}
