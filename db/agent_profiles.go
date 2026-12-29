package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

// AgentProfile is a named bundle of per-agent model choices. Operators keep one
// profile per working mode (local models, cloud models, cheap models, ...) and
// either apply it to the global agent bindings or attach it to a single run.
//
// A profile is the complete set of bindings captured when it was saved: a row
// with a nil LLMProfileID means the agent is explicitly unbound (it follows the
// run/task chain, else the global active profile). A missing key means the
// agent did not exist at save time and is left alone when the profile is
// applied.
type AgentProfile struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Bindings    map[string]*int64 `json:"bindings"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// AgentProfileInput is the write shape of an AgentProfile.
type AgentProfileInput struct {
	Name        string
	Description string
	Bindings    map[string]*int64
}

// AgentProfileSnapshot is the immutable copy carried by a task. Only non-nil
// bindings are stored: a role the profile leaves unbound keeps following the
// normal precedence for that run.
type AgentProfileSnapshot struct {
	ID       int64            `json:"id"`
	Name     string           `json:"name"`
	Bindings map[string]int64 `json:"bindings"`
}

// ProfileFor returns the LLM profile the snapshot pins one agent to.
func (s *AgentProfileSnapshot) ProfileFor(agentKey string) (int64, bool) {
	if s == nil || len(s.Bindings) == 0 {
		return 0, false
	}
	id, ok := s.Bindings[agentKey]
	if !ok || id <= 0 {
		return 0, false
	}
	return id, true
}

var (
	ErrAgentProfileNotFound     = errors.New("agent profile not found")
	ErrAgentProfileInvalid      = errors.New("invalid agent profile")
	ErrAgentProfileNameConflict = errors.New("agent profile name already exists")
)

const (
	// MaxAgentProfileNameRunes bounds a profile's user-visible name.
	MaxAgentProfileNameRunes = 80
	// MaxAgentProfileDescRunes bounds its description.
	MaxAgentProfileDescRunes = 500
)

const agentProfileCols = `id,name,COALESCE(description,''),created_at,updated_at`

func scanAgentProfile(sc interface{ Scan(...any) error }) (*AgentProfile, error) {
	var p AgentProfile
	err := sc.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.Bindings = map[string]*int64{}
	return &p, nil
}

// ListAgentProfiles loads every profile with its bindings, ordered by name.
func (d *DB) ListAgentProfiles() ([]*AgentProfile, error) {
	rows, err := d.Query(`SELECT ` + agentProfileCols + ` FROM agent_profiles ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AgentProfile
	ids := make([]int64, 0, 8)
	for rows.Next() {
		p, err := scanAgentProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	brows, err := d.Query(`SELECT profile_id, agent_key, llm_profile_id
FROM agent_profile_bindings WHERE profile_id = ANY($1::bigint[]) ORDER BY agent_key`, ids)
	if err != nil {
		return nil, err
	}
	defer brows.Close()
	byID := make(map[int64]*AgentProfile, len(out))
	for _, p := range out {
		byID[p.ID] = p
	}
	for brows.Next() {
		var (
			profileID int64
			agentKey  string
			llmID     sql.NullInt64
		)
		if err := brows.Scan(&profileID, &agentKey, &llmID); err != nil {
			return nil, err
		}
		p := byID[profileID]
		if p == nil {
			continue
		}
		if llmID.Valid {
			id := llmID.Int64
			p.Bindings[agentKey] = &id
		} else {
			p.Bindings[agentKey] = nil
		}
	}
	return out, brows.Err()
}

