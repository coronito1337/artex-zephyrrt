package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/skillrefresh"
)

// cleanSingleLine collapses whitespace and validates a single-line field.
func srPlain(s string, max int) string {
	s = skillrefresh.CollapseWS(s)
	s = strings.NewReplacer("<", " ", ">", " ", "`", " ").Replace(s)
	s = skillrefresh.CollapseWS(s)
	s = strings.ReplaceAll(s, "artex:threat-intel", "artex intel")
	return srClip(s, max)
}

func normCiteKey(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	c = strings.Trim(c, "[](){} ")
	return c
}

// stageSkillRefreshProposal validates one drafted update, renders the managed
// block deterministically, checks patch discipline and the skill parser, and
// stores a pending proposal (or returns an existing deduped proposal as nil).
func (s *Server) stageSkillRefreshProposal(ctx context.Context, runID int64, st skillrefresh.Settings, sk skillrefresh.SkillInfo, u skillrefresh.Update, items map[string]skillrefresh.DraftItem, srcByID map[int64]*db.SkillRefreshSource, uid *int64, actor string) (*db.SkillRefreshProposal, []int64, error) {
	pg := s.m.pg
	caps := skillrefresh.Caps{MaxEntries: st.MaxEntries, MaxBytes: st.MaxBlockBytes}
	now := time.Now().UTC()

	refMap := map[string]string{}
	var srcRefs []skillrefresh.SourceRef
	var dbSources []db.SkillRefreshProposalSource
	var citedIDs []int64
	ensureRef := func(orig string) (string, bool) {
		it, ok := items[orig]
		if !ok {
			return "", false
		}
		if key, ok := refMap[orig]; ok {
			return key, true
		}
		key := fmt.Sprintf("S%d", len(srcRefs)+1)
		refMap[orig] = key
		title := srPlain(it.Title, 200)
		if title == "" {
			title = "Untitled source"
		}
		pub := srPlain(it.Publisher, 120)
		pubDate := ""
		if it.PublishedAt != nil {
			pubDate = it.PublishedAt.UTC().Format("2006-01-02")
		}
		id := it.ID
		srcRefs = append(srcRefs, skillrefresh.SourceRef{
			RefKey: key, Title: title, Publisher: pub, CanonicalURL: it.CanonicalURL,
			Published: pubDate, ContentSHA: it.ContentSHA256, ItemID: &id,
		})
		dbSources = append(dbSources, db.SkillRefreshProposalSource{
			RefKey: key, CanonicalURL: it.CanonicalURL, Title: title, Publisher: pub,
			PublishedAt: it.PublishedAt, ContentSHA256: it.ContentSHA256,
			EvidenceExcerpt: srClip(skillrefresh.CollapseWS(it.Summary), 500), ItemID: &id,
		})
		citedIDs = append(citedIDs, id)
		return key, true
	}

	var lastErr error
	var entries []skillrefresh.Entry
	for _, e := range u.Entries {
		if len(entries) >= caps.MaxEntries {
			break
		}
		var rawCites []string
		seenRaw := map[string]bool{}
		for _, c := range e.Citations {
			k := normCiteKey(c)
			if _, ok := items[k]; ok && !seenRaw[k] {
				seenRaw[k] = true
				rawCites = append(rawCites, k)
			}
		}
		if len(rawCites) == 0 {
			lastErr = errors.New("entry has no valid citations from this run")
			continue
		}
		date := strings.TrimSpace(e.Date)
		if _, derr := time.Parse("2006-01-02", date); derr != nil {
			date = now.Format("2006-01-02")
			if it, ok := items[rawCites[0]]; ok && it.PublishedAt != nil {
				date = it.PublishedAt.UTC().Format("2006-01-02")
			}
		}
		if d, derr := time.Parse("2006-01-02", date); derr == nil {
			if d.After(now.Add(48 * time.Hour)) {
				date = now.Format("2006-01-02")
			}
			if d.Before(now.AddDate(0, 0, -st.MaxItemAgeDays)) {
				lastErr = errors.New("entry date is older than the recency window")
				continue
			}
		}
		ce := skillrefresh.Entry{
			Topic:        srPlain(e.Topic, 120),
			Guidance:     srPlain(e.Guidance, 400),
			AppliesTo:    srPlain(e.AppliesTo, 200),
			EvidenceHint: srPlain(e.EvidenceHint, 240),
			Guardrail:    srPlain(e.Guardrail, 240),
			Date:         date,
			Citations:    []string{"S1"},
		}
		if ce.EvidenceHint == "" {
			ce.EvidenceHint = "Record a reproducible observation tied to the cited source before changing any finding."
		}
		if ce.Guardrail == "" {
			ce.Guardrail = "Stay inside the authorized scope and impact limits; do not treat source hosts as targets."
		}
		if ce.AppliesTo == "" {
			ce.AppliesTo = "Surfaces and versions named in the cited source"
		}
		if err := skillrefresh.ValidateEntry(ce, now); err != nil {
			lastErr = err
			continue
		}
		// Allocate citation keys only for entries that survived validation.
		finalCites := make([]string, 0, len(rawCites))
		for _, rc := range rawCites {
			if key, ok := ensureRef(rc); ok {
				finalCites = append(finalCites, key)
			}
		}
		if len(finalCites) == 0 {
			lastErr = errors.New("entry lost all citations")
			continue
		}
		ce.Citations = finalCites
		entries = append(entries, ce)
	}
	if len(entries) == 0 {
		if lastErr == nil {
			lastErr = errors.New("update has no entries")
		}
		return nil, nil, fmt.Errorf("validation rejected candidate: %v", lastErr)
	}
	block, err := skillrefresh.RenderBlock(skillrefresh.Update{Skill: sk.Name, Entries: entries}, srcRefs, caps)
	if err != nil {
		return nil, nil, fmt.Errorf("render block: %v", err)
	}
	current, err := s.readSkillFileBytes(sk.Name)
	if err != nil {
		return nil, nil, fmt.Errorf("read skill file: %v", err)
	}
	newContent, err := skillrefresh.ApplyBlock(current, block)
	if err != nil {
		return nil, nil, fmt.Errorf("compute patch: %v", err)
	}
	if err := skillrefresh.ValidateApplied(current, newContent, block); err != nil {
		return nil, nil, fmt.Errorf("patch validation: %v", err)
	}
	if err := verifySkillContent(sk.Name, newContent); err != nil {
		return nil, nil, fmt.Errorf("skill parser round-trip: %v", err)
	}
	rev, err := pg.LatestSkillRevision(ctx, sk.Name)
	if err == nil && rev == nil {
		if r, rerr := pg.RecordSkillRevision(ctx, sk.Name, current, "baseline", nil, nil, "baseline snapshot"); rerr == nil {
			rev = r
		}
	}
	baseRev := 0
	if rev != nil {
		baseRev = rev.Revision
	}
	summary := srPlain(u.Summary, 300)
	if summary == "" {
		summary = fmt.Sprintf("Update threat-intelligence notes for %s (%d entries)", sk.Name, len(entries))
	}
	rationale := srPlain(u.Rationale, 1000)
	risk := strings.ToLower(strings.TrimSpace(u.Risk))
	if risk != "low" && risk != "medium" && risk != "high" {
		risk = "low"
	}
	diff := skillrefresh.UnifiedDiff(string(current), string(newContent), sk.Name)
	prop := &db.SkillRefreshProposal{
		SkillName: sk.Name, BaseRevision: baseRev, BaseSHA256: skillSHA(current),
		Payload: block, BlockSHA256: skillSHA([]byte(block)), Diff: diff,
		Summary: summary, Rationale: rationale, Risk: risk,
	}
	if runID > 0 {
		rid := runID
		prop.RunID = &rid
	}
	createdProp, created, err := pg.CreateSkillRefreshProposal(ctx, prop, dbSources)
	if err != nil {
		return nil, nil, fmt.Errorf("store proposal: %v", err)
	}
	if !created {
		// Identical block already proposed earlier: dedupe/suppress.
		return nil, nil, nil
	}
	_ = pg.AddProjectAudit(ctx, nil, actor, "skill.refresh.proposal", "skill:"+sk.Name, map[string]any{
		"proposal_id": createdProp.ID, "run_id": runID, "risk": risk, "entries": len(entries), "sources": len(dbSources),
	})
	return createdProp, citedIDs, nil
}

