package agent

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

func packTool(name string) actool.CoreTool {
	return actool.Build(actool.Spec{Name: name, Schema: map[string]any{"type": "object"}})
}

func packNames(tools []actool.CoreTool) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name())
	}
	slices.Sort(out)
	return out
}

func TestDeferToolPackHidesSchemasWithoutRemovingTools(t *testing.T) {
	tools := []actool.CoreTool{
		packTool("ghidra_status"),
		packTool("ingest_android_surface"),
		packTool("ingest_source_surface"),
		packTool("ffuf_fuzz"), // script tool: unknown to BuiltinToolSeeds, must stay visible
		packTool("Bash"),      // SDK tool: must stay visible
		packTool("record_fact"),
		packTool("report_finding"),
		packTool("traffic_search"),
	}
	all := packNames(tools)
	for _, tc := range []struct {
		pack string
		want []string
	}{
		{db.ToolPackAuto, nil},
		{db.ToolPackWeb, []string{"ghidra_status", "ingest_android_surface"}},
		{db.ToolPackNetwork, []string{"ghidra_status", "ingest_android_surface", "ingest_source_surface"}},
		{db.ToolPackMobile, []string{"ingest_source_surface"}},
		{db.ToolPackCode, []string{"ingest_android_surface"}},
	} {
		t.Run(tc.pack, func(t *testing.T) {
			ctx := WithToolPack(context.Background(), tc.pack)
			def := DeferredInfo{}
			deferToolPack(ctx, "worker", tools, &def)
			if got := packNames(tools); !slices.Equal(got, all) {
				t.Fatalf("defer mutated the tool list: %v, want %v", got, all)
			}
			if !slices.Equal(def.Deferred, tc.want) {
				t.Fatalf("deferred = %v, want %v", def.Deferred, tc.want)
			}
			if !slices.Equal(def.GlobalNames, tc.want) {
				t.Fatalf("global names = %v, want %v", def.GlobalNames, tc.want)
			}
			if len(tc.want) > 0 && def.BuiltinNote == "" {
				t.Fatalf("missing deferred-builtin note")
			}
		})
	}
}

func TestDeferToolPackUnlocksDeferredTools(t *testing.T) {
	tools := []actool.CoreTool{packTool("ghidra_status"), packTool("ingest_android_surface")}
	def := DeferredInfo{Unlock: actool.NewUnlockSet()}
	deferToolPack(WithToolPack(context.Background(), db.ToolPackWeb), "worker", tools, &def)
	for _, name := range []string{"ghidra_status", "ingest_android_surface"} {
		if !def.Unlock.Has(name) {
			t.Fatalf("%s was deferred but not unlocked", name)
		}
	}
}

func TestDeferToolPackLeavesNonWorkerAlone(t *testing.T) {
	tools := []actool.CoreTool{packTool("ghidra_status"), packTool("record_fact")}
	ctx := WithToolPack(context.Background(), db.ToolPackNetwork)
	def := DeferredInfo{}
	deferToolPack(ctx, "planner", tools, &def)
	if len(def.Deferred) != 0 || len(def.GlobalNames) != 0 {
		t.Fatalf("planner tools changed: %+v", def)
	}
}

func TestWithToolPackNormalizesInvalidToAuto(t *testing.T) {
	ctx := WithToolPack(context.Background(), "not-a-pack")
	if got := ToolPackFrom(ctx); got != db.ToolPackAuto {
		t.Fatalf("ToolPackFrom = %q, want auto", got)
	}
	ctx = WithToolPack(context.Background(), " WEB ")
	if got := ToolPackFrom(ctx); got != db.ToolPackWeb {
		t.Fatalf("ToolPackFrom = %q, want web", got)
	}
}

func TestToolPackDoesNotChangeSchemaOrInput(t *testing.T) {
	// A filter must not mutate the tool objects themselves; only the returned
	// slice changes. This protects the cache-stable shared catalog.
	tool := actool.Build(actool.Spec{
		Name:   "ghidra_status",
		Schema: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}},
	})
	before, _ := json.Marshal(tool.InputSchema())
	def := DeferredInfo{}
	deferToolPack(WithToolPack(context.Background(), db.ToolPackWeb), "worker", []actool.CoreTool{tool}, &def)
	after, _ := json.Marshal(tool.InputSchema())
	if string(before) != string(after) {
		t.Fatalf("filter mutated the tool schema")
	}
}
