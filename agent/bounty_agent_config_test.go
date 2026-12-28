package agent

import (
	"strings"
	"testing"
)

// The bounty seed must stay scope-agnostic: program policy and the matching
// skill decide what/how to test, while the prompt owns selection, validation,
// deduplication, reporting and timeboxing.
func TestBountyPromptIsScopeAgnostic(t *testing.T) {
	seed, ok := BuiltinPromptSeeds()["bounty"]
	if !ok {
		t.Fatal("bounty prompt seed missing")
	}
	for _, want := range []string{
		"any scope type",
		"Separation of responsibilities",
		"The relevant skill for the asset type",
		"Consult the matching skill before deep testing",
		"Payable impact over coverage",
		"Use the skill for the asset type",
		"Validation gate",
		"Duplicate and reportability gate",
		"Redact credentials",
		"Never submit yourself",
		"Declare the source of a fact",
	} {
		if !strings.Contains(seed, want) {
			t.Errorf("bounty prompt missing %q", want)
		}
	}
	for _, notWant := range []string{
		"solo pentest agent",
		"IDOR/BOLA/BFLA",
		"missing headers",
		"self-XSS",
	} {
		if strings.Contains(seed, notWant) {
			t.Errorf("bounty prompt still carries pentest/web-specific %q", notWant)
		}
	}
}

func TestBountyWrapupDefault(t *testing.T) {
	got := WrapupDefault("bounty")
	if got != bountyWrapUpDefault {
		t.Fatalf("WrapupDefault(bounty) = %q", got)
	}
	for _, want := range []string{
		"Stop probing now",
		"findings and leads with status",
		"single best next test",
		"Do not present an unverified lead as a finding",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("bounty wrap-up missing %q", want)
		}
	}
}