// citedSourcesTrusted reports whether every cited source of a proposal is
// enabled, flagged auto_apply, and in the official/vendor trust tiers.
func (s *Server) citedSourcesTrusted(ctx context.Context, proposalID int64) bool {
	pg := s.m.pg
	cites, err := pg.SkillRefreshProposalSources(ctx, proposalID)
	if err != nil || len(cites) == 0 {
		return false
	}
	all, err := pg.ListSkillRefreshSources(ctx)
	if err != nil {
		return false
	}
	byID := map[int64]*db.SkillRefreshSource{}
	for _, src := range all {
		byID[src.ID] = src
	}
	for _, c := range cites {
		if c.ItemID == nil {
			return false
		}
		it, err := pg.GetSkillRefreshItem(ctx, *c.ItemID)
		if err != nil || it == nil {
			return false
		}
		src := byID[it.SourceID]
		if src == nil || !src.Enabled || !src.AutoApply {
			return false
		}
		if src.Trust != "official" && src.Trust != "vendor" {
			return false
		}
	}
	return true
}

func (s *Server) skillMDPath(name string) (string, error) {
	exists, cp, err := resolveSkillFile(s.skillDir, name, "SKILL.md")
	if err != nil {
		return "", err
	}
	if !exists || !cp.exists {
		return "", os.ErrNotExist
	}
	return cp.realPath, nil
}

