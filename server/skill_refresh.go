package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/internal/browserheaders"
	"github.com/Autumn-27/artex/skillrefresh"
	"github.com/Autumn-27/norma/llm"
)

const (
	skillRefreshSettingsKey = "skill_refresh.settings"
	skillRefreshSeedKey     = "skill_refresh.default_sources_seeded.v1"
	skillRefreshAdvisoryKey = int64(0x6172746578) // "artex"
	skillRefreshMaxBody     = 64 << 10
)

// skillSourceCatalogEntry is a built-in source suggestion. Catalog entries are
// not configured sources; operators add them explicitly. Entries marked Default
// are seeded once on first startup so a fresh install has useful sources without
// manual setup. They still require operator approval before any skill changes.
type skillSourceCatalogEntry struct {
	Key           string   `json:"key"`
	Name          string   `json:"name"`
	URL           string   `json:"url"`
	Kind          string   `json:"kind"`
	Trust         string   `json:"trust"`
	Description   string   `json:"description"`
	TargetSkills  []string `json:"target_skills"`
	AutoApply     bool     `json:"auto_apply"`
	PollIntervalS int      `json:"poll_interval_s"`
	Default       bool     `json:"default"`
}

func skillSourceCatalog() []skillSourceCatalogEntry {
	return []skillSourceCatalogEntry{
		// Popular research, community and vendor sources seeded for a new install.
		{Key: "portswigger-research", Name: "PortSwigger Research", URL: "https://portswigger.net/research/rss", Kind: "rss", Trust: "vendor", Description: "PortSwigger Web Security Research articles.", TargetSkills: []string{"owasp-top10-2025", "api-security", "common-vulnerabilities"}, PollIntervalS: 43200, Default: true},
		{Key: "portswigger-academy", Name: "PortSwigger Web Security Academy", URL: "https://portswigger.net/web-security", Kind: "html_page", Trust: "vendor", Description: "PortSwigger Web Security Academy topics and labs.", TargetSkills: []string{"owasp-top10-2025", "api-security", "common-vulnerabilities"}, PollIntervalS: 172800, Default: true},
		{Key: "infosec-exchange", Name: "infosec.exchange #infosec", URL: "https://infosec.exchange/tags/infosec.rss", Kind: "rss", Trust: "community", Description: "Infosec community posts from the infosec.exchange Mastodon instance.", TargetSkills: []string{"black-box-engagement", "owasp-top10-2025", "common-vulnerabilities"}, PollIntervalS: 43200, Default: true},
		{Key: "cvefeed-latest", Name: "CVEfeed latest CVEs", URL: "https://cvefeed.io/rssfeed/latest.xml", Kind: "rss", Trust: "community", Description: "Recently published CVE records.", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 43200, Default: true},
		{Key: "nvd-recent", Name: "NVD recently published CVEs", URL: "https://services.nvd.nist.gov/rest/json/cves/2.0?resultsPerPage=20", Kind: "json_api", Trust: "official", Description: "NVD CVE API 2.0 feed sample (most recent 20).", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "cisa-kev", Name: "CISA Known Exploited Vulnerabilities", URL: "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json", Kind: "json_api", Trust: "official", Description: "CISA KEV catalog (JSON). Useful for prioritizing known-exploited vulnerabilities. Some networks receive HTTP 403 from cisa.gov.", TargetSkills: []string{"owasp-top10-2025", "common-vulnerabilities"}, PollIntervalS: 86400},
		{Key: "github-advisories", Name: "GitHub Security Advisories", URL: "https://api.github.com/advisories?per_page=20", Kind: "json_api", Trust: "official", Description: "GitHub Advisory Database global feed.", TargetSkills: []string{"common-vulnerabilities", "api-security"}, PollIntervalS: 43200, Default: true},
		{Key: "dfir-report", Name: "The DFIR Report", URL: "https://thedfirreport.com/feed/", Kind: "rss", Trust: "research", Description: "DFIR intrusion case studies and detection notes.", TargetSkills: []string{"black-box-engagement", "common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "sans-isc", Name: "SANS Internet Storm Center", URL: "https://isc.sans.edu/rssfeed.xml", Kind: "rss", Trust: "research", Description: "SANS ISC daily security diary and threat observations.", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "microsoft-security", Name: "Microsoft Security Blog", URL: "https://www.microsoft.com/security/blog/feed/", Kind: "rss", Trust: "vendor", Description: "Microsoft security research and product advisories.", TargetSkills: []string{"cloud-k8s-audit", "common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "unit42", Name: "Palo Alto Unit 42", URL: "https://unit42.paloaltonetworks.com/feed/", Kind: "rss", Trust: "vendor", Description: "Unit 42 threat research and incident analysis.", TargetSkills: []string{"black-box-engagement", "common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "talos", Name: "Cisco Talos", URL: "https://blog.talosintelligence.com/rss/", Kind: "rss", Trust: "vendor", Description: "Cisco Talos threat intelligence and vulnerability research.", TargetSkills: []string{"black-box-engagement", "common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "cloudflare-security", Name: "Cloudflare Security Blog", URL: "https://blog.cloudflare.com/tag/security/rss/", Kind: "rss", Trust: "vendor", Description: "Cloudflare security engineering and threat research.", TargetSkills: []string{"cloud-k8s-audit", "api-security", "common-vulnerabilities"}, PollIntervalS: 86400, Default: true},
		{Key: "project-zero", Name: "Google Project Zero", URL: "https://googleprojectzero.blogspot.com/feeds/posts/default", Kind: "atom", Trust: "research", Description: "Project Zero research blog feed.", TargetSkills: []string{"binary-security-review", "owasp-top10-2025"}, PollIntervalS: 86400, Default: true},
		{Key: "owasp-wstg-releases", Name: "OWASP WSTG releases", URL: "https://github.com/OWASP/wstg/releases.atom", Kind: "atom", Trust: "official", Description: "OWASP Web Security Testing Guide release notes.", TargetSkills: []string{"owasp-top10-2025", "api-security"}, PollIntervalS: 86400, Default: true},
		{Key: "nuclei-templates-releases", Name: "Nuclei Templates releases", URL: "https://github.com/projectdiscovery/nuclei-templates/releases.atom", Kind: "atom", Trust: "vendor", Description: "Nuclei templates release notes.", TargetSkills: []string{"nuclei-scan"}, PollIntervalS: 86400, Default: true},
		// More suggestions; not seeded automatically.
		{Key: "cisa-advisories-rss", Name: "CISA Cybersecurity Advisories", URL: "https://www.cisa.gov/cybersecurity-advisories/all.xml", Kind: "rss", Trust: "official", Description: "CISA advisories RSS/Atom feed. Some deployments receive HTTP 403 and should leave it disabled.", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400},
		{Key: "owasp-top10-page", Name: "OWASP Top 10", URL: "https://owasp.org/Top10/", Kind: "html_page", Trust: "official", Description: "OWASP Top 10 overview page.", TargetSkills: []string{"owasp-top10-2025"}, PollIntervalS: 172800},
		{Key: "hacker-news", Name: "The Hacker News", URL: "https://feeds.feedburner.com/TheHackersNews", Kind: "rss", Trust: "community", Description: "The Hacker News security news feed.", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400},
		{Key: "krebs-security", Name: "Krebs on Security", URL: "https://krebsonsecurity.com/feed/", Kind: "rss", Trust: "community", Description: "Krebs on Security investigations and reporting.", TargetSkills: []string{"common-vulnerabilities", "owasp-top10-2025"}, PollIntervalS: 86400},
		{Key: "mitre-attack-enterprise", Name: "MITRE ATT&CK Enterprise (STIX sample)", URL: "https://raw.githubusercontent.com/mitre-attack/attack-stix-data/master/enterprise-attack/enterprise-attack.json", Kind: "attack", Trust: "official", Description: "MITRE ATT&CK STIX collection (large; may exceed the 2 MiB fetch cap).", TargetSkills: []string{"owasp-top10-2025", "black-box-engagement"}, PollIntervalS: 259200},
	}
}

// skillRefreshSeedDefaultSources installs the Default catalog entries once. It
// never overwrites an existing URL and never re-adds a source the operator later
// deletes (the marker setting records that seeding was attempted).
func (s *Server) skillRefreshSeedDefaultSources(ctx context.Context) {
	pg := s.m.pg
	if _, ok, err := pg.GetSetting(skillRefreshSeedKey); err != nil || ok {
		if err != nil {
			slog.Warn("[skill-refresh] read default-source seed marker", "err", err)
		}
		return
	}
	existing, err := pg.ListSkillRefreshSources(ctx)
	if err != nil {
		slog.Warn("[skill-refresh] list sources before seeding defaults", "err", err)
		return
	}
	have := map[string]bool{}
	for _, src := range existing {
		have[src.URL] = true
	}
	added, failed := 0, 0
	for _, entry := range skillSourceCatalog() {
		if !entry.Default || have[entry.URL] {
			continue
		}
		_, cerr := pg.CreateSkillRefreshSource(ctx, db.SkillRefreshSourceInput{
			Name: entry.Name, Kind: entry.Kind, URL: entry.URL, Enabled: true, Trust: entry.Trust,
			AutoApply: false, PollIntervalS: entry.PollIntervalS, TargetSkills: entry.TargetSkills,
		}, "")
		if cerr != nil {
			failed++
			slog.Warn("[skill-refresh] seed default source", "source", entry.Name, "err", cerr)
			continue
		}
		added++
	}
	if err := pg.SetSetting(skillRefreshSeedKey, "1"); err != nil {
		slog.Warn("[skill-refresh] save default-source seed marker", "err", err)
	}
	slog.Info("[skill-refresh] default sources seeded", "added", added, "failed", failed)
}

// ---------- settings ----------

func (s *Server) skillRefreshLoadSettings() (skillrefresh.Settings, error) {
	if s.m == nil || s.m.pg == nil {
		return skillrefresh.DefaultSettings(), errors.New("database unavailable")
	}
	raw, _, err := s.m.pg.GetSetting(skillRefreshSettingsKey)
	if err != nil {
		return skillrefresh.DefaultSettings(), err
	}
	return skillrefresh.ParseSettings(raw), nil
}

func (s *Server) skillRefreshSaveSettings(st skillrefresh.Settings) error {
	st.Normalize()
	if st.AutoApplyMode == "trusted" && !st.Enabled {
		// Allowed to persist but never applies while disabled.
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return s.m.pg.SetSetting(skillRefreshSettingsKey, string(raw))
}

func (s *Server) skillRefreshCaps(st skillrefresh.Settings) skillrefresh.Caps {
	return skillrefresh.Caps{MaxEntries: st.MaxEntries, MaxBytes: st.MaxBlockBytes}
}

// ---------- skills on disk ----------

func (s *Server) readSkillFileBytes(name string) ([]byte, error) {
	exists, cp, err := resolveSkillFile(s.skillDir, name, "SKILL.md")
	if err != nil {
		return nil, err
	}
	if !exists || !cp.exists {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(cp.realPath)
}

// skillCatalog lists existing skills with their description and current managed
// block. It never touches project/client/task/finding tables.
func (s *Server) skillCatalog() ([]skillrefresh.SkillInfo, error) {
	reg, err := loadSkillsConfined(s.skillDir)
	if err != nil {
		return nil, err
	}
	out := make([]skillrefresh.SkillInfo, 0, len(reg.List()))
	for _, sk := range reg.List() {
		if sk.Dir == "" {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(sk.Dir, "SKILL.md"))
		if rerr != nil {
			continue
		}
		block, _, berr := skillrefresh.ExtractBlock(raw)
		if berr != nil {
			block = ""
		}
		content := string(raw)
		if len(content) > 64<<10 {
			content = content[:64<<10]
		}
		out = append(out, skillrefresh.SkillInfo{
			Name: sk.Name, Description: sk.Description, Content: content, Block: block,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// verifySkillContent runs a candidate SKILL.md through the real skill parser in
// an isolated temp directory. The live skills directory is not touched.
func verifySkillContent(name string, content []byte) error {
	tmp, err := os.MkdirTemp("", "artex-skillcheck-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), content, 0o644); err != nil {
		return err
	}
	return verifySkillFile(tmp, name, nil)
}

func skillSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func srClip(s string, max int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max]))
}

// ---------- scheduler ----------

// startSkillRefreshScheduler starts the single system worker that checks
// whether a refresh run is due. Automatic checks are on by default; operators
// can switch them off without losing sources or pending suggestions.
func (s *Server) startSkillRefreshScheduler() {
	if s.m == nil || s.m.pg == nil || s.skillDir == "" {
		return
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.skillRefreshWG.Add(1)
	go func() {
		defer s.skillRefreshWG.Done()
		s.skillRefreshSeedDefaultSources(ctx)
		s.skillRefreshStartupReconcile(ctx)
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.skillRefreshScheduledTick(ctx)
			}
		}
	}()
}

func (s *Server) skillRefreshStartupReconcile(ctx context.Context) {
	pg := s.m.pg
	// Leftover applying proposals are failed after a crash; the live file hash
	// is reconciled into a recovery revision below.
	if props, err := pg.ListSkillRefreshProposals(ctx, "applying", "", 100); err == nil {
		for _, p := range props {
			_ = pg.SetSkillRefreshProposalStatus(ctx, p.ID, "applying", "failed", nil, "interrupted by panel restart", nil, false)
		}
	}
	if runs, err := pg.ListSkillRefreshRuns(ctx, 20); err == nil {
		for _, r := range runs {
			if r.Status == "running" {
				r.Status = "failed"
				r.Error = strings.TrimSpace(r.Error + " interrupted by panel restart")
				_ = pg.FinishSkillRefreshRun(context.Background(), r)
			}
		}
	}
	if skills, err := s.skillCatalog(); err == nil && len(skills) > 0 {
		if err := s.reconcileSkillRevisions(ctx, skills); err != nil {
			slog.Warn("[skill-refresh] startup reconcile", "err", err)
		}
	}
}

func (s *Server) skillRefreshScheduledTick(ctx context.Context) {
	st, err := s.skillRefreshLoadSettings()
	if err != nil || !st.Enabled {
		return
	}
	if ctx.Err() != nil {
		return
	}
	runs, err := s.m.pg.ListSkillRefreshRuns(ctx, 30)
	if err == nil {
		for _, r := range runs {
			if r.Status == "running" {
				return // a run is active
			}
		}
		for _, r := range runs {
			if r.Trigger != "schedule" {
				continue
			}
			if r.FinishedAt != nil && time.Since(*r.FinishedAt) < time.Duration(st.IntervalSeconds)*time.Second {
				return
			}
			break
		}
	}
	if _, err := s.startSkillRefreshRun(ctx, "schedule", nil, skillRefreshRunOpts{}); err != nil {
		slog.Debug("[skill-refresh] scheduled run skipped", "err", err)
		return
	}
	// Retention: prune expired source items/bodies and old runs periodically.
	s.skillRefreshStateMu.Lock()
	lastPrune := s.skillRefreshLastPrune
	s.skillRefreshStateMu.Unlock()
	if time.Since(lastPrune) > 6*time.Hour {
		if n, perr := s.m.pg.PruneSkillRefresh(ctx); perr != nil {
			slog.Warn("[skill-refresh] prune", "err", perr)
		} else {
			s.skillRefreshStateMu.Lock()
			s.skillRefreshLastPrune = time.Now()
			s.skillRefreshStateMu.Unlock()
			if n > 0 {
				slog.Info("[skill-refresh] pruned expired refresh data", "removed", n)
			}
		}
	}
}

// skillRefreshRunOpts narrows one run (manual refresh).
type skillRefreshRunOpts struct {
	SourceIDs    []int64
	SkillNames   []string
	DryRun       bool
	ForceSources bool // manual runs poll every enabled source, not just due ones
}

// startSkillRefreshRun acquires the in-process and Postgres advisory run lock,
// records a running run, and executes the pipeline in the background.
func (s *Server) startSkillRefreshRun(parent context.Context, trigger string, userID *int64, opts skillRefreshRunOpts) (int64, error) {
	if s.m == nil || s.m.pg == nil {
		return 0, errors.New("database unavailable")
	}
	pg := s.m.pg
	st, err := s.skillRefreshLoadSettings()
	if err != nil {
		return 0, err
	}
	if !st.Enabled && trigger != "manual" {
		return 0, errors.New("skill refresh is disabled; enable it in settings first")
	}
	if !s.skillRefreshMu.TryLock() {
		return 0, errors.New("a skill refresh run is already active in this panel")
	}
	if parent == nil {
		parent = context.Background()
	}
	// Dedicated connection for the session-level advisory lock.
	conn, err := pg.DB.Conn(parent)
	if err != nil {
		s.skillRefreshMu.Unlock()
		return 0, err
	}
	var locked bool
	if err := conn.QueryRowContext(parent, `SELECT pg_try_advisory_lock($1)`, skillRefreshAdvisoryKey).Scan(&locked); err != nil || !locked {
		_ = conn.Close()
		s.skillRefreshMu.Unlock()
		if err != nil {
			return 0, err
		}
		return 0, errors.New("another panel process holds the skill refresh run lock")
	}
	snap, _ := json.Marshal(st)
	runID, err := pg.CreateSkillRefreshRun(parent, trigger, userID, snap)
	if err != nil {
		uctx, ucancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = conn.ExecContext(uctx, `SELECT pg_advisory_unlock($1)`, skillRefreshAdvisoryKey)
		ucancel()
		_ = conn.Close()
		s.skillRefreshMu.Unlock()
		return 0, err
	}
	s.skillRefreshStateMu.Lock()
	s.skillRefreshActiveRun = runID
	s.skillRefreshActiveTrigger = trigger
	s.skillRefreshActiveSince = time.Now()
	s.skillRefreshStateMu.Unlock()

	runCtx := s.ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	s.skillRefreshWG.Add(1)
	go func() {
		defer s.skillRefreshWG.Done()
		defer func() {
			uctx, ucancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = conn.ExecContext(uctx, `SELECT pg_advisory_unlock($1)`, skillRefreshAdvisoryKey)
			ucancel()
			_ = conn.Close()
			s.skillRefreshStateMu.Lock()
			if s.skillRefreshActiveRun == runID {
				s.skillRefreshActiveRun = 0
				s.skillRefreshActiveTrigger = ""
				s.skillRefreshActiveSince = time.Time{}
			}
			s.skillRefreshStateMu.Unlock()
			s.skillRefreshMu.Unlock()
		}()
		s.executeSkillRefresh(runCtx, runID, trigger, userID, st, opts)
	}()
	return runID, nil
}

// ---------- run pipeline ----------

func (s *Server) executeSkillRefresh(parent context.Context, runID int64, trigger string, userID *int64, st skillrefresh.Settings, opts skillRefreshRunOpts) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	run := &db.SkillRefreshRun{ID: runID, Trigger: trigger, TriggeredBy: userID, Status: "succeeded"}
	defer func() {
		if r := recover(); r != nil {
			run.Status = "failed"
			run.Error = fmt.Sprintf("panic: %v", r)
			slog.Error("[skill-refresh] run panicked", "run", runID, "panic", r)
		}
		fctx, fcancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer fcancel()
		if err := s.m.pg.FinishSkillRefreshRun(fctx, run); err != nil {
			slog.Warn("[skill-refresh] finish run", "run", runID, "err", err)
		}
		if !opts.DryRun {
			if n, err := s.m.pg.PruneSkillRefresh(fctx); err == nil && n > 0 {
				slog.Info("[skill-refresh] pruned expired refresh data", "removed", n)
			}
		}
	}()
	status, err := s.skillRefreshPipeline(ctx, run, st, opts)
	run.Status = status
	if err != nil {
		run.Error = srClip(err.Error(), 4000)
	}
}

func (s *Server) skillRefreshPipeline(ctx context.Context, run *db.SkillRefreshRun, st skillrefresh.Settings, opts skillRefreshRunOpts) (string, error) {
	pg := s.m.pg
	caps := s.skillRefreshCaps(st)
	var errs []string
	partial := false
	addErr := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf(format, args...))
		partial = true
	}
	finishStatus := func() string {
		if partial {
			return "partial"
		}
		return "succeeded"
	}
	fail := func(err error) (string, error) {
		if len(errs) > 0 {
			return "failed", fmt.Errorf("%v; %s", err, strings.Join(errs, "; "))
		}
		return "failed", err
	}

	for _, n := range opts.SkillNames {
		if !validSkillName(n) {
			return "failed", fmt.Errorf("invalid skill name %q", n)
		}
	}

	skills, err := s.skillCatalog()
	if err != nil {
		return fail(fmt.Errorf("load skills: %w", err))
	}
	if len(skills) == 0 {
		return fail(errors.New("no eligible existing skills found"))
	}
	if err := s.reconcileSkillRevisions(ctx, skills); err != nil {
		return fail(fmt.Errorf("reconcile skill revisions: %w", err))
	}
	// Optional skill subset for manual runs.
	if len(opts.SkillNames) > 0 {
		want := map[string]bool{}
		for _, n := range opts.SkillNames {
			want[n] = true
		}
		var filtered []skillrefresh.SkillInfo
		for _, sk := range skills {
			if want[sk.Name] {
				filtered = append(filtered, sk)
			}
		}
		if len(filtered) == 0 {
			return "failed", errors.New("none of the requested skill names exist")
		}
		skills = filtered
	}

	// 1. Poll sources.
	var sources []*db.SkillRefreshSource
	if len(opts.SourceIDs) > 0 {
		for _, id := range opts.SourceIDs {
			src, serr := pg.GetSkillRefreshSource(ctx, id)
			if serr != nil {
				addErr("source %d not found", id)
				continue
			}
			if !src.Enabled {
				addErr("source %s is disabled", src.Name)
				continue
			}
			sources = append(sources, src)
		}
	} else if opts.ForceSources {
		all, lerr := pg.ListSkillRefreshSources(ctx)
		if lerr != nil {
			return "failed", fmt.Errorf("list sources: %w", lerr)
		}
		for _, src := range all {
			if src.Enabled {
				sources = append(sources, src)
			}
		}
	} else {
		sources, err = pg.DueSkillRefreshSources(ctx)
		if err != nil {
			return "failed", fmt.Errorf("list due sources: %w", err)
		}
	}
	subset := map[int64]bool{}
	for _, id := range opts.SourceIDs {
		subset[id] = true
	}
	fetched := map[int64]bool{}
	for _, src := range sources {
		if ctx.Err() != nil {
			return "cancelled", ctx.Err()
		}
		auth, _ := pg.SkillRefreshSourceAuth(ctx, src.ID)
		res, ferr := skillrefresh.Fetch(ctx, src.Kind, src.URL, auth, src.ETag, src.LastModified, skillrefresh.FetchOptions{
			AllowPrivate: skillRefreshAllowPrivate(), MaxItems: st.MaxItemsPerSource, UserAgent: browserheaders.UserAgent,
		})
		interval := time.Duration(src.PollIntervalS) * time.Second
		if interval < time.Hour {
			interval = 24 * time.Hour
		}
		if ferr != nil {
			msg := srClip(ferr.Error(), 500)
			_ = pg.RecordSourcePoll(ctx, src.ID, "", "", time.Now().UTC().Add(15*time.Minute), msg, false)
			addErr("source %s: %s", src.Name, msg)
			continue
		}
		run.SourcesPolled++
		if rerr := pg.RecordSourcePoll(ctx, src.ID, res.ETag, res.LastModified, time.Now().UTC().Add(interval), "", true); rerr != nil {
			addErr("source %s: record poll: %v", src.Name, rerr)
		}
		if res.NotModified {
			continue
		}
		fetched[src.ID] = true
		cutoff := time.Now().UTC().AddDate(0, 0, -st.MaxItemAgeDays)
		for _, fi := range res.Items {
			if fi.PublishedAt != nil && fi.PublishedAt.Before(cutoff) {
				continue
			}
			body := fi.Body
			if len(body) > skillRefreshMaxBody {
				body = body[:skillRefreshMaxBody]
			}
			it := &db.SkillRefreshSourceItem{
				SourceID:     src.ID,
				ExternalID:   srClip(fi.ExternalID, 200),
				CanonicalURL: fi.CanonicalURL,
				Title:        srClip(fi.Title, 240),
				Publisher:    srClip(fi.Publisher, 120),
				Summary:      srClip(fi.Summary, 1200),
				PublishedAt:  fi.PublishedAt,
				License:      srClip(fi.License, 120),
				FetchedAt:    time.Now().UTC(),
			}
			_, created, aerr := pg.AddSkillRefreshItem(ctx, it, body, st.ItemTTLDays)
			if aerr != nil {
				addErr("source %s: store item: %v", src.Name, aerr)
				continue
			}
			if created {
				run.ItemsNew++
			}
		}
	}

	// 2. Select 'new' items for drafting.
	newItems, err := pg.ListSkillRefreshItems(ctx, "new", 500)
	if err != nil {
		return fail(fmt.Errorf("list new items: %w", err))
	}
	var selected []*db.SkillRefreshSourceItem
	for _, it := range newItems {
		if len(subset) > 0 && !subset[it.SourceID] {
			continue
		}
		selected = append(selected, it)
	}
	if len(selected) > st.MaxItemsPerRun {
		selected = selected[:st.MaxItemsPerRun]
	}
	run.ItemsSelected = len(selected)
	if len(selected) == 0 {
		if partial {
			// Per-source failures make an otherwise empty run partial.
			if len(errs) > 0 {
				run.Error = srClip(strings.Join(errs, "; "), 4000)
				return "partial", nil
			}
		}
		run.Error = srClip(strings.Join(errs, "; "), 4000)
		return finishStatus(), nil
	}

	allSrc, err := pg.ListSkillRefreshSources(ctx)
	if err != nil {
		return fail(fmt.Errorf("list sources: %w", err))
	}
	srcByID := map[int64]*db.SkillRefreshSource{}
	for _, x := range allSrc {
		srcByID[x.ID] = x
	}
	itemsByRef := map[string]skillrefresh.DraftItem{}
	itemByRef := map[string]*db.SkillRefreshSourceItem{}
	ditems := make([]skillrefresh.DraftItem, 0, len(selected))
	for i, it := range selected {
		ref := fmt.Sprintf("S%d", i+1)
		di := skillrefresh.DraftItem{
			RefKey: ref, ID: it.ID, Title: it.Title, Publisher: it.Publisher, Summary: it.Summary,
			CanonicalURL: it.CanonicalURL, PublishedAt: it.PublishedAt, ContentSHA256: it.ContentSHA256,
		}
		if src := srcByID[it.SourceID]; src != nil {
			di.SourceTrust = src.Trust
			di.SourceAutoApply = src.AutoApply
			di.SourceEnabled = src.Enabled
			di.TargetSkills = src.TargetSkills
		}
		ditems = append(ditems, di)
		itemsByRef[ref] = di
		itemByRef[ref] = it
	}

	// 3. Draft (model if configured and within budget; deterministic fallback otherwise).
	var draft *skillrefresh.DraftOutput
	var modelErr error
	if prof := s.skillRefreshProfile(st); prof != nil {
		if used := s.skillRefreshTokensToday(ctx); used >= st.DailyInputTokenLimit {
			modelErr = fmt.Errorf("daily input token budget exhausted (%d/%d)", used, st.DailyInputTokenLimit)
		} else {
			draft, modelErr = s.draftSkillRefreshWithLLM(ctx, run, prof, skills, ditems, caps)
		}
	}
	if modelErr != nil {
		slog.Warn("[skill-refresh] model drafting unavailable; using deterministic drafter", "run", run.ID, "err", modelErr)
	}
	if draft == nil {
		d := skillrefresh.DeterministicDraft(skills, ditems, caps, time.Now().UTC())
		draft = &d
	}
	if opts.DryRun {
		run.Error = srClip(strings.Join(errs, "; "), 4000)
		return finishStatus(), nil
	}

	// 4. Validate and stage proposals (optionally auto-apply trusted ones).
	skillsByName := map[string]skillrefresh.SkillInfo{}
	for _, sk := range skills {
		skillsByName[sk.Name] = sk
	}
	nameFilter := map[string]bool{}
	for _, n := range opts.SkillNames {
		nameFilter[n] = true
	}
	actor, uid := "skill-refresh", (*int64)(nil)
	if run.Trigger == "manual" {
		actor = "operator"
		uid = run.TriggeredBy
	}
	usedItemIDs := map[int64]bool{}
	proposalCount := 0
	seenSkills := map[string]bool{}
	for i := range draft.Updates {
		u := draft.Updates[i]
		if ctx.Err() != nil {
			return "cancelled", ctx.Err()
		}
		if len(nameFilter) > 0 && !nameFilter[u.Skill] {
			continue
		}
		sk, ok := skillsByName[u.Skill]
		if !ok {
			addErr("draft targeted unknown skill %q", srClip(u.Skill, 80))
			continue
		}
		if seenSkills[u.Skill] {
			addErr("draft contained multiple updates for %q", u.Skill)
			continue
		}
		if proposalCount >= st.MaxProposalsPerRun {
			break
		}
		prop, cited, verr := s.stageSkillRefreshProposal(ctx, run.ID, st, sk, u, itemsByRef, srcByID, uid, actor)
		if verr != nil {
			addErr("skill %s: %v", sk.Name, verr)
			continue
		}
		seenSkills[u.Skill] = true
		for _, id := range cited {
			usedItemIDs[id] = true
		}
		if prop == nil {
			// Identical block already proposed before (dedupe); nothing to do.
			continue
		}
		proposalCount++
		run.ProposalsCreated = proposalCount
		_ = pg.MarkSkillRefreshItems(ctx, cited, "proposed")
		// Trusted auto-apply: opt-in, all cited sources enabled + flagged +
		// official/vendor tier, non-high risk, full validation already passed.
		if st.AutoApplyMode == "trusted" && prop.Status == "pending" && prop.Risk != "high" && s.citedSourcesTrusted(ctx, prop.ID) {
			if applied, aerr := s.applySkillRefreshProposal(ctx, prop.ID, nil, "skill-refresh (auto)", true); aerr != nil {
				addErr("skill %s: auto-apply failed: %v", sk.Name, aerr)
			} else if applied != nil {
				run.ProposalsAutoApplied++
			}
		}
	}
	if ctx.Err() != nil {
		return "cancelled", ctx.Err()
	}
	// Items that were selected but unused are skipped so they cannot loop forever.
	var unusedIDs []int64
	for _, it := range selected {
		if !usedItemIDs[it.ID] {
			unusedIDs = append(unusedIDs, it.ID)
		}
	}
	if len(unusedIDs) > 0 {
		_ = pg.MarkSkillRefreshItems(ctx, unusedIDs, "skipped")
	}
	if len(errs) > 0 {
		run.Error = srClip(strings.Join(errs, "; "), 4000)
	}
	return finishStatus(), nil
}

func (s *Server) skillRefreshProfile(st skillrefresh.Settings) *db.LLMProfile {
	pg := s.m.pg
	if st.ModelProfileID != nil && *st.ModelProfileID > 0 {
		if p, err := pg.ProfileByID(*st.ModelProfileID); err == nil && p != nil {
			return p
		}
	}
	if p, err := pg.ActiveProfile(); err == nil && p != nil {
		return p
	}
	return nil
}

func (s *Server) skillRefreshTokensToday(ctx context.Context) int64 {
	runs, err := s.m.pg.ListSkillRefreshRuns(ctx, 200)
	if err != nil {
		return 0
	}
	now := time.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var total int64
	for _, r := range runs {
		if r.StartedAt.After(dayStart) || r.StartedAt.Equal(dayStart) {
			total += r.InputTokens
		}
	}
	return total
}

// draftSkillRefreshWithLLM asks the no-tools drafting model for strict JSON and
// allows up to two repair attempts (three calls total).
func (s *Server) draftSkillRefreshWithLLM(ctx context.Context, run *db.SkillRefreshRun, prof *db.LLMProfile, skills []skillrefresh.SkillInfo, items []skillrefresh.DraftItem, caps skillrefresh.Caps) (*skillrefresh.DraftOutput, error) {
	cfg, ok := s.profileConfig(prof)
	if !ok {
		return nil, errors.New("model profile is not usable")
	}
	prov, err := s.guardModelConfig(cfg).NewProvider()
	if err != nil {
		return nil, err
	}
	sys, usr := skillrefresh.BuildDraftPrompt(skills, items, caps)
	msgs := []llm.Message{llm.UserText(usr)}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		msg, _, usage, cerr := prov.Complete(callCtx, llm.CompletionRequest{
			System:    []string{sys},
			Messages:  msgs,
			MaxTokens: 2000,
		})
		cancel()
		if cerr != nil {
			return nil, cerr
		}
		run.ModelCalls++
		run.InputTokens += int64(usage.InputTokens)
		run.OutputTokens += int64(usage.OutputTokens)
		raw := msg.Text()
		out, perr := skillrefresh.ParseDraftOutput(raw)
		if perr == nil {
			return out, nil
		}
		lastErr = perr
		msgs = append(msgs,
			llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock(raw)}},
			llm.UserText(skillrefresh.RepairPrompt(raw, perr)),
		)
	}
	return nil, fmt.Errorf("draft rejected after repair attempts: %w", lastErr)
}

