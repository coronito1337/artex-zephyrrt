package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Bounty spend belongs in the main Costs view while the workspace is enabled.
// With ARTEX_BOUNTY=off the old rows stay out of that view; the program page
// still owns their presentation.
func TestCostSummaryIncludesBountyWhenEnabled(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	stamp := time.Now().UnixNano()

	profileName := fmt.Sprintf("t-cost-bounty-%d", stamp)
	model := fmt.Sprintf("t-bounty-model-%d", stamp)
	profileID, err := d.SaveProfile(&LLMProfile{
		Name: profileName, Format: "openai", Model: model, APIKey: "test-key",
		PriceInputPerM: 1, PriceOutputPerM: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var projectID int64
	if err := d.QueryRow(`INSERT INTO projects(name,slug,kind,engagement_mode,engagement_stage)
VALUES ($1,$2,'bounty','black_box','testing') RETURNING id`,
		fmt.Sprintf("cost bounty %d", stamp), fmt.Sprintf("cost-bounty-%d", stamp)).Scan(&projectID); err != nil {
		_ = d.DeleteProfile(profileID)
		t.Fatal(err)
	}
	task, err := d.CreateTaskWithOptions("cost bounty task", "test cost attribution", TaskCreateOptions{
		ProjectID: &projectID, TaskMode: TaskModeBounty,
	})
	if err != nil {
		_, _ = d.Exec(`DELETE FROM projects WHERE id=$1`, projectID)
		_ = d.DeleteProfile(profileID)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = d.Exec(`DELETE FROM llm_usage WHERE profile_name=$1`, profileName)
		_ = d.DeleteTask(task.ID)
		_, _ = d.Exec(`DELETE FROM projects WHERE id=$1`, projectID)
		_ = d.DeleteProfile(profileID)
	})
	if err := d.InsertLLMUsage(&LLMUsage{
		TaskID: fmt.Sprint(task.ID), Worker: "worker", Model: model, ProfileName: profileName,
		InputTokens: 1_000_000, Status: "ok",
	}); err != nil {
		t.Fatal(err)
	}

	hasModel := func(summary *CostSummary) bool {
		for _, row := range summary.ByModel {
			if row.Model == model {
				return true
			}
		}
		return false
	}

	t.Setenv("ARTEX_BOUNTY", "on")
	summary, err := d.CostSummary(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !hasModel(summary) {
		t.Fatal("Bounty model spend is missing from Costs while the workspace is enabled")
	}

	t.Setenv("ARTEX_BOUNTY", "off")
	summary, err = d.CostSummary(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if hasModel(summary) {
		t.Fatal("Bounty model spend is still in Costs while the workspace is disabled")
	}
}
