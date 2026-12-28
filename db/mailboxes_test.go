package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestMailboxWorkspaceGrantsAndOutbox(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	ctx := context.Background()
	suffix := time.Now().UnixNano()
	u, err := d.CreateUser(NewUser{Username: fmt.Sprintf("mail-test-%d", suffix)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = d.Exec(`DELETE FROM users WHERE id=$1`, u.ID) }()
	p, err := d.CreateProject(ctx, &Project{Name: fmt.Sprintf("Mail test %d", suffix), Kind: "pentest", CreatedBy: &u.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.DeleteProject(ctx, p.ID) }()

	ref := fmt.Sprintf("mail-token-test-%d", suffix)
	if _, _, err := d.PutBlob(ctx, ref, "mail_token", []byte(`{"access_token":"a"}`)); err != nil {
		t.Fatal(err)
	}
	mailbox, oldRef, err := d.UpsertMailbox(ctx, u.ID, "pentest", "gmail", "google-sub-1", "user@example.test", "Test mailbox", ref,
		[]string{"https://www.googleapis.com/auth/gmail.readonly"}, []string{"read"})
	if err != nil {
		t.Fatal(err)
	}
	if oldRef != "" || mailbox.ID == 0 || mailbox.Status != "connected" {
		t.Fatalf("upsert = %+v old=%q", mailbox, oldRef)
	}
	list, err := d.ListMailboxes(ctx, u.ID, "pentest")
	if err != nil || len(list) != 1 || list[0].EmailAddress != "user@example.test" {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if _, err := d.ListMailboxes(ctx, u.ID, "bounty"); err != nil {
		t.Fatal(err)
	}

	if err := d.SetProjectMailboxes(ctx, p.ID, u.ID, []MailboxGrant{{MailboxID: mailbox.ID, AllowSend: false}}); err != nil {
		t.Fatal(err)
	}
	grants, err := d.ListProjectMailboxes(ctx, p.ID)
	if err != nil || len(grants) != 1 || grants[0].ID != mailbox.ID {
		t.Fatalf("grants = %+v err=%v", grants, err)
	}
	if err := d.SetProjectMailboxes(ctx, p.ID, u.ID, nil); err != nil {
		t.Fatal(err)
	}
	grants, _ = d.ListProjectMailboxes(ctx, p.ID)
	if len(grants) != 0 {
		t.Fatalf("grants were not cleared: %+v", grants)
	}

	outbox, err := d.CreateMailOutbox(ctx, mailbox.ID, u.ID, nil, nil, "agent", []string{"target@example.test"}, nil, nil, "hello", "body")
	if err != nil {
		t.Fatal(err)
	}
	if outbox.Status != "pending" || len(outbox.To) != 1 {
		t.Fatalf("outbox = %+v", outbox)
	}
	claimed, err := d.ClaimMailOutbox(ctx, outbox.ID, u.ID)
	if err != nil || claimed.Status != "approved" {
		t.Fatalf("claim = %+v err=%v", claimed, err)
	}
	if _, err := d.ClaimMailOutbox(ctx, outbox.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second claim err = %v", err)
	}
	if err := d.CompleteMailOutbox(ctx, outbox.ID, "provider-id", nil); err != nil {
		t.Fatal(err)
	}
	finished, err := d.GetMailOutbox(ctx, outbox.ID, u.ID)
	if err != nil || finished.Status != "sent" || finished.ProviderMessageID != "provider-id" {
		t.Fatalf("finished = %+v err=%v", finished, err)
	}

	if err := d.DeleteMailbox(ctx, mailbox.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetMailbox(ctx, mailbox.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted mailbox lookup err = %v", err)
	}
	if _, err := d.GetBlob(ctx, ref); !errors.Is(err, ErrBlobNotFound) {
		t.Fatalf("token blob still exists: %v", err)
	}
}
