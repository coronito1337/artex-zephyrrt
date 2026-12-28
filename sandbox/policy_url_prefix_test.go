package sandbox

import "testing"

func TestURLPrefixScope(t *testing.T) {
	var p EgressPolicy
	p.SetURLPrefixScope(
		[]string{"https://app.example.com/v1"},
		[]string{"https://app.example.com/v1/private"},
	)
	cases := []struct {
		url   string
		allow bool
		deny  bool
	}{
		{"https://app.example.com/v1", true, false},
		{"https://app.example.com/v1/users", true, false},
		{"https://app.example.com/v1/users/42", true, false},
		{"https://app.example.com/v10", false, false},
		{"https://app.example.com/v1/private", true, true},
		{"https://app.example.com/v1/private/key", true, true},
		{"https://other.example.com/v1/users", false, false},
		{"http://app.example.com/v1/users", false, false},
		{"https://app.example.com:8443/v1/users", false, false},
	}
	for _, tc := range cases {
		if got := p.urlPrefixAllowed(tc.url); got != tc.allow {
			t.Fatalf("urlPrefixAllowed(%q) = %v, want %v", tc.url, got, tc.allow)
		}
		if got := p.urlPrefixDenied(tc.url); got != tc.deny {
			t.Fatalf("urlPrefixDenied(%q) = %v, want %v", tc.url, got, tc.deny)
		}
	}
}
