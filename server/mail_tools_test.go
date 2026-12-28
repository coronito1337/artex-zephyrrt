package server

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

func TestMailToolsRespectWorkspaceAndTaskGrants(t *testing.T) {
	pg := openToolsPG(t)
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	u, err := pg.CreateUser(db.NewUser{Username: fmt.Sprintf("mail-tool-%d", suffix)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pg.Exec(`DELETE FROM users WHERE id=$1`, u.ID) }()
	pentest, err := pg.CreateProject(ctx, &db.Project{Name: fmt.Sprintf("Mail tools pentest %d", suffix), Kind: "pentest", CreatedBy: &u.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.DeleteProject(ctx, pentest.ID) }()
	bounty, err := pg.CreateProject(ctx, &db.Project{Name: fmt.Sprintf("Mail tools bounty %d", suffix), Kind: "bounty", CreatedBy: &u.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.DeleteProject(ctx, bounty.ID) }()

	makeMailbox := func(workspace, email string, caps []string) *db.Mailbox {
		ref := fmt.Sprintf("mail-tool-token-%s-%d", workspace, suffix)
		if _, _, err := pg.PutBlob(ctx, ref, "mail_token", []byte(`{"access_token":"test"}`)); err != nil {
			t.Fatal(err)
		}
		m, _, err := pg.UpsertMailbox(ctx, u.ID, workspace, "gmail", workspace+"-"+email, email, "", ref,
			[]string{"https://www.googleapis.com/auth/gmail.readonly"}, caps)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	pentestMail := makeMailbox("pentest", "pentest@example.test", []string{"read"})
	bountyMail := makeMailbox("bounty", "bounty@example.test", []string{"read", "send"})
	if err := pg.SetProjectMailboxes(ctx, pentest.ID, u.ID, []db.MailboxGrant{{MailboxID: pentestMail.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := pg.SetProjectMailboxes(ctx, bounty.ID, u.ID, []db.MailboxGrant{{MailboxID: bountyMail.ID, AllowSend: true}}); err != nil {
		t.Fatal(err)
	}
	pentestTask, err := pg.CreateTaskWithOptions("pentest task", "goal", db.TaskCreateOptions{ProjectID: &pentest.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pg.DeleteProject(ctx, pentest.ID) }()
	bountyTask, err := pg.CreateTaskWithOptions("bounty task", "goal", db.TaskCreateOptions{ProjectID: &bounty.ID, TaskMode: "bounty"})
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{m: &Manager{pg: pg}}
	runCtx := func(taskID int64) context.Context {
		return agent.WithRunInfo(ctx, agent.RunInfo{TaskID: taskID, ProjectID: 0})
	}
	pentestList, err := s.mailboxesForRun(runCtx(pentestTask.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(pentestList) != 1 || pentestList[0].ID != pentestMail.ID {
		t.Fatalf("pentest run mailboxes = %+v", pentestList)
	}
	bountyList, err := s.mailboxesForRun(runCtx(bountyTask.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(bountyList) != 1 || bountyList[0].ID != bountyMail.ID {
		t.Fatalf("bounty run mailboxes = %+v", bountyList)
	}

	// A task-level grant that points at the other workspace must not become
	// visible to the run.
	if err := pg.SetTaskMailboxes(ctx, pentestTask.ID, u.ID, []db.MailboxGrant{{MailboxID: bountyMail.ID}}); err != nil {
		t.Fatal(err)
	}
	pentestList, err = s.mailboxesForRun(runCtx(pentestTask.ID))
	if err != nil || len(pentestList) != 0 {
		t.Fatalf("cross-workspace task grant leaked: %+v err=%v", pentestList, err)
	}

	// The Bounty task can queue a send, but the tool only creates a pending
	// outbox row. It never sends directly.
	input, _ := json.Marshal(map[string]any{
		"mailbox_id": bountyMail.ID, "to": []string{"security@example.test"},
		"subject": "queued", "body": "body",
	})
	if _, err := s.toolSendMail().Call(runCtx(bountyTask.ID), input, &actool.ToolContext{}); err != nil {
		t.Fatal(err)
	}
	outbox, err := pg.ListMailOutbox(ctx, u.ID, "bounty", "pending")
	if err != nil || len(outbox) != 1 || outbox[0].Subject != "queued" {
		t.Fatalf("outbox = %+v err=%v", outbox, err)
	}

	// A read-only grant cannot queue a send.
	readOnlyTask, err := pg.CreateTaskWithOptions("read-only", "goal", db.TaskCreateOptions{ProjectID: &pentest.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := pg.SetTaskMailboxes(ctx, readOnlyTask.ID, u.ID, []db.MailboxGrant{{MailboxID: pentestMail.ID}}); err != nil {
		t.Fatal(err)
	}
	input, _ = json.Marshal(map[string]any{
		"mailbox_id": pentestMail.ID, "to": []string{"security@example.test"},
		"subject": "no", "body": "body",
	})
	res, err := s.toolSendMail().Call(runCtx(readOnlyTask.ID), input, &actool.ToolContext{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("read-only mailbox accepted an agent send request")
	}
}
