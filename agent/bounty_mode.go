package agent

import (
	"context"
	"fmt"
	"strings"
)

// BountyPolicy is the operator-confirmed program context of a bounty task. It
// is advisory in the prompt and enforced by the project scope/target gate; the
// fields here make the program rules visible to the planner and workers.
type BountyPolicy struct {
	Program       string
	Platform      string
	Handle        string
	PolicyText    string
	ScopeVersion  string
	ScopeSummary  string
	AllowCount    int
	DenyCount     int
	ReportOnly    bool
	AutomatedScan bool
	BruteForce    bool
	MaxPerSecond  int
}

type bountyModeKey struct{}

// WithBountyMode marks a run of a task in the Bounty workspace.
func WithBountyMode(ctx context.Context, p BountyPolicy) context.Context {
	return context.WithValue(ctx, bountyModeKey{}, p)
}

// BountyModeFrom returns the bounty policy of the run, if any.
func BountyModeFrom(ctx context.Context) (BountyPolicy, bool) {
	p, ok := ctx.Value(bountyModeKey{}).(BountyPolicy)
	return p, ok
}

// BountyGuidanceBlock is the code-owned system-prompt block for a bounty run.
// It is appended after the editable agent prompt, like the traffic and finding
// guidance blocks, so a prompt edit cannot remove the program boundary.
func BountyGuidanceBlock(p BountyPolicy) string {
	if strings.TrimSpace(p.Program) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n━━ Bug bounty program (authoritative context) ━━\n")
	fmt.Fprintf(&b, "Program: %s", p.Program)
	if p.Platform != "" {
		fmt.Fprintf(&b, " (%s", p.Platform)
		if p.Handle != "" {
			fmt.Fprintf(&b, " / %s", p.Handle)
		}
		b.WriteString(")")
	}
	b.WriteString("\n")
	if p.ScopeVersion != "" {
		fmt.Fprintf(&b, "Approved scope snapshot: %s; %d allow, %d deny entries.\n", p.ScopeVersion, p.AllowCount, p.DenyCount)
	}
	if p.ScopeSummary != "" {
		b.WriteString(p.ScopeSummary)
		b.WriteString("\n")
	}
	if p.PolicyText != "" {
		policy := strings.TrimSpace(p.PolicyText)
		const maxPolicy = 6000
		if len(policy) > maxPolicy {
			policy = policy[:maxPolicy] + "\n… (policy truncated; read the program page for the rest)"
		}
		b.WriteString("Program rules (excerpt; the operator-approved policy is authoritative):\n")
		b.WriteString(policy)
		b.WriteString("\n")
	}
	b.WriteString("Discipline:\n")
	b.WriteString("- Test only in-scope assets and actions the program allows. Deny wins; a redirect, DNS alias or proxy route to a denied host is denied.\n")
	b.WriteString("- Prioritize reportable, high-impact classes (broken access control, authn/session, business logic, injection, SSRF, file handling, races). Drop informational noise and theoretical findings.\n")
	b.WriteString("- Verify with a reproducible PoC and measured impact. Never use DoS, social engineering, physical testing or third-party data unless the program explicitly allows it.\n")
	b.WriteString("- Check existing findings and disclosed reports for duplicates before reporting; a duplicate is a failed report.\n")
	if p.MaxPerSecond > 0 {
		fmt.Fprintf(&b, "- Keep active request rate at or below %d per second per host.\n", p.MaxPerSecond)
	}
	if !p.AutomatedScan {
		b.WriteString("- Automated scanners are not confirmed for this program; ask the operator before running them.\n")
	}
	if !p.BruteForce {
		b.WriteString("- Credential brute force is not confirmed for this program; do not run it.\n")
	}
	if p.ReportOnly {
		b.WriteString("- Produce a platform-ready report draft; do not submit it. The operator reviews and submits.\n")
	}
	return b.String()
}
