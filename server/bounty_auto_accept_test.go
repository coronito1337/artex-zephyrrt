package server

import (
	"encoding/json"
	"testing"
)

func TestBountyAutoAcceptApprovals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy string
		want   bool
	}{
		{"missing", `{}`, false},
		{"off", `{"auto_accept_approvals":false}`, false},
		{"on", `{"auto_accept_approvals":true}`, true},
		{"with other flags", `{"automated_scanning":true,"auto_accept_approvals":true}`, true},
		{"invalid json", `{`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := bountyAutoAcceptApprovals(json.RawMessage(tc.policy)); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
