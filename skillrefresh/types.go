// Package skillrefresh implements the system-scoped ARTEX skill refresh
// pipeline: guarded source fetching, normalisation, drafting, deterministic
// managed-block rendering and validation, and diff/apply helpers.
//
// It never reads project/client/task/finding/OOB tables.
package skillrefresh

import (
	"encoding/json"
	"time"
)

// Caps bounds one rendered intel block and its entries.
type Caps struct {
	MaxEntries int `json:"max_entries"`
	MaxBytes   int `json:"max_block_chars"`
}

// Settings is the persisted skill refresh configuration (settings key
// skill_refresh.settings). Defaults are disabled.
type Settings struct {
	Enabled              bool   `json:"enabled"`
	IntervalSeconds      int    `json:"interval_seconds"`
	ModelProfileID       *int64 `json:"model_profile_id,omitempty"`
	AutoApplyMode        string `json:"auto_apply_mode"` // manual | trusted
	ItemTTLDays          int    `json:"item_ttl_days"`
	DailyInputTokenLimit int64  `json:"daily_input_token_limit"`
	MaxItemsPerSource    int    `json:"max_items_per_source"`
	MaxItemsPerRun       int    `json:"max_items_per_run"`
	MaxProposalsPerRun   int    `json:"max_proposals_per_run"`
	MaxEntries           int    `json:"max_entries"`
	MaxBlockBytes        int    `json:"max_block_bytes"`
	MaxItemAgeDays       int    `json:"max_item_age_days"`
	Locale               string `json:"locale,omitempty"`
}

// DefaultSettings returns the out-of-the-box configuration. Automatic skill
// refresh is on by default; every update still waits for operator review and
// auto-apply remains off.
func DefaultSettings() Settings {
	return Settings{
		Enabled:              true,
		IntervalSeconds:      86400,
		AutoApplyMode:        "manual",
		ItemTTLDays:          30,
		DailyInputTokenLimit: 200000,
		MaxItemsPerSource:    10,
		MaxItemsPerRun:       40,
		MaxProposalsPerRun:   6,
		MaxEntries:           8,
		MaxBlockBytes:        12288,
		MaxItemAgeDays:       120,
	}
}

// Normalize applies bounds and defaults.
func (s *Settings) Normalize() {
	d := DefaultSettings()
	if s.IntervalSeconds < 300 {
		s.IntervalSeconds = d.IntervalSeconds
	}
	if s.IntervalSeconds > 2592000 {
		s.IntervalSeconds = 2592000
	}
	if s.AutoApplyMode != "manual" && s.AutoApplyMode != "trusted" {
		s.AutoApplyMode = "manual"
	}
	if s.ItemTTLDays < 1 || s.ItemTTLDays > 365 {
		s.ItemTTLDays = d.ItemTTLDays
	}
	if s.DailyInputTokenLimit < 1000 {
		s.DailyInputTokenLimit = d.DailyInputTokenLimit
	}
	if s.MaxItemsPerSource < 1 || s.MaxItemsPerSource > 50 {
		s.MaxItemsPerSource = d.MaxItemsPerSource
	}
	if s.MaxItemsPerRun < 1 || s.MaxItemsPerRun > 200 {
		s.MaxItemsPerRun = d.MaxItemsPerRun
	}
	if s.MaxProposalsPerRun < 1 || s.MaxProposalsPerRun > 50 {
		s.MaxProposalsPerRun = d.MaxProposalsPerRun
	}
	if s.MaxEntries < 1 || s.MaxEntries > 30 {
		s.MaxEntries = d.MaxEntries
	}
	if s.MaxBlockBytes < 1024 || s.MaxBlockBytes > 65536 {
		s.MaxBlockBytes = d.MaxBlockBytes
	}
	if s.MaxItemAgeDays < 1 || s.MaxItemAgeDays > 3650 {
		s.MaxItemAgeDays = d.MaxItemAgeDays
	}
}

// ParseSettings decodes stored JSON over defaults.
func ParseSettings(raw string) Settings {
	s := DefaultSettings()
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &s)
	}
	s.Normalize()
	return s
}

// Entry is one rendered threat-intelligence note (all fields single-line).
type Entry struct {
	Topic        string   `json:"topic"`
	Guidance     string   `json:"guidance"`
	AppliesTo    string   `json:"applies_to"`
	EvidenceHint string   `json:"evidence_hint"`
	Guardrail    string   `json:"guardrail"`
	Date         string   `json:"date"`
	Citations    []string `json:"citations"`
}

// Update is one structured draft targeting one existing skill.
type Update struct {
	Skill     string  `json:"skill"`
	Summary   string  `json:"summary"`
	Rationale string  `json:"rationale"`
	Risk      string  `json:"risk"`
	Entries   []Entry `json:"entries"`
}

// DraftOutput is the strict JSON schema requested from the drafting model.
type DraftOutput struct {
	Updates []Update `json:"updates"`
}

// SourceRef is citation metadata rendered as a footnote line.
type SourceRef struct {
	RefKey       string `json:"ref_key"`
	Title        string `json:"title"`
	Publisher    string `json:"publisher,omitempty"`
	CanonicalURL string `json:"canonical_url"`
	Published    string `json:"published_at,omitempty"` // YYYY-MM-DD
	ContentSHA   string `json:"content_sha256,omitempty"`
	ItemID       *int64 `json:"item_id,omitempty"`
}

// FetchedItem is one normalised source item before persistence.
type FetchedItem struct {
	ExternalID   string
	CanonicalURL string
	Title        string
	Publisher    string
	Summary      string
	Body         []byte
	PublishedAt  *time.Time
	License      string
}
