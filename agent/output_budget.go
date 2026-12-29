package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/norma/llm"
	actool "github.com/Autumn-27/norma/tool"
)

// Tool-output budgets. The harness has a single global cap (30K chars) that is
// too large for a 60K-token local context, and tool.Capture keeps only the head
// of an oversized result. These per-agent/per-tool caps keep the in-context
// representation small while preserving the complete output on disk:
//
//   - the result starts with a host-owned manifest (size, hash, artifact path,
//     read/search hints) so the model can retrieve the full data;
//   - the visible body is head + tail, so a scanner's final summary is not lost;
//   - the complete bytes are spilled exactly as tool.Capture does, and the
//     existing spill hooks share the file with the executor.
//
// The cap is a context budget, not a data-retention policy. An agent that needs
// the rest must read the named artifact; re-running the command is never
// required and must not be used to recover capped output.
const (
	workerOutputChars  = 12000
	plannerOutputChars = 12000
	mainOutputChars    = 16000
	goalsOutputChars   = 8000
	scannerOutputChars = 8000
)

// scannerLikeTools produce long, repetitive streams whose useful signal is
// usually a small summary at the head or tail. They get a tighter budget than
// Bash/Read, whose exact bytes may be needed for a proof.
var scannerLikeTools = map[string]bool{
	"ffuf_fuzz":                true,
	"nuclei_scan":              true,
	"sqlmap_test":              true,
	"httpx_probe":              true,
	"http_probe":               true,
	"traffic_get":              true,
	"traffic_messages":         true,
	"get_worker_trace":         true,
	"get_worker_output":        true,
	"search_all_worker_traces": true,
}

// outputBudgetSkipTools are never capped here. Skill's content is instructions
// the host injects as privileged Extra messages; truncating it would break the
// skill rather than merely shorten a tool result.
var outputBudgetSkipTools = map[string]bool{
	"Skill": true,
}

const outputBudgetMarker = "[full output preserved]"

// outputBudgetRule is code-owned guidance that survives editable prompt changes.
// It is appended to every role that can receive capped tool output.
const outputBudgetRule = "\n\n**Capped tool output**: a result containing `[full output preserved]` carries a manifest naming the complete artifact. Read or Grep that artifact before repeating a command; never re-run a command just because its output was capped. If compaction removed the path, recover it from a recorded fact or the task trace when available before re-running. When a large result matters to a later intent or finding, write its artifact path into a fact/finding so the next agent can retrieve it."

const outputBudgetSpillMarker = "persisted-output"

var outputBudgetSeq atomic.Int64

// outputBudgetTool is the last wrapper on every tool: it runs the tool, then
// replaces an oversized text result with a bounded manifest + head + tail while
// retaining the full output in the run's spill directory.
type outputBudgetTool struct {
	actool.CoreTool
	cap int
}

func (t *outputBudgetTool) AcceptsRawInput() bool {
	r, ok := t.CoreTool.(interface{ AcceptsRawInput() bool })
	return ok && r.AcceptsRawInput()
}

func (t *outputBudgetTool) Call(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	res, err := t.CoreTool.Call(ctx, in, tc)
	if err != nil {
		return res, err
	}
	return capToolResult(tc, res, t.cap, t.Name()), nil
}

// outputBudgetFor returns the in-context character budget for one agent/tool.
// 0 means "do not wrap".
func outputBudgetFor(agentKey, toolName string) int {
	if outputBudgetSkipTools[toolName] {
		return 0
	}
	if scannerLikeTools[toolName] {
		return scannerOutputChars
	}
	switch agentKey {
	case "worker":
		return workerOutputChars
	case "planner":
		return plannerOutputChars
	case "goals":
		return goalsOutputChars
	case "mainagent", "auto", "reporter", "bounty":
		return mainOutputChars
	default:
		return mainOutputChars
	}
}

// guardOutput installs the context budget on a tool. It must be applied after
// guardPanic so a panicking tool still becomes a normal error result that can
// be capped.
func guardOutput(agentKey string, t actool.CoreTool) actool.CoreTool {
	if _, ok := t.(*outputBudgetTool); ok {
		return t
	}
	cap := outputBudgetFor(agentKey, t.Name())
	if cap <= 0 {
		return t
	}
	return &outputBudgetTool{CoreTool: t, cap: cap}
}

// ensureOutputBudget applies the budget to tools added after AugmentTools (for
// example WebFetch, which is built after catalog resolution). Existing wrappers
// are left alone, so a tool is never capped twice.
func ensureOutputBudget(agentKey string, tools []actool.CoreTool) []actool.CoreTool {
	out := make([]actool.CoreTool, len(tools))
	for i, t := range tools {
		out[i] = guardOutput(agentKey, t)
	}
	return out
}

