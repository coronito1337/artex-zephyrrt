package server

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Loot is the operator-facing inventory of files an agent left in a task's
// work directory: database dumps, extracted credentials, keys, archives and
// captures. The bytes stay in the workspace; this only classifies and lists
// them, and every path is a workspace-relative path usable by the existing
// /api/workspace read/download handlers.

const (
	lootMaxPerTask = 800
	lootMaxProject = 4000
	lootMaxDepth   = 8
)

type lootEntry struct {
	Path     string `json:"path"` // workspace-relative, forward slashes
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MTime    int64  `json:"mtime"` // unix millis
	Kind     string `json:"kind"`
	Likely   bool   `json:"likely"`
	TaskID   int64  `json:"task_id"`
	TaskName string `json:"task_name,omitempty"`
}

type lootListing struct {
	Scope     string      `json:"scope"` // task | project
	TaskID    int64       `json:"task_id,omitempty"`
	ProjectID int64       `json:"project_id,omitempty"`
	Entries   []lootEntry `json:"entries"`
	Scanned   int         `json:"scanned"`
	Truncated bool        `json:"truncated"`
}

// classifyLoot maps a filename to a coarse kind and whether it is likely
// operator-relevant loot. The byte content is never inspected.
func classifyLoot(name string) (kind string, likely bool) {
	l := strings.ToLower(strings.TrimSpace(name))
	ext := strings.ToLower(filepath.Ext(l))
	switch ext {
	case ".sql", ".sqlite", ".sqlite3", ".db", ".mdb", ".dump", ".bson", ".rdb":
		return "database", true
	case ".pem", ".key", ".p12", ".pfx", ".ppk", ".kdbx", ".asc", ".gpg", ".pub":
		return "key", true
	case ".zip", ".tar", ".gz", ".tgz", ".7z", ".rar", ".bz2", ".xz":
		return "archive", true
	case ".pcap", ".pcapng", ".har", ".burp":
		return "capture", true
	case ".env":
		return "credentials", true
	}
	strong := []struct {
		kind string
		kw   []string
	}{
		{"database", []string{"dump", "database", "sqldump", "db-backup", "db_backup"}},
		{"credentials", []string{"passw", "credential", "cred-", "secret", "token", "apikey", "api_key", "shadow", "htpasswd", "wp-config"}},
		{"key", []string{"id_rsa", "id_dsa", "id_ecdsa", "private_key", "private-key", "-----begin"}},
	}
	for _, s := range strong {
		for _, kw := range s.kw {
			if strings.Contains(l, kw) {
				return s.kind, true
			}
		}
	}
	switch ext {
	case ".conf", ".ini", ".yaml", ".yml", ".toml", ".xml", ".json":
		return "config", false
	case ".sh", ".py", ".ps1", ".rb", ".js", ".php", ".pl":
		return "script", false
	case ".txt", ".md", ".csv", ".log", ".html", ".htm":
		return "document", false
	}
	return "other", false
}

// scanTaskLoot walks one task's work directory. The task directory is resolved
// through the same confinement rules as the workspace browser, symlinks are
// skipped, and platform-internal subtrees are never exposed.
func (s *Server) scanTaskLoot(ctx context.Context, taskID int64, taskName string, limit int) ([]lootEntry, int, bool) {
	entries := []lootEntry{}
	if s.m == nil || s.m.dir == "" || taskID <= 0 {
		return entries, 0, false
	}
	relRoot := filepath.ToSlash(filepath.Join("tasks", strconv.FormatInt(taskID, 10)))
	cp, ok := s.wsResolveConfined(relRoot)
	if !ok {
		return entries, 0, false
	}
	if limit <= 0 || limit > lootMaxPerTask {
		limit = lootMaxPerTask
	}
	scanned := 0
	truncated := false
	walkErr := filepath.WalkDir(cp.realPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fs.SkipAll
		default:
		}
		relTask, rerr := filepath.Rel(cp.realPath, p)
		if rerr != nil {
			return nil
		}
		relTask = filepath.ToSlash(relTask)
		depth := 0
		if relTask != "." {
			depth = strings.Count(relTask, "/") + 1
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if relTask != "." && (name == ".git" || name == "node_modules" || name == "__pycache__" || name == ".venv") {
				return fs.SkipDir
			}
			if depth >= lootMaxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || !info.Mode().IsRegular() {
			return nil
		}
		relWorkspace := filepath.ToSlash(filepath.Join(relRoot, relTask))
		if workspaceRelativePathDenied(relWorkspace) {
			return nil
		}
		scanned++
		if len(entries) >= limit {
			truncated = true
			return fs.SkipAll
		}
		kind, likely := classifyLoot(d.Name())
		entries = append(entries, lootEntry{
			Path: relWorkspace, Name: d.Name(), Size: info.Size(), MTime: info.ModTime().UnixMilli(),
			Kind: kind, Likely: likely, TaskID: taskID, TaskName: taskName,
		})
		return nil
	})
	if walkErr != nil && !strings.Contains(walkErr.Error(), "skip") {
		// A partial walk is still useful; keep what was collected.
	}
	sortLoot(entries)
	return entries, scanned, truncated
}

func sortLoot(entries []lootEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Likely != entries[j].Likely {
			return entries[i].Likely
		}
		if entries[i].MTime != entries[j].MTime {
			return entries[i].MTime > entries[j].MTime
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}

// GET /api/tasks/{id}/loot
func (s *Server) pgTaskLoot(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	taskName := ""
	if t, ok := s.m.Task(strconv.FormatInt(id, 10)); ok && t != nil {
		taskName = strings.TrimSpace(t.lifecycleSnapshot().Name)
		if taskName == "" {
			taskName = strings.TrimSpace(t.Description)
		}
	}
	entries, scanned, truncated := s.scanTaskLoot(r.Context(), id, taskName, lootMaxPerTask)
	writeJSON(w, 200, lootListing{
		Scope: "task", TaskID: id, Entries: entries, Scanned: scanned, Truncated: truncated,
	})
}

// GET /api/projects/{id}/loot
func (s *Server) pgProjectLoot(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	tasks, err := s.m.pg.ListProjectTasks(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	entries := []lootEntry{}
	scanned := 0
	truncated := false
	for _, t := range tasks {
		if len(entries) >= lootMaxProject {
			truncated = true
			break
		}
		tid, _ := t["id"].(int64)
		if tid == 0 {
			continue
		}
		name, _ := t["name"].(string)
		if strings.TrimSpace(name) == "" {
			name, _ = t["description"].(string)
		}
		perTask := lootMaxProject - len(entries)
		if perTask > lootMaxPerTask {
			perTask = lootMaxPerTask
		}
		part, n, tr := s.scanTaskLoot(r.Context(), tid, strings.TrimSpace(name), perTask)
		entries = append(entries, part...)
		scanned += n
		if tr {
			truncated = true
		}
	}
	sortLoot(entries)
	writeJSON(w, 200, lootListing{
		Scope: "project", ProjectID: id, Entries: entries, Scanned: scanned, Truncated: truncated,
	})
}
