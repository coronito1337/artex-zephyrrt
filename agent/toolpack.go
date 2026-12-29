package agent

import (
	"context"
	"strings"
	"sync"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// Task-scoped worker tool packs. A pack is a subtractive schema diet: it defers
// the JSON schema of an optional built-in tool that is already bound to the
// worker. It never adds a capability, never widens scope, and never touches the
// tools table. "auto" is the default and keeps every schema visible.
//
// Deferred tools remain in the list and are still callable through
// SearchExtraTools/ExecuteExtraTool, so a pack cannot silently remove access.
// Custom tools, MCP tools, script tools and the SDK file/shell tools are not in
// builtinToolsByAgent; they stay visible. The write-back/evidence core is also
// always kept, so a narrow pack cannot make an agent unable to record a fact,
// attach evidence, or report a finding.
type toolPackKey struct{}

// WithToolPack attaches a task's tool pack to the run context. It is host-owned:
// the model cannot set or widen it.
func WithToolPack(ctx context.Context, pack string) context.Context {
	normalized, err := db.NormalizeToolPack(pack)
	if err != nil {
		normalized = db.ToolPackAuto
	}
	return context.WithValue(ctx, toolPackKey{}, normalized)
}

// ToolPackFrom returns the normalized pack attached to ctx, or "auto".
func ToolPackFrom(ctx context.Context) string {
	if v, ok := ctx.Value(toolPackKey{}).(string); ok && v != "" {
		return v
	}
	return db.ToolPackAuto
}

// toolPackAlwaysKeep is the non-negotiable worker surface: write-back, evidence,
// context retrieval, credentials and host leases. A pack may hide execution
// tooling, never the means to persist a result or respect a lease.
var toolPackAlwaysKeep = map[string]bool{
	"network_access": true, "path_access": true,
	"get_intent_context": true, "task_brief": true, "ask_operator": true,
	"record_fact": true, "report_finding": true, "list_findings": true,
	"insert_assets": true, "list_assets": true, "record_coverage": true,
	"save_task_credential": true, "list_task_credentials": true,
	"get_finding_traffic": true, "traffic_search": true, "traffic_get": true,
	"traffic_messages": true, "traffic_blob": true, "traffic_surface": true,
	"traffic_signals": true, "lease_status": true, "wait_for_lease": true,
	"knowledge_lookup": true, "cve_lookup": true,
	"get_worker_trace": true, "search_all_worker_traces": true, "node_detail": true,
	"py_exec": true, "ingest_bbot": true, "ingest_scan_output": true,
}

// toolPackAllowed lists the optional built-in families each pack keeps visible.
// Tools not named here are deferred only when they are known built-ins; unknown
// tools (custom/MCP/script/SDK) are never deferred by a pack.
var toolPackAllowed = map[string]map[string]bool{
	db.ToolPackWeb: setOf(
		"ingest_source_surface",
	),
	db.ToolPackNetwork: setOf(
		"ingest_scan_output",
	),
	db.ToolPackMobile: setOf(
		"ingest_android_surface",
		// Native libraries inside an APK often need the binary tools.
		"ghidra_status",
	),
	db.ToolPackCode: setOf(
		"ingest_source_surface",
		"ghidra_status", "ghidra_analyze", "ghidra_job", "ghidra_functions",
		"ghidra_decompile", "ghidra_strings", "ghidra_attack_surface",
		"ghidra_summary", "ghidra_imports", "ghidra_xrefs", "ghidra_jobs",
		"ghidra_cancel",
	),
}

func setOf(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

var (
	knownBuiltinOnce sync.Once
	knownBuiltin     map[string]bool
)

func knownBuiltinTools() map[string]bool {
	knownBuiltinOnce.Do(func() {
		knownBuiltin = make(map[string]bool)
		for _, seed := range BuiltinToolSeeds() {
			knownBuiltin[seed.Key] = true
		}
	})
	return knownBuiltin
}

// deferToolPack hides the schemas of optional built-in tools in this task's
// pack. The tools stay in the list (so they remain callable through
// SearchExtraTools/ExecuteExtraTool): this is a schema diet, not a capability
// removal. It is a no-op for non-worker agents and for "auto".
func deferToolPack(ctx context.Context, agentKey string, tools []actool.CoreTool, def *DeferredInfo) {
	if agentKey != "worker" || def == nil {
		return
	}
	pack := ToolPackFrom(ctx)
	if pack == "" || pack == db.ToolPackAuto {
		return
	}
	allowed, ok := toolPackAllowed[pack]
	if !ok {
		return
	}
	known := knownBuiltinTools()
	var hide []string
	for _, t := range tools {
		name := t.Name()
		if toolPackAlwaysKeep[name] || !known[name] {
			continue
		}
		if allowed[name] || strings.HasPrefix(name, "ghidra_") && allowed["ghidra_status"] {
			continue
		}
		hide = append(hide, name)
	}
	if len(hide) == 0 {
		return
	}
	def.Deferred = appendUniqueStrings(def.Deferred, hide...)
	def.GlobalNames = appendUniqueStrings(def.GlobalNames, hide...)
	if def.Unlock != nil {
		def.Unlock.Add(hide...)
	}
	def.BuiltinNote = deferredBuiltinNote
}

func appendUniqueStrings(dst []string, add ...string) []string {
	seen := make(map[string]bool, len(dst)+len(add))
	for _, s := range dst {
		seen[s] = true
	}
	for _, s := range add {
		if !seen[s] {
			dst = append(dst, s)
			seen[s] = true
		}
	}
	return dst
}
