package db

import (
	"database/sql"
	"net/netip"
	"strings"
)

// egressExecer is satisfied by *DB, *sql.DB and *sql.Tx.
type egressExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// ScopeEgress is one egress entry a task may use. Kinds are "domain",
// "exact_host" and "cidr".
type ScopeEgress struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type scopePolicyRule struct {
	kind, effect, domain, net, value string
}

// TaskEgressGrants returns the egress entries a task may use right now:
//
//   - the task's project's approved allow rules (live, so an operator change
//     takes effect immediately and a revocation is immediate), and
//   - the task's own approved, unexpanded task_scope additions.
//
// Any entry covered by an approved project deny rule is removed: deny always
// wins, including over per-task additions. Unapproved (agent/discovered) rows
// grant nothing, and task allow interception rules play no role here.
func (d *DB) TaskEgressGrants(taskID int64) ([]ScopeEgress, error) {
	if taskID <= 0 {
		return nil, nil
	}
	var projectID int64
	err := d.QueryRow(`SELECT project_id FROM tasks WHERE id=$1`, taskID).Scan(&projectID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rules, err := d.queryScopePolicy(projectID)
	if err != nil {
		return nil, err
	}

	seenDom := map[string]bool{}
	seenExact := map[string]bool{}
	seenCIDR := map[string]bool{}
	var out []ScopeEgress
	add := func(kind, value string) {
		if kind == "domain" || kind == "exact_host" {
			value = strings.ToLower(strings.TrimSpace(value))
			value = strings.TrimPrefix(value, "*.")
			value = strings.TrimPrefix(value, ".")
			value = strings.TrimSuffix(value, ".")
		} else {
			value = strings.TrimSpace(value)
		}
		if value == "" {
			return
		}
		seen := seenCIDR
		switch kind {
		case "domain":
			seen = seenDom
		case "exact_host":
			seen = seenExact
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, ScopeEgress{Kind: kind, Value: value})
		}
	}

	// Live project allow rules.
	for _, r := range rules {
		if r.effect != "allow" {
			continue
		}
		switch r.kind {
		case "domain":
			add("domain", r.domain)
		case "ip", "cidr":
			add("cidr", r.net)
		}
	}

	// Per-task additions approved by an operator. Company rows no longer exist
	// after the move to project scope.
	rows, err := d.Query(`SELECT kind, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,'') FROM task_scope WHERE task_id=$1 AND approved_by_operator=true AND COALESCE(expanded,false)=false`, taskID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, dom, netStr, val string
		if rows.Scan(&kind, &dom, &netStr, &val) != nil {
			continue
		}
		switch kind {
		case "root_domain", "subdomain", "domain":
			if dom != "" {
				add("domain", dom)
			} else {
				add("domain", val)
			}
		case "exact_host":
			if dom != "" {
				add("exact_host", dom)
			} else {
				add("exact_host", val)
			}
		case "cidr", "ip", "ip_range":
			if netStr != "" {
				add("cidr", netStr)
			} else {
				add("cidr", val)
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Deny wins: drop every granted entry covered by an approved project deny.
	denies := make([]scopePolicyRule, 0, len(rules))
	for _, r := range rules {
		if r.effect == "deny" {
			denies = append(denies, r)
		}
	}
	if len(denies) == 0 {
		return out, nil
	}
	filtered := out[:0]
	for _, e := range out {
		if scopeEgressDenied(e, denies) {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered, nil
}

// CompanyEgressForTask is the legacy per-company view of a task's egress. The
// company no longer owns scope: if the task's project belongs to companyID, it
// returns the same live project/task grants TaskEgressGrants computes.
func (d *DB) CompanyEgressForTask(taskID, companyID int64) ([]ScopeEgress, error) {
	var cid sql.NullInt64
	err := d.QueryRow(`SELECT p.company_id FROM tasks t JOIN projects p ON p.id=t.project_id WHERE t.id=$1`, taskID).Scan(&cid)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !cid.Valid || cid.Int64 != companyID {
		return nil, nil
	}
	return d.TaskEgressGrants(taskID)
}

// snapshotCompanyEgress is a legacy no-op. Project scope is live and deny-wins,
// so there is no frozen company inventory to materialize.
func snapshotCompanyEgress(ex egressExecer, taskID int64, companyIDs []int64) error {
	return nil
}

// ProjectEgressGrants returns the egress entries a project's approved allow
// rules grant, minus any entry covered by an approved deny rule. It is the
// project-level view used by standalone chat browser calls, which have no task
// row to add per-task grants to.
func (d *DB) ProjectEgressGrants(projectID int64) ([]ScopeEgress, error) {
	if projectID <= 0 {
		return nil, nil
	}
	rules, err := d.queryScopePolicy(projectID)
	if err != nil {
		return nil, err
	}
	seenDom := map[string]bool{}
	seenExact := map[string]bool{}
	seenCIDR := map[string]bool{}
	var out []ScopeEgress
	add := func(kind, value string) {
		if kind == "domain" || kind == "exact_host" {
			value = strings.ToLower(strings.TrimSpace(value))
			value = strings.TrimPrefix(value, "*.")
			value = strings.TrimPrefix(value, ".")
			value = strings.TrimSuffix(value, ".")
		} else {
			value = strings.TrimSpace(value)
		}
		if value == "" {
			return
		}
		seen := seenCIDR
		switch kind {
		case "domain":
			seen = seenDom
		case "exact_host":
			seen = seenExact
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, ScopeEgress{Kind: kind, Value: value})
		}
	}
	for _, r := range rules {
		if r.effect != "allow" {
			continue
		}
		switch r.kind {
		case "domain":
			add("domain", r.domain)
		case "ip", "cidr":
			add("cidr", r.net)
		}
	}
	denies := make([]scopePolicyRule, 0, len(rules))
	for _, r := range rules {
		if r.effect == "deny" {
			denies = append(denies, r)
		}
	}
	if len(denies) == 0 {
		return out, nil
	}
	filtered := out[:0]
	for _, e := range out {
		if scopeEgressDenied(e, denies) {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered, nil
}

// ProjectURLRules returns the approved exact URL allow and deny rules of a
// project. URL rules are enforced for web/HTTP targets; they never become
// host/CIDR shell egress grants.
func (d *DB) ProjectURLRules(projectID int64) (allow, deny []string, err error) {
	if projectID <= 0 {
		return nil, nil, nil
	}
	rows, err := d.Query(`
SELECT effect, value FROM project_scope
WHERE project_id=$1 AND kind='url' AND approved_by_operator
ORDER BY id`, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var effect, value string
		if err := rows.Scan(&effect, &value); err != nil {
			return nil, nil, err
		}
		switch effect {
		case "deny":
			deny = append(deny, value)
		default:
			allow = append(allow, value)
		}
	}
	return allow, deny, rows.Err()
}

// TaskURLRules resolves the task's project and returns its approved URL rules.
func (d *DB) TaskURLRules(taskID int64) (allow, deny []string, err error) {
	if taskID <= 0 {
		return nil, nil, nil
	}
	var projectID int64
	if err := d.QueryRow(`SELECT project_id FROM tasks WHERE id=$1`, taskID).Scan(&projectID); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	return d.ProjectURLRules(projectID)
}

// ProjectURLPrefixRules returns the approved URL path-prefix allow and deny
// rules of a project.
func (d *DB) ProjectURLPrefixRules(projectID int64) (allow, deny []string, err error) {
	if projectID <= 0 {
		return nil, nil, nil
	}
	rows, err := d.Query(`
SELECT effect, value FROM project_scope
WHERE project_id=$1 AND kind='url_prefix' AND approved_by_operator
ORDER BY id`, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var effect, value string
		if err := rows.Scan(&effect, &value); err != nil {
			return nil, nil, err
		}
		switch effect {
		case "deny":
			deny = append(deny, value)
		default:
			allow = append(allow, value)
		}
	}
	return allow, deny, rows.Err()
}

// TaskURLPrefixRules resolves the task's project and returns its approved URL
// path-prefix rules.
func (d *DB) TaskURLPrefixRules(taskID int64) (allow, deny []string, err error) {
	if taskID <= 0 {
		return nil, nil, nil
	}
	var projectID int64
	if err := d.QueryRow(`SELECT project_id FROM tasks WHERE id=$1`, taskID).Scan(&projectID); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	return d.ProjectURLPrefixRules(projectID)
}

// queryScopePolicy reads a project's approved scope rules.
func (d *DB) queryScopePolicy(projectID int64) ([]scopePolicyRule, error) {
	rows, err := d.Query(`
SELECT kind, effect, COALESCE(domain,''), COALESCE(net::text,''), COALESCE(value,'')
FROM project_scope
WHERE project_id=$1 AND approved_by_operator
ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scopePolicyRule
	for rows.Next() {
		var r scopePolicyRule
		if err := rows.Scan(&r.kind, &r.effect, &r.domain, &r.net, &r.value); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// scopeEgressDenied reports whether an approved deny rule covers an egress entry.
func scopeEgressDenied(e ScopeEgress, denies []scopePolicyRule) bool {
	for _, d := range denies {
		switch {
		case d.kind == "domain" && (e.Kind == "domain" || e.Kind == "exact_host"):
			host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(e.Value)), ".")
			den := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d.domain)), ".")
			if den != "" && (host == den || strings.HasSuffix(host, "."+den)) {
				return true
			}
		case (d.kind == "ip" || d.kind == "cidr") && e.Kind == "cidr":
			dp, ok := parseEgressPrefix(d.net)
			if !ok {
				continue
			}
			ep, ok := parseEgressPrefix(e.Value)
			if !ok || dp.Addr().Is4() != ep.Addr().Is4() {
				continue
			}
			if dp.Bits() <= ep.Bits() && dp.Contains(ep.Masked().Addr()) && dp.Contains(prefixLastAddr(ep)) {
				return true
			}
		}
	}
	return false
}

func parseEgressPrefix(s string) (netip.Prefix, bool) {
	s = strings.TrimSpace(s)
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), true
	}
	if a, err := netip.ParseAddr(s); err == nil {
		bits := 128
		if a.Is4() {
			bits = 32
		}
		return netip.PrefixFrom(a, bits), true
	}
	return netip.Prefix{}, false
}
