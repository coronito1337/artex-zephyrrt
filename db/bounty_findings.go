package db

import "context"

// ListFindingsByProject returns findings whose task belongs to projectID,
// newest first. It is the Bounty workspace's read path; the pentest Findings
// list filters bounty projects out separately.
func (d *DB) ListFindingsByProject(ctx context.Context, projectID int64, limit int) ([]*DBFinding, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.QueryContext(ctx, `
SELECT f.id FROM findings f JOIN tasks t ON t.id=f.task_id
WHERE t.project_id=$1 AND t.deleted_at IS NULL
ORDER BY f.created_at DESC, f.id DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]*DBFinding, 0, len(ids))
	for _, id := range ids {
		f, err := d.GetFinding(id)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
