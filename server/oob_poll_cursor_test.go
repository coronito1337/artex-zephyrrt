package server

import "testing"

// TestCursorAheadOfNode covers the drift guard that decides whether a stored
// poll cursor has outlived the node's sequence space.
//
// The failure it prevents is silent and permanent: the node's spool rebuilds
// and its sequence restarts at 1, while the panel keeps a cursor from the old
// space. "updated_seq > cursor" then matches nothing, ListSessionsAfter echoes
// the cursor back unchanged, and the panel mirrors no session ever again.
func TestCursorAheadOfNode(t *testing.T) {
	ptr := func(v int64) *int64 { return &v }
	tests := []struct {
		name   string
		cursor string
		max    *int64
		want   bool
	}{
		// An older node reports no high-water mark. Nothing can be decided, so
		// the cursor must be left alone; resetting here would loop forever
		// because the sync could never advance past zero.
		{"nil max is never a drift", "12", nil, false},
		{"empty cursor is not a drift", "", ptr(6), false},
		{"cursor past the sequence is a drift", "12", ptr(6), true},
		{"cursor at the high-water mark is fine", "6", ptr(6), false},
		{"cursor below the high-water mark is fine", "3", ptr(6), false},
		{"empty sequence with a cursor is a drift", "5", ptr(0), true},
		{"empty sequence with a zero cursor is fine", "0", ptr(0), false},
		// A corrupt cursor cannot be compared; leave it to the node.
		{"non-numeric cursor is ignored", "abc", ptr(6), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cursorAheadOfNode(tc.cursor, tc.max); got != tc.want {
				t.Fatalf("cursorAheadOfNode(%q, %v) = %v, want %v", tc.cursor, tc.max, got, tc.want)
			}
		})
	}
}