// GetAgentProfile loads one profile with its bindings.
func (d *DB) GetAgentProfile(id int64) (*AgentProfile, error) {
	if id <= 0 {
		return nil, ErrAgentProfileNotFound
	}
	p, err := scanAgentProfile(d.QueryRow(`SELECT `+agentProfileCols+` FROM agent_profiles WHERE id=$1`, id))
	if err == sql.ErrNoRows {
		return nil, ErrAgentProfileNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := d.Query(`SELECT agent_key, llm_profile_id FROM agent_profile_bindings
WHERE profile_id=$1 ORDER BY agent_key`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			agentKey string
			llmID    sql.NullInt64
		)
		if err := rows.Scan(&agentKey, &llmID); err != nil {
			return nil, err
		}
		if llmID.Valid {
			v := llmID.Int64
			p.Bindings[agentKey] = &v
		} else {
			p.Bindings[agentKey] = nil
		}
	}
	return p, rows.Err()
}

func normalizeAgentProfileInput(in AgentProfileInput) (AgentProfileInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" {
		return in, fmt.Errorf("%w: name is required", ErrAgentProfileInvalid)
	}
	if utf8.RuneCountInString(in.Name) > MaxAgentProfileNameRunes {
		return in, fmt.Errorf("%w: name exceeds %d characters", ErrAgentProfileInvalid, MaxAgentProfileNameRunes)
	}
	if utf8.RuneCountInString(in.Description) > MaxAgentProfileDescRunes {
		return in, fmt.Errorf("%w: description exceeds %d characters", ErrAgentProfileInvalid, MaxAgentProfileDescRunes)
	}
	for key, id := range in.Bindings {
		if strings.TrimSpace(key) == "" {
			return in, fmt.Errorf("%w: empty agent key", ErrAgentProfileInvalid)
		}
		if id != nil && *id <= 0 {
			return in, fmt.Errorf("%w: invalid LLM profile id for agent %q", ErrAgentProfileInvalid, key)
		}
	}
	return in, nil
}

// validateAgentProfileReferences checks that every referenced agent key and
// LLM profile exists, so the UI gets a readable error instead of an FK failure.
func validateAgentProfileReferences(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, bindings map[string]*int64) error {
	if len(bindings) == 0 {
		return nil
	}
	keys := make([]string, 0, len(bindings))
	profileIDs := make([]int64, 0, len(bindings))
	seen := map[int64]bool{}
	for key, id := range bindings {
		keys = append(keys, key)
		if id != nil && !seen[*id] {
			seen[*id] = true
			profileIDs = append(profileIDs, *id)
		}
	}
	var agentsFound int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM agents WHERE key = ANY($1::text[])`, keys).Scan(&agentsFound); err != nil {
		return err
	}
	if agentsFound != len(keys) {
		var missing string
		if err := q.QueryRowContext(ctx, `SELECT COALESCE(string_agg(k, ', '),'')
FROM unnest($1::text[]) k WHERE NOT EXISTS (SELECT 1 FROM agents a WHERE a.key=k)`, keys).Scan(&missing); err != nil {
			return err
		}
		return fmt.Errorf("%w: unknown agent key(s): %s", ErrAgentProfileInvalid, missing)
	}
	if len(profileIDs) == 0 {
		return nil
	}
	var profilesFound int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM llm_profiles WHERE id = ANY($1::bigint[])`, profileIDs).Scan(&profilesFound); err != nil {
		return err
	}
	if profilesFound != len(profileIDs) {
		var missing string
		if err := q.QueryRowContext(ctx, `SELECT COALESCE(string_agg(p::text, ', '),'')
FROM unnest($1::bigint[]) p WHERE NOT EXISTS (SELECT 1 FROM llm_profiles l WHERE l.id=p)`, profileIDs).Scan(&missing); err != nil {
			return err
		}
		return fmt.Errorf("%w: unknown LLM profile id(s): %s", ErrAgentProfileInvalid, missing)
	}
	return nil
}

func agentProfileUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// SaveAgentProfile creates (id=0) or replaces a profile and its whole binding
// set. The bindings map is authoritative: keys it does not mention are removed
// from the profile.
func (d *DB) SaveAgentProfile(ctx context.Context, id int64, in AgentProfileInput) (*AgentProfile, error) {
	in, err := normalizeAgentProfileInput(in)
	if err != nil {
		return nil, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := validateAgentProfileReferences(ctx, tx, in.Bindings); err != nil {
		return nil, err
	}
	if id == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO agent_profiles(name, description) VALUES ($1,$2) RETURNING id`,
			in.Name, in.Description).Scan(&id)
	} else {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE agent_profiles SET name=$2, description=$3 WHERE id=$1`,
			id, in.Name, in.Description)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				return nil, ErrAgentProfileNotFound
			}
		}
	}
	if err != nil {
		if agentProfileUniqueViolation(err) {
			return nil, ErrAgentProfileNameConflict
		}
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_profile_bindings WHERE profile_id=$1`, id); err != nil {
		return nil, err
	}
	for key, profileID := range in.Bindings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO agent_profile_bindings(profile_id, agent_key, llm_profile_id)
VALUES ($1,$2,$3)`, id, key, profileID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetAgentProfile(id)
}

// CaptureAgentProfile saves the current global agent bindings as a new profile.
func (d *DB) CaptureAgentProfile(ctx context.Context, name, description string) (*AgentProfile, error) {
	in, err := normalizeAgentProfileInput(AgentProfileInput{Name: name, Description: description})
	if err != nil {
		return nil, err
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO agent_profiles(name, description) VALUES ($1,$2) RETURNING id`,
		in.Name, in.Description).Scan(&id); err != nil {
		if agentProfileUniqueViolation(err) {
			return nil, ErrAgentProfileNameConflict
		}
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_profile_bindings(profile_id, agent_key, llm_profile_id)
SELECT $1, key, llm_profile_id FROM agents`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetAgentProfile(id)
}

// DeleteAgentProfile removes a profile. Tasks keep their own snapshot, so a
// deleted profile never changes a running task's models.
func (d *DB) DeleteAgentProfile(ctx context.Context, id int64) error {
	res, err := d.ExecContext(ctx, `DELETE FROM agent_profiles WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrAgentProfileNotFound
	}
	return nil
}

// applyAgentProfileTx writes one profile's bindings to the global agents table.
// Callers must already own the transaction. Agent rows are locked in id order
// (the order SetAgentLLMProfile/DeleteProfile use) so concurrent applies and
// per-agent edits serialize without deadlocking.
func applyAgentProfileTx(ctx context.Context, tx *sql.Tx, id int64) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_profiles WHERE id=$1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrAgentProfileNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, key FROM agents ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	agentIDs := map[string]int64{}
	for rows.Next() {
		var (
			agentID int64
			key     string
		)
		if err := rows.Scan(&agentID, &key); err != nil {
			rows.Close()
			return err
		}
		agentIDs[key] = agentID
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	brows, err := tx.QueryContext(ctx, `SELECT agent_key, llm_profile_id FROM agent_profile_bindings
WHERE profile_id=$1 ORDER BY agent_key`, id)
	if err != nil {
		return err
	}
	type binding struct {
		key string
		llm *int64
	}
	var bindings []binding
	referenced := map[int64]bool{}
	profileIDs := make([]int64, 0, 8)
	for brows.Next() {
		var (
			key   string
			llmID sql.NullInt64
		)
		if err := brows.Scan(&key, &llmID); err != nil {
			brows.Close()
			return err
		}
		b := binding{key: key}
		if llmID.Valid {
			v := llmID.Int64
			b.llm = &v
			if !referenced[v] {
				referenced[v] = true
				profileIDs = append(profileIDs, v)
			}
		}
		bindings = append(bindings, b)
	}
	if err := brows.Err(); err != nil {
		brows.Close()
		return err
	}
	if err := brows.Close(); err != nil {
		return err
	}
	// Lock the referenced profiles after the agents (same child -> parent order
	// the reference setters use). A profile deleted while this transaction was
	// waiting is absent here and its binding is written as unbound, mirroring
	// ON DELETE SET NULL.
	liveProfiles := map[int64]bool{}
	if len(profileIDs) > 0 {
		prows, err := tx.QueryContext(ctx, `SELECT id FROM llm_profiles
WHERE id = ANY($1::bigint[]) ORDER BY id FOR KEY SHARE`, profileIDs)
		if err != nil {
			return err
		}
		for prows.Next() {
			var pid int64
			if err := prows.Scan(&pid); err != nil {
				prows.Close()
				return err
			}
			liveProfiles[pid] = true
		}
		if err := prows.Err(); err != nil {
			prows.Close()
			return err
		}
		if err := prows.Close(); err != nil {
			return err
		}
	}
	for _, b := range bindings {
		agentID, ok := agentIDs[b.key]
		if !ok {
			continue
		}
		var target *int64
		if b.llm != nil && liveProfiles[*b.llm] {
			target = b.llm
		}
		if _, err := tx.ExecContext(ctx, `UPDATE agents SET llm_profile_id=$1 WHERE id=$2`, target, agentID); err != nil {
			return err
		}
	}
	return nil
}

// ApplyAgentProfile writes a profile's bindings to the global agent table and
// returns the refreshed agent list.
func (d *DB) ApplyAgentProfile(ctx context.Context, id int64) ([]*Agent, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := applyAgentProfileTx(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.ListAgents()
}

// AgentProfileDefaults returns the per-module default profile ids.
func (d *DB) AgentProfileDefaults(ctx context.Context) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT module, profile_id FROM agent_profile_defaults`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var (
			module string
			id     int64
		)
		if err := rows.Scan(&module, &id); err != nil {
			return nil, err
		}
		out[module] = id
	}
	return out, rows.Err()
}

// SetAgentProfileDefault stores (or clears, when profileID is nil) a module's
// default Agent Profile.
func (d *DB) SetAgentProfileDefault(ctx context.Context, module string, profileID *int64) error {
	module = strings.TrimSpace(module)
	if module == "" {
		return fmt.Errorf("%w: module is required", ErrAgentProfileInvalid)
	}
	if profileID == nil {
		_, err := d.ExecContext(ctx, `DELETE FROM agent_profile_defaults WHERE module=$1`, module)
		return err
	}
	if *profileID <= 0 {
		return fmt.Errorf("%w: invalid profile id", ErrAgentProfileInvalid)
	}
	var exists bool
	if err := d.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_profiles WHERE id=$1)`, *profileID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrAgentProfileNotFound
	}
	_, err := d.ExecContext(ctx, `INSERT INTO agent_profile_defaults(module, profile_id, updated_at)
VALUES ($1,$2,now())
ON CONFLICT (module) DO UPDATE SET profile_id=EXCLUDED.profile_id, updated_at=now()`, module, *profileID)
	return err
}

// agentProfileSnapshotTx copies a profile into the shape a task stores: only
// non-nil bindings, because an unbound role keeps the normal precedence on the
// run. Callers must own the transaction.
func agentProfileSnapshotTx(ctx context.Context, tx *sql.Tx, id int64) (*AgentProfileSnapshot, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM agent_profiles WHERE id=$1`, id).Scan(&name)
	if err == sql.ErrNoRows {
		return nil, ErrAgentProfileNotFound
	}
	if err != nil {
		return nil, err
	}
	snap := &AgentProfileSnapshot{ID: id, Name: name, Bindings: map[string]int64{}}
	rows, err := tx.QueryContext(ctx, `SELECT agent_key, llm_profile_id FROM agent_profile_bindings
WHERE profile_id=$1 AND llm_profile_id IS NOT NULL ORDER BY agent_key`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			key   string
			llmID int64
		)
		if err := rows.Scan(&key, &llmID); err != nil {
			return nil, err
		}
		snap.Bindings[key] = llmID
	}
	return snap, rows.Err()
}
