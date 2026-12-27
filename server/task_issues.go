package server

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
)

// taskIssueDedupe is how long a repeated task-issue alert of the same kind is
// suppressed. Terminal hooks can fire more than once on a retried status write;
// an operator pause/resume/pause cycle is still reported after the window.
const taskIssueDedupe = time.Minute

// notifyTaskIssue records one task-level notification event. Delivery is
// best-effort: a notification problem must never affect the task.
func (s *Server) notifyTaskIssue(taskID int64, issueKind, reason string) {
	if s == nil || s.m == nil || s.m.pg == nil || taskID <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var recent bool
	if err := s.m.pg.QueryRowContext(ctx, `
SELECT EXISTS(
  SELECT 1 FROM notification_events
  WHERE kind=$1 AND snapshot->>'task_id'=$2 AND snapshot->>'issue_kind'=$3
    AND created_at > now() - make_interval(secs => $4)
)`, notify.EventTaskIssue, strconv.FormatInt(taskID, 10), issueKind, taskIssueDedupe.Seconds()).Scan(&recent); err == nil && recent {
		return
	}
	pt, err := s.m.pg.GetTask(taskID)
	if err != nil || pt == nil {
		log.Printf("[notify] task %d issue %s: load task: %v", taskID, issueKind, err)
		return
	}
	name := strings.TrimSpace(pt.Name)
	if name == "" {
		name = taskIssueName(pt)
	}
	projectName := pt.ProjectName
	if projectName == "" && pt.ProjectID > 0 {
		_ = s.m.pg.QueryRowContext(ctx, `SELECT name FROM projects WHERE id=$1`, pt.ProjectID).Scan(&projectName)
	}
	snap := notify.Snapshot{
		Kind:        notify.EventTaskIssue,
		TaskID:      taskID,
		ProjectID:   pt.ProjectID,
		ProjectName: projectName,
		TaskName:    name,
		IssueKind:   issueKind,
		Reason:      strings.TrimSpace(reason),
	}
	if _, err := s.m.pg.AddNotificationEvent(ctx, notify.EventTaskIssue, 0, snap); err != nil {
		log.Printf("[notify] task %d issue %s: record event: %v", taskID, issueKind, err)
	}
}

// taskIssueName derives a short human name for a task without an explicit name.
func taskIssueName(t *db.Task) string {
	if t == nil {
		return ""
	}
	for _, s := range []string{t.Description, t.Goal} {
		if line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0]); line != "" {
			if len([]rune(line)) > 120 {
				line = string([]rune(line)[:120])
			}
			return line
		}
	}
	return fmt.Sprintf("Task #%d", t.ID)
}

// notifyTerminalTaskIssue reports a terminal failure/timeout after the terminal
// hook ran. "done" is never an issue; a budget-exhausted run is reported with a
// distinct label.
func (s *Server) notifyTerminalTaskIssue(taskID string) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	id, err := strconv.ParseInt(taskID, 10, 64)
	if err != nil || id <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pt, err := s.m.pg.GetTask(id)
	if err != nil || pt == nil {
		return
	}
	switch pt.Status {
	case "failed":
		s.notifyTaskIssue(id, "failed", "task failed")
	case "timeout":
		var endReason string
		_ = s.m.pg.QueryRowContext(ctx, `SELECT COALESCE(end_reason,'') FROM tasks WHERE id=$1`, id).Scan(&endReason)
		if endReason == db.EndReasonBudget {
			s.notifyTaskIssue(id, "budget", "run budget exhausted; the task stopped after wrap-up")
			return
		}
		s.notifyTaskIssue(id, "timeout", "task timed out")
	}
}
