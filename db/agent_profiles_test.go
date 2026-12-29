package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// restoreAgentBindings puts the global agent bindings back after a test that
// applied or reassigned them.
func restoreAgentBindings(t *testing.T, d *DB, saved map[string]*int64) {
	t.Helper()
	for key, id := range saved {
		if err := d.SetAgentLLMProfile(key, id); err != nil {
			t.Errorf("restore agent %s binding: %v", key, err)
		}
	}
}

func snapshotAgentBindings(t *testing.T, d *DB) map[string]*int64 {
	t.Helper()
	agents, err := d.ListAgents()
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]*int64, len(agents))
	for _, a := range agents {
		out[a.Key] = a.LLMProfileID
	}
	return out
}

func TestAgentProfileCRUDApplyCaptureDefaults(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()

	stamp := time.Now().UnixNano()
	makeProfile := func(label string) int64 {
		t.Helper()
		id, err := d.SaveProfile(&LLMProfile{
			Name: fmt.Sprintf("ap-%s-%d", label, stamp), Format: "openai", Model: label + "-model", APIKey: "test-key",
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := makeProfile("first")
	second := makeProfile("second")
	saved := snapshotAgentBindings(t, d)
	t.Cleanup(func() {
		restoreAgentBindings(t, d, saved)
		_, _ = d.Exec(`DELETE FROM agent_profiles WHERE name LIKE $1`, fmt.Sprintf("ap-test-%d%%", stamp))
		_, _ = d.Exec(`DELETE FROM agent_profile_defaults WHERE module=$1`, fmt.Sprintf("test-%d", stamp))
		_, _ = d.Exec(`DELETE FROM llm_profiles WHERE id IN ($1,$2)`, first, second)
	})

	name := fmt.Sprintf("ap-test-%d", stamp)
	profile, err := d.SaveAgentProfile(ctx, 0, AgentProfileInput{
		Name:        "  " + name + "  ",
		Description: "  local models  ",
		Bindings:    map[string]*int64{"planner": &first, "worker": nil},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM agent_profiles WHERE id=$1`, profile.ID) })
	if profile.Name != name || profile.Description != "local models" {
		t.Fatalf("profile not normalized: %+v", profile)
	}
	if len(profile.Bindings) != 2 || profile.Bindings["planner"] == nil || *profile.Bindings["planner"] != first {
		t.Fatalf("bindings = %+v", profile.Bindings)
	}
	if bound, ok := profile.Bindings["worker"]; !ok || bound != nil {
		t.Fatalf("worker binding = %v present=%v, want explicit unbound", bound, ok)
	}

	// Duplicate names are rejected, including across the capture path.
	if _, err := d.SaveAgentProfile(ctx, 0, AgentProfileInput{Name: name}); !errors.Is(err, ErrAgentProfileNameConflict) {
		t.Fatalf("duplicate name error = %v, want %v", err, ErrAgentProfileNameConflict)
	}
	if _, err := d.CaptureAgentProfile(ctx, name, ""); !errors.Is(err, ErrAgentProfileNameConflict) {
		t.Fatalf("capture duplicate name error = %v, want %v", err, ErrAgentProfileNameConflict)
	}

	// Invalid references are rejected before touching the rows.
	if _, err := d.SaveAgentProfile(ctx, profile.ID, AgentProfileInput{
		Name: name, Bindings: map[string]*int64{"no_such_agent": &first},
	}); !errors.Is(err, ErrAgentProfileInvalid) {
		t.Fatalf("unknown agent error = %v, want %v", err, ErrAgentProfileInvalid)
	}
	bogus := int64(1 << 62)
	if _, err := d.SaveAgentProfile(ctx, profile.ID, AgentProfileInput{
		Name: name, Bindings: map[string]*int64{"planner": &bogus},
	}); !errors.Is(err, ErrAgentProfileInvalid) {
		t.Fatalf("unknown LLM profile error = %v, want %v", err, ErrAgentProfileInvalid)
	}

	// Apply writes the whole binding set, including the explicit unbind.
	if err := d.SetAgentLLMProfile("worker", &second); err != nil {
		t.Fatal(err)
	}
	agents, err := d.ApplyAgentProfile(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]*int64{}
	for _, a := range agents {
		byKey[a.Key] = a.LLMProfileID
	}
	if got := byKey["planner"]; got == nil || *got != first {
		t.Fatalf("planner binding after apply = %v, want %d", got, first)
	}
	if got := byKey["worker"]; got != nil {
		t.Fatalf("worker binding after apply = %v, want unbound", *got)
	}

	// Capture stores one row per current agent, including unbound ones.
	captured, err := d.CaptureAgentProfile(ctx, fmt.Sprintf("%s-captured", name), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM agent_profiles WHERE id=$1`, captured.ID) })
	var agentCount, bindingCount int
	if err := d.QueryRow(`SELECT count(*) FROM agents`).Scan(&agentCount); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT count(*) FROM agent_profile_bindings WHERE profile_id=$1`, captured.ID).Scan(&bindingCount); err != nil {
		t.Fatal(err)
	}
	if bindingCount != agentCount {
		t.Fatalf("captured bindings = %d, want one per agent (%d)", bindingCount, agentCount)
	}

	// Per-module defaults round-trip and clear.
	module := fmt.Sprintf("test-%d", stamp)
	if err := d.SetAgentProfileDefault(ctx, module, &profile.ID); err != nil {
		t.Fatal(err)
	}
	defaults, err := d.AgentProfileDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if defaults[module] != profile.ID {
		t.Fatalf("defaults[%q] = %d, want %d", module, defaults[module], profile.ID)
	}
	if err := d.SetAgentProfileDefault(ctx, module, nil); err != nil {
		t.Fatal(err)
	}
	defaults, err = d.AgentProfileDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := defaults[module]; ok {
		t.Fatalf("default %q was not cleared", module)
	}

	// Deleting an LLM profile clears the binding instead of leaving a dead id.
	if _, err := d.SaveAgentProfile(ctx, profile.ID, AgentProfileInput{
		Name: name, Bindings: map[string]*int64{"planner": &first, "worker": &second},
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteProfile(second); err != nil {
		t.Fatal(err)
	}
	reloaded, err := d.GetAgentProfile(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bound, ok := reloaded.Bindings["worker"]; !ok || bound != nil {
		t.Fatalf("worker binding after LLM profile delete = %v present=%v, want null", bound, ok)
	}

	if err := d.DeleteAgentProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetAgentProfile(profile.ID); !errors.Is(err, ErrAgentProfileNotFound) {
		t.Fatalf("after delete GetAgentProfile error = %v, want %v", err, ErrAgentProfileNotFound)
	}
}
