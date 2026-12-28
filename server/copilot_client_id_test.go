package server

import "testing"

// A normal install registers no OAuth App: with nothing configured the device
// flow uses GitHub's own Copilot application.
func TestCopilotClientIDDefaultsToGitHubApp(t *testing.T) {
	s := &Server{}
	if got := s.copilotClientID(); got != defaultCopilotClientID {
		t.Fatalf("copilotClientID() = %q, want the bundled Copilot app %q", got, defaultCopilotClientID)
	}
}

func TestCopilotClientIDEnvOverride(t *testing.T) {
	t.Setenv(CopilotClientIDEnv, "Iv1.custom")
	s := &Server{}
	if got := s.copilotClientID(); got != "Iv1.custom" {
		t.Fatalf("copilotClientID() = %q, want the environment override", got)
	}

	// An override that is not a plausible client ID is ignored, not sent to GitHub.
	t.Setenv(CopilotClientIDEnv, "bad id with spaces")
	if got := s.copilotClientID(); got != defaultCopilotClientID {
		t.Fatalf("copilotClientID() = %q, want the bundled app when the override is malformed", got)
	}
}

func TestValidCopilotClientID(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{defaultCopilotClientID, true},
		{"Iv1.0123456789abcdef", true},
		{"", false},
		{"has space", false},
		{"line\nbreak", false},
		{string(make([]byte, 200)), false},
	}
	for _, tc := range cases {
		if got := validCopilotClientID(tc.value); got != tc.want {
			t.Errorf("validCopilotClientID(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}