// capToolResult bounds the text blocks of res. Non-text blocks (images, etc.)
// are kept; Extra messages are host-privileged and are never touched.
func capToolResult(tc *actool.ToolContext, res actool.Result, limit int, toolName string) actool.Result {
	if limit <= 0 {
		return res
	}
	text, textBlocks := flattenTextBlocks(res.Content)
	if len(text) <= limit {
		return res
	}

	raw := text
	artifact := ""
	complete := true
	if strings.Contains(text, outputBudgetSpillMarker) {
		if p := spillPathFromCaptured(text); p != "" && artifactPathAllowed(tc, p) {
			if b, err := readCapturedArtifact(tc, p); err == nil {
				raw = string(b)
				artifact = p
			} else {
				// The tool already told us where the full output lives, but we cannot
				// read it from this process. Do not write a new "complete" artifact
				// containing only the captured head, and do not claim completeness.
				// The path is target-influenced text, so never echo it in the log.
				artifact = p
				complete = false
				slog.Warn("[output-budget] cannot read captured artifact", "tool", toolName, "err", err)
			}
		}
	}
	if artifact == "" {
		if p, err := spillContextOutput(tc, raw); err == nil {
			artifact = p
		} else if err != nil {
			complete = false
			slog.Warn("[output-budget] spill failed; leaving the result to the SDK cap", "tool", toolName, "bytes", len(raw), "err", err)
		}
	}
	if !complete {
		// Never trade away the middle of a result when the complete bytes are not
		// safely retrievable. The SDK's 30K net remains the backstop (and will spill
		// if it can), which is exactly the behavior that existed before this wrapper.
		return res
	}

	body := renderOutputBudget(raw, limit, artifact)
	// Replace only text blocks. The first text block carries the complete
	// bounded view; subsequent text blocks are dropped to avoid duplicating the
	// same bytes, while non-text blocks stay in their original order.
	out := make([]llm.ContentBlock, 0, len(res.Content)-len(textBlocks)+1)
	out = append(out, llm.TextBlock(body))
	for _, b := range res.Content {
		if b.Type != llm.BlockText {
			out = append(out, b)
		}
	}
	res.Content = out
	slog.Info("[output-budget] capped tool result", "tool", toolName, "full_bytes", len(raw), "cap", limit, "artifact", artifact != "")
	return res
}

// flattenTextBlocks returns the concatenated text and the indexes of text
// blocks. Most tools return one text block; the general form keeps the wrapper
// safe for tools that emit structured or multiple blocks.
func flattenTextBlocks(blocks []llm.ContentBlock) (string, []int) {
	var b strings.Builder
	var idx []int
	for i, block := range blocks {
		if block.Type != llm.BlockText {
			continue
		}
		idx = append(idx, i)
		b.WriteString(block.Text)
	}
	return b.String(), idx
}

const maxCapturedArtifactBytes = 16 << 20

var spillPathRE = regexp.MustCompile(`(?s)<persisted-output>.*?Full output saved to\s+(.+?)\s*</persisted-output>`)

// readCapturedArtifact reads a path named by a Capture marker only when it is
// inside this run's ToolOutputDir. The marker can appear in target-controlled
// output, so treating its path as arbitrary input would let a target make the
// server read an unrelated absolute path. os.Root also refuses symlink escapes.
func artifactPathAllowed(tc *actool.ToolContext, path string) bool {
	if tc == nil || tc.OutputDir == "" || path == "" {
		return false
	}
	dir, err := filepath.Abs(tc.OutputDir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

func readCapturedArtifact(tc *actool.ToolContext, path string) ([]byte, error) {
	if !artifactPathAllowed(tc, path) {
		return nil, fmt.Errorf("artifact path is outside the run output directory")
	}
	dir, err := filepath.Abs(tc.OutputDir)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCapturedArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxCapturedArtifactBytes {
		return nil, fmt.Errorf("artifact is larger than %d bytes", maxCapturedArtifactBytes)
	}
	return b, nil
}

// spillPathFromCaptured extracts the absolute path from Norma's Capture marker.
// The path is host-generated and is exactly the file the model is meant to read.
func spillPathFromCaptured(s string) string {
	m := spillPathRE.FindStringSubmatch(s)
	if len(m) != 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// spillContextOutput writes the complete raw output to the run's spill
// directory. It mirrors tool.Capture's ownership/permission rules: the
// directory is private and the file is owner-only.
func spillContextOutput(tc *actool.ToolContext, raw string) (string, error) {
	if tc == nil || tc.OutputDir == "" {
		return "", fmt.Errorf("no tool output directory")
	}
	dir, err := filepath.Abs(tc.OutputDir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("context-%d-%d.txt", time.Now().Unix(), outputBudgetSeq.Add(1))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// renderOutputBudget builds a bounded result whose total size stays close to
// limit. The manifest is emitted first so the model sees the retrieval path
// before the head/tail data.
func renderOutputBudget(raw string, limit int, artifact string) string {
	sum := sha256.Sum256([]byte(raw))
	lines := strings.Count(raw, "\n") + 1
	if raw == "" {
		lines = 0
	}
	artifactLine := "artifact=(unavailable; output could not be spilled)"
	readLine := "retrieval=(unavailable)"
	searchLine := ""
	if artifact != "" {
		q := strconv.Quote(artifact)
		artifactLine = "artifact=" + artifact
		readLine = "read=Read(file_path=" + q + ", offset=0, limit=100)"
		searchLine = "search=Grep(pattern=\"<text>\", path=" + q + ")"
	}
	head := fmt.Sprintf("%s\nfull_bytes=%d\nfull_lines=%d\nsha256=%s\n%s\n%s",
		outputBudgetMarker, len(raw), lines, hex.EncodeToString(sum[:]), artifactLine, readLine)
	if searchLine != "" {
		head += "\n" + searchLine
	}
	if artifact != "" {
		head += "\nshowing=head+tail; the artifact is the complete output. Read or Grep it before repeating the command.\n\n"
	} else {
		head += "\nshowing=head+tail; no artifact is available for the complete output.\n\n"
	}

	// Reserve the manifest; split the remainder roughly 60/40 so a scanner's
	// final summary survives along with the beginning of the run.
	remaining := limit - len(head)
	if remaining < 0 {
		return head
	}
	headN := remaining * 3 / 5
	tailN := remaining - headN
	body := cutUTF8Head(raw, headN)
	if tailN > 0 {
		tail := cutUTF8Tail(raw, tailN)
		if tail != "" {
			body += "\n\n... [tail] ...\n\n" + tail
		}
	}
	return head + body
}

func cutUTF8Head(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func cutUTF8Tail(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	start := len(s) - max
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
