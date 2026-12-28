package agent

import (
	"strings"
	"testing"
)

func TestBountyGuidanceBlock(t *testing.T) {
	ctx := WithBountyMode(t.Context(), BountyPolicy{
		Program: "Acme", Platform: "hackerone", Handle: "acme",
		PolicyText: "No DoS.", ScopeVersion: "#7", AllowCount: 3, DenyCount: 1,
		ReportOnly: true, MaxPerSecond: 2,
	})
	p, ok := BountyModeFrom(ctx)
	if !ok {
		t.Fatal("bounty mode not found")
	}
	block := BountyGuidanceBlock(p)
	for _, want := range []string{"Acme", "hackerone", "acme", "#7", "3 allow", "1 deny", "No DoS.", "2 per second", "do not submit"} {
		if !strings.Contains(block, want) {
			t.Fatalf("block missing %q:\n%s", want, block)
		}
	}
	if got := BountyGuidanceBlock(BountyPolicy{}); got != "" {
		t.Fatalf("empty policy produced %q", got)
	}
	long := BountyPolicy{Program: "Acme", PolicyText: strings.Repeat("x", 7000)}
	block = BountyGuidanceBlock(long)
	if len(block) > 7500 || !strings.Contains(block, "policy truncated") {
		t.Fatalf("long policy was not truncated (%d bytes)", len(block))
	}
}
