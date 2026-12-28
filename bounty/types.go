// Package bounty reads bug bounty program scope and policy from HackerOne and
// Bugcrowd and normalizes it for the Bounty workspace. It never probes a target
// and never stores credentials; the caller seals the API token.
package bounty

import (
	"context"
	"errors"
)

// Platform names used in the database and API.
const (
	PlatformHackerOne = "hackerone"
	PlatformBugcrowd  = "bugcrowd"

	RegionUS = "us"
	RegionEU = "eu"
)

// Account is one per-user platform login. Token is the raw secret; callers must
// not log or return it.
type Account struct {
	Platform string
	Region   string
	Username string
	Token    string
}

// Program is the program metadata returned by a platform.
type Program struct {
	Platform   string
	Region     string
	Handle     string
	Name       string
	URL        string
	PolicyURL  string
	PolicyText string
	State      string
	Policy     map[string]any
	Rewards    map[string]any
	Raw        map[string]any
}

// Entry is one normalized scope entry. Kind is one of domain, url, ip, cidr,
// mobile, source, hardware, other. Effect is allow or deny.
type Entry struct {
	Kind               string
	Effect             string
	AssetType          string
	Value              string
	EligibleBounty     bool
	EligibleSubmission bool
	MaxSeverity        string
	Instruction        string
	RewardGroup        string
	TargetGroup        string
	Notes              string
	Normalized         map[string]any
}

// Snapshot is one complete program scope fetch.
type Snapshot struct {
	Program Program
	Entries []Entry
	Raw     map[string]any
}

// SubmittedReport is the platform answer to a report submission.
type SubmittedReport struct {
	ID  string
	URL string
}

// Client is the read/submit surface shared by the platform adapters.
type Client interface {
	ListPrograms(ctx context.Context) ([]Program, error)
	Fetch(ctx context.Context, handle string) (*Snapshot, error)
}

// Submitter is implemented by a platform that accepts report creation.
type Submitter interface {
	SubmitReport(ctx context.Context, handle string, draft ReportDraft) (*SubmittedReport, error)
}

// ReportDraft is the platform-neutral report input. Adapters map it to their own
// fields; empty optional fields are omitted.
type ReportDraft struct {
	Title                string
	VulnerabilityDetails string
	Impact               string
	Severity             string
	WeaknessExternalID   string // CWE-79
	WeaknessID           int64  // platform numeric weakness id, when known
	StructuredScopeID    int64  // platform numeric scope id, when known
	CustomFields         map[string]string
}

var (
	ErrUnauthorized = errors.New("platform rejected the token")
	ErrNotSupported = errors.New("platform does not support this operation")
)
