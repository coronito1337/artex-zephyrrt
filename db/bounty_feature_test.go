package db

import "testing"

func TestBountyEnabled(t *testing.T) {
	for _, v := range []string{"", "on", "true", "1", "yes"} {
		t.Setenv("ARTEX_BOUNTY", v)
		if !BountyEnabled() {
			t.Fatalf("BountyEnabled() = false for %q", v)
		}
	}
	for _, v := range []string{"off", "0", "false", "no", "disabled", " OFF "} {
		t.Setenv("ARTEX_BOUNTY", v)
		if BountyEnabled() {
			t.Fatalf("BountyEnabled() = true for %q", v)
		}
	}
}