// reconcileSkillRevisions records baseline/recovery revisions so every
// proposal has a base revision and rollback is always possible.
func (s *Server) reconcileSkillRevisions(ctx context.Context, skills []skillrefresh.SkillInfo) error {
	pg := s.m.pg
	for _, sk := range skills {
		raw, err := s.readSkillFileBytes(sk.Name)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return err
		}
		latest, err := pg.LatestSkillRevision(ctx, sk.Name)
		if err != nil {
			return err
		}
		if latest == nil {
			if _, err := pg.RecordSkillRevision(ctx, sk.Name, raw, "baseline", nil, nil, "baseline snapshot"); err != nil {
				return err
			}
			continue
		}
		if latest.ContentSHA256 != skillSHA(raw) {
			if _, err := pg.RecordSkillRevision(ctx, sk.Name, raw, "recovery", nil, nil, "observed external change"); err != nil {
				return err
			}
		}
	}
	return nil
}

// recordOperatorSkillEdit is called by the existing skill editor/upload routes
// whenever SKILL.md changes: it snapshots the new content and marks pending
// proposals stale. Best-effort: a failure is logged, never blocks the edit.
func (s *Server) recordOperatorSkillEdit(ctx context.Context, name string, content []byte, note string) {
	if s == nil || s.m == nil || s.m.pg == nil || !validSkillName(name) {
		return
	}
	pg := s.m.pg
	if _, err := pg.RecordSkillRevision(ctx, name, content, "operator", nil, nil, note); err != nil {
		slog.Warn("[skill-refresh] record operator revision", "skill", name, "err", err)
	}
	if err := pg.MarkSkillProposalsStale(ctx, name, "skill file changed by operator"); err != nil {
		slog.Warn("[skill-refresh] mark proposals stale", "skill", name, "err", err)
	}
}

func (s *Server) recordOperatorSkillEditIfChanged(ctx context.Context, name string, content []byte, note string) {
	if s == nil || s.m == nil || s.m.pg == nil || !validSkillName(name) {
		return
	}
	if latest, err := s.m.pg.LatestSkillRevision(ctx, name); err == nil && latest != nil && latest.ContentSHA256 == skillSHA(content) {
		// Content unchanged: leave pending proposals alone.
		return
	}
	s.recordOperatorSkillEdit(ctx, name, content, note)
}
