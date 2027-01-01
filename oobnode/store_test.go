package oobnode

import (
	"testing"
)

// openTestStore returns a Store backed by a fresh temp spool database. The
// sealing key is only needed for sealed payload fields, which these tests do
// not touch.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenStore(t.TempDir(), []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// TestMaxSessionSeqEmpty guards the empty-store case: MAX over no rows is NULL,
// which must read as 0 rather than an error or a bogus value. A panel comparing
// its cursor against a wrong high-water mark would reset on every poll.
func TestMaxSessionSeqEmpty(t *testing.T) {
	s := openTestStore(t)
	got, err := s.MaxSessionSeq()
	if err != nil {
		t.Fatalf("MaxSessionSeq on empty store: %v", err)
	}
	if got != 0 {
		t.Fatalf("MaxSessionSeq on empty store = %d, want 0", got)
	}
}

// TestMaxEventIDEmpty covers the same NULL case for the events table.
func TestMaxEventIDEmpty(t *testing.T) {
	s := openTestStore(t)
	got, err := s.MaxEventID()
	if err != nil {
		t.Fatalf("MaxEventID on empty store: %v", err)
	}
	if got != 0 {
		t.Fatalf("MaxEventID on empty store = %d, want 0", got)
	}
}

// TestMaxSessionSeqTracksSeq checks that the reported high-water mark matches
// the sequence nextSeqLocked assigns, which is what the panel's drift guard
// compares against.
func TestMaxSessionSeqTracksSeq(t *testing.T) {
	s := openTestStore(t)
	for i := 0; i < 3; i++ {
		if err := s.CreateSession(&Session{ID: NewUUID(), StartedAt: nowUTC(), LastActivityAt: nowUTC()}); err != nil {
			t.Fatalf("CreateSession %d: %v", i, err)
		}
	}
	seq, err := s.MaxSessionSeq()
	if err != nil {
		t.Fatalf("MaxSessionSeq: %v", err)
	}
	if seq == 0 {
		t.Fatal("MaxSessionSeq = 0 after 3 saved sessions, want > 0")
	}
	want, err := s.nextSeqLocked()
	if err != nil {
		t.Fatalf("nextSeqLocked: %v", err)
	}
	// nextSeqLocked is MAX+1, so the high-water mark must sit one below it.
	if seq+1 != want {
		t.Fatalf("MaxSessionSeq = %d, nextSeqLocked = %d, want seq+1 == next", seq, want)
	}
}

// TestMaxEventIDTracksEvents is the events counterpart: a stored event must be
// reflected in the high-water mark.
func TestMaxEventIDTracksEvents(t *testing.T) {
	s := openTestStore(t)
	for i := 0; i < 2; i++ {
		if _, err := s.AddEvent(&Event{Protocol: "http", ObservedAt: nowUTC(), Path: "/x"}); err != nil {
			t.Fatalf("AddEvent %d: %v", i, err)
		}
	}
	got, err := s.MaxEventID()
	if err != nil {
		t.Fatalf("MaxEventID: %v", err)
	}
	if got != 2 {
		t.Fatalf("MaxEventID = %d after 2 events, want 2", got)
	}
}
