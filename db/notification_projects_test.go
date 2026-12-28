package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A notification channel project filter must be able to select a Bounty
// program's hidden project. The pentest project list deliberately excludes it,
// which previously made Bounty findings impossible to include in a scoped
// Telegram channel.
func TestListNotificationProjectsIncludesBounty(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	stamp := time.Now().UnixNano()

	newProject := func(kind, label string) int64 {
		t.Helper()
		var id int64
		if err := d.QueryRow(`INSERT INTO projects(name,slug,kind,engagement_mode,engagement_stage)
VALUES ($1,$2,$3,'black_box','testing') RETURNING id`,
			fmt.Sprintf("%s %d", label, stamp), fmt.Sprintf("%s-%d", label, stamp), kind).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	pentestID := newProject("pentest", "notify-pentest")
	bountyID := newProject("bounty", "notify-bounty")
	t.Cleanup(func() {
		cleanupExec(t, d, `DELETE FROM projects WHERE id IN ($1,$2)`, pentestID, bountyID)
	})

	projects, err := d.ListNotificationProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[int64]string{}
	for _, p := range projects {
		if p.ID == pentestID || p.ID == bountyID {
			found[p.ID] = p.Kind
		}
	}
	if found[pentestID] != "pentest" || found[bountyID] != "bounty" {
		t.Fatalf("notification projects missing kind: %+v", found)
	}
}
