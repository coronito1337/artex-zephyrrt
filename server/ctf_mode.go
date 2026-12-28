package server

import "github.com/Autumn-27/artex/db"

// ctf reports whether the task runs in ctf mode. The mode is fixed at creation.
func (t *Task) ctf() bool { return t != nil && t.TaskMode == db.TaskModeCTF }

// bounty reports whether the task belongs to the Bounty workspace.
func (t *Task) bounty() bool { return t != nil && t.TaskMode == db.TaskModeBounty }

// ctfTask is Task.ctf by task id, false for an unknown task.
func (m *Manager) ctfTask(taskID string) bool {
	if m == nil {
		return false
	}
	t, _ := m.Task(taskID)
	return t.ctf()
}
