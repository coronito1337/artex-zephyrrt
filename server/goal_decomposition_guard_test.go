package server

import (
	"testing"

	"github.com/Autumn-27/artex/db"
)

// A freshly created task has no goal node until its first decomposition
// finishes. taskNeedsGoalDecomposition is what keeps startup/resume/open from
// running the engine goalless (which used to settle "all goals met" immediately).
func TestTaskNeedsGoalDecompositionUntilFirstGoal(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()

	task, err := m.CreateTaskWithOptions("decomposition guard", "prove the guard", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = m.DeleteTask(task.ID, DeleteTaskOptions{}) })

	if !taskNeedsGoalDecomposition(task) {
		t.Fatal("a task without any goal node was reported as having completed decomposition")
	}

	s := &Server{m: m}
	s.skipGoalDecomposition(task) // same raw-goal seeding the skip path uses
	if taskNeedsGoalDecomposition(task) {
		t.Fatal("a task with a goal node still reported a pending decomposition")
	}
}