// writeFileAtomic writes data to a temp file in the same directory, fsyncs,
// preserves the permission bits and renames over path.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".artex-skill-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(e error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return e
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(perm); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	// Best-effort directory fsync for durability of the rename.
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// applySkillRefreshProposal is the single apply path for operator approval and
// trusted auto-apply. It serializes file writes, re-checks the base hash,
// validates the candidate, atomically replaces SKILL.md, snapshots a revision
// and marks the proposal applied (with audit).
func (s *Server) applySkillRefreshProposal(ctx context.Context, proposalID int64, userID *int64, actor string, auto bool) (*db.SkillRefreshProposal, error) {
	pg := s.m.pg
	s.skillRefreshApplyMu.Lock()
	defer s.skillRefreshApplyMu.Unlock()

	prop, err := pg.GetSkillRefreshProposal(ctx, proposalID)
	if err != nil {
		return nil, err
	}
	if prop.Status != "pending" {
		return nil, fmt.Errorf("proposal is %s, not pending", prop.Status)
	}
	if !validSkillName(prop.SkillName) {
		return nil, errors.New("proposal has an invalid skill name")
	}
	if err := skillrefresh.ValidateRenderedBlock(prop.Payload); err != nil {
		return nil, fmt.Errorf("proposal block failed validation: %v", err)
	}
	path, err := s.skillMDPath(prop.SkillName)
	if err != nil {
		return nil, fmt.Errorf("skill file not found: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if skillSHA(current) != prop.BaseSHA256 {
		_ = pg.SetSkillRefreshProposalStatus(ctx, prop.ID, "pending", "stale", nil, "skill file changed since proposal was drafted", nil, false)
		return nil, errors.New("skill file changed since proposal was drafted; proposal marked stale")
	}
	newContent, err := skillrefresh.ApplyBlock(current, prop.Payload)
	if err != nil {
		return nil, fmt.Errorf("compute patch: %v", err)
	}
	if err := skillrefresh.ValidateApplied(current, newContent, prop.Payload); err != nil {
		return nil, fmt.Errorf("patch validation: %v", err)
	}
	if err := verifySkillContent(prop.SkillName, newContent); err != nil {
		return nil, fmt.Errorf("skill parser round-trip: %v", err)
	}
	perm := os.FileMode(0o644)
	if fi, serr := os.Stat(path); serr == nil {
		perm = fi.Mode().Perm()
	}
	claimed, err := pg.ClaimSkillRefreshProposal(ctx, prop.ID)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(path, newContent, perm); err != nil {
		_ = pg.SetSkillRefreshProposalStatus(ctx, claimed.ID, "applying", "failed", nil, "file write failed: "+err.Error(), nil, false)
		return nil, fmt.Errorf("write skill file: %w", err)
	}
	propRef := claimed.ID
	rev, rerr := pg.RecordSkillRevision(ctx, claimed.SkillName, newContent, "proposal", &propRef, userID, claimed.Summary)
	if rerr != nil {
		// Restore the previous content: filesystem and DB must not diverge.
		_ = writeFileAtomic(path, current, perm)
		_ = pg.SetSkillRefreshProposalStatus(ctx, claimed.ID, "applying", "failed", nil, "revision snapshot failed: "+rerr.Error(), nil, false)
		return nil, fmt.Errorf("record revision: %w", rerr)
	}
	if err := pg.SetSkillRefreshProposalStatus(ctx, claimed.ID, "applying", "applied", userID, "", &rev.Revision, auto); err != nil {
		return nil, fmt.Errorf("mark proposal applied: %w", err)
	}
	_ = pg.SupersedePendingProposals(ctx, claimed.SkillName, claimed.ID)
	action := "skill.refresh.approve"
	if auto {
		action = "skill.refresh.auto_apply"
	}
	_ = pg.AddProjectAudit(ctx, nil, actor, action, "skill:"+claimed.SkillName, map[string]any{
		"proposal_id": claimed.ID, "revision": rev.Revision, "auto_applied": auto, "risk": claimed.Risk,
	})
	return pg.GetSkillRefreshProposal(ctx, claimed.ID)
}

// rollbackSkill restores a prior snapshot as a new revision. Applied/rejected
// history is never rewritten; pending proposals become stale.
func (s *Server) rollbackSkill(ctx context.Context, name string, revision int, note, actor string, userID *int64) (*db.SkillRevision, error) {
	pg := s.m.pg
	if !validSkillName(name) {
		return nil, errors.New("invalid skill name")
	}
	s.skillRefreshApplyMu.Lock()
	defer s.skillRefreshApplyMu.Unlock()

	target, err := pg.GetSkillRevision(ctx, name, revision)
	if err != nil {
		return nil, fmt.Errorf("revision not found: %w", err)
	}
	content, err := pg.SkillRevisionContent(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("read revision snapshot: %w", err)
	}
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, errors.New("revision snapshot is empty")
	}
	if _, _, err := skillrefresh.ExtractBlock(content); err != nil {
		return nil, fmt.Errorf("revision snapshot has malformed markers: %v", err)
	}
	if err := verifySkillContent(name, content); err != nil {
		return nil, fmt.Errorf("revision snapshot does not parse: %v", err)
	}
	path, err := s.skillMDPath(name)
	if err != nil {
		return nil, fmt.Errorf("skill file not found: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	perm := os.FileMode(0o644)
	if fi, serr := os.Stat(path); serr == nil {
		perm = fi.Mode().Perm()
	}
	if err := writeFileAtomic(path, content, perm); err != nil {
		return nil, fmt.Errorf("write skill file: %w", err)
	}
	revNote := fmt.Sprintf("rollback to revision %d", revision)
	if n := srPlain(note, 200); n != "" {
		revNote += ": " + n
	}
	newRev, err := pg.RecordSkillRevision(ctx, name, content, "rollback", nil, userID, revNote)
	if err != nil {
		_ = writeFileAtomic(path, current, perm)
		return nil, fmt.Errorf("record rollback revision: %w", err)
	}
	_ = pg.MarkSkillProposalsStale(ctx, name, fmt.Sprintf("rolled back to revision %d", revision))
	_ = pg.AddProjectAudit(ctx, nil, actor, "skill.rollback", "skill:"+name, map[string]any{
		"restored_revision": revision, "new_revision": newRev.Revision,
	})
	return newRev, nil
}
