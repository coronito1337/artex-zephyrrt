package db

import "testing"

// TestProfileCopilotFormatRoundTrip pins the copilot format through the DB
// CHECK constraint and both column lists. A constraint written for the old
// five formats rejects the save outright, so this fails loudly instead of
// surfacing as "profile not found" at run time.
func TestProfileCopilotFormatRoundTrip(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })

	id, err := d.SaveProfile(&LLMProfile{
		Name: "t-copilot", Format: "copilot", Model: "gpt-5.4",
		APIKey: "github_pat_test", BaseURL: "", PriceInputPerM: 2,
	})
	if err != nil {
		t.Fatalf("SaveProfile(copilot): %v", err)
	}
	t.Cleanup(func() { d.Exec(`DELETE FROM llm_profiles WHERE id=$1`, id) })

	got, err := d.ProfileByID(id)
	if err != nil || got == nil {
		t.Fatalf("ProfileByID: %v", err)
	}
	if got.Format != "copilot" {
		t.Fatalf("format = %q, want copilot", got.Format)
	}
	if got.APIKey != "github_pat_test" {
		t.Fatal("the GitHub token did not round-trip")
	}

	// The list query uses the hint column list; it must read the same row and
	// mask the token without exposing it.
	all, err := d.ListProfiles()
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	found := false
	for _, p := range all {
		if p.ID == id {
			found = true
			if p.Format != "copilot" || p.PriceInputPerM != 2 {
				t.Fatalf("listed row = %+v", p)
			}
			if p.APIKeyHint != "…test" {
				t.Fatalf("hint = %q, want the last four characters", p.APIKeyHint)
			}
			if p.APIKey != "" {
				t.Fatal("the list query must never return the token")
			}
		}
	}
	if !found {
		t.Fatal("copilot profile missing from ListProfiles")
	}
}
