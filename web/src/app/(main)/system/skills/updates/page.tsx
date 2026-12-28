"use client";

import * as React from "react";

import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { apiFetch, errorMessage } from "@/lib/api-fetch";

type Json = Record<string, any>;

async function api<T = any>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (init?.body) headers["Content-Type"] = "application/json";
  const res = await apiFetch(path, {
    ...init,
    headers: { ...headers, ...((init?.headers as Record<string, string> | undefined) ?? {}) },
  });
  if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`));
  const text = await res.text();
  return (text ? JSON.parse(text) : {}) as T;
}

function errText(e: unknown): string {
  return (e as Error)?.message ?? String(e);
}

function fmtTime(v?: string | null): string {
  if (!v) return "—";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return String(v);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-xs">
      <span className="text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

function Pre({ children }: { children: React.ReactNode }) {
  return (
    <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md border bg-muted/40 p-2 font-mono text-xs">
      {children}
    </pre>
  );
}

function riskVariant(risk: string): "default" | "secondary" | "destructive" | "outline" {
  if (risk === "high") return "destructive";
  if (risk === "medium") return "secondary";
  return "outline";
}

function statusVariant(status: string): "default" | "secondary" | "destructive" | "outline" {
  if (status === "succeeded" || status === "applied") return "default";
  if (status === "failed" || status === "rejected" || status === "stale") return "destructive";
  if (status === "running" || status === "pending") return "secondary";
  return "outline";
}

const SOURCE_KINDS = ["rss", "atom", "json_api", "html_page", "attack", "owasp"];
const TRUST_TIERS = ["official", "vendor", "research", "community"];

const EMPTY_SOURCE = {
  name: "",
  kind: "rss",
  url: "",
  trust: "community",
  auto_apply: false,
  poll_interval_s: "86400",
  target_skills: "",
  auth: "",
};

export default function SkillUpdatesPage() {
  const [settings, setSettings] = React.useState<Json | null>(null);
  const [form, setForm] = React.useState<Json>({});
  const [profiles, setProfiles] = React.useState<Json[]>([]);
  const [status, setStatus] = React.useState<Json | null>(null);
  const [savingSettings, setSavingSettings] = React.useState(false);
  const [runs, setRuns] = React.useState<Json[]>([]);

  const [sources, setSources] = React.useState<Json[]>([]);
  const [catalog, setCatalog] = React.useState<Json[]>([]);
  const [sourceForm, setSourceForm] = React.useState<Json>(EMPTY_SOURCE);
  const [sourceFormOpen, setSourceFormOpen] = React.useState(false);
  const [sourceTest, setSourceTest] = React.useState<{ id: number; result: Json } | null>(null);

  const [proposals, setProposals] = React.useState<Json[]>([]);
  const [selectedProposal, setSelectedProposal] = React.useState<Json | null>(null);

  const [skills, setSkills] = React.useState<Json[]>([]);
  const [revSkill, setRevSkill] = React.useState("");
  const [revisions, setRevisions] = React.useState<Json | null>(null);
  const [revDiff, setRevDiff] = React.useState<Json | null>(null);
  const [intel, setIntel] = React.useState<Json | null>(null);
  const [revNote, setRevNote] = React.useState("");

  const loadSettings = React.useCallback(async () => {
    const r = await api<Json>("/skills/refresh/settings");
    setSettings(r.settings);
    setProfiles(r.profiles ?? []);
    setForm({
      ...r.settings,
      model_profile_id: Number(r.settings.model_profile_id ?? 0) > 0 ? String(r.settings.model_profile_id) : "",
    });
  }, []);

  const loadStatus = React.useCallback(async () => {
    const [st, rs] = await Promise.all([
      api<Json>("/skills/refresh/status"),
      api<Json>("/skills/refresh/runs?limit=20"),
    ]);
    setStatus(st);
    setRuns(rs.runs ?? []);
  }, []);

  const loadSources = React.useCallback(async () => {
    const [s, c] = await Promise.all([
      api<Json>("/skills/refresh/sources"),
      api<Json>("/skills/refresh/sources/catalog"),
    ]);
    setSources(s.sources ?? []);
    setCatalog(c.catalog ?? []);
  }, []);

  const loadPending = React.useCallback(async () => {
    const r = await api<Json>("/skills/refresh/proposals?status=pending&limit=100");
    setProposals(r.proposals ?? []);
  }, []);

  const loadSkills = React.useCallback(async () => {
    const r = await api<Json>("/skills");
    const list: Json[] = r.skills ?? [];
    setSkills(list);
    setRevSkill((cur) => cur || String(list[0]?.name ?? ""));
  }, []);

  const loadRevisions = React.useCallback(async (name: string) => {
    if (!name) {
      setRevisions(null);
      setIntel(null);
      return;
    }
    const [revs, intelR] = await Promise.all([
      api<Json>(`/skills/${encodeURIComponent(name)}/revisions`),
      api<Json>(`/skills/${encodeURIComponent(name)}/intel`),
    ]);
    setRevisions(revs);
    setIntel(intelR);
    setRevDiff(null);
  }, []);

  React.useEffect(() => {
    Promise.all([loadSettings(), loadStatus(), loadSources(), loadPending(), loadSkills()]).catch((e) =>
      toast.error(errText(e)),
    );
    const timer = setInterval(() => {
      loadStatus().catch(() => undefined);
      loadPending().catch(() => undefined);
    }, 5000);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  React.useEffect(() => {
    if (revSkill) loadRevisions(revSkill).catch((e) => toast.error(errText(e)));
  }, [revSkill, loadRevisions]);

  async function saveSettings(patch: Json, message: string) {
    setSavingSettings(true);
    try {
      await api("/skills/refresh/settings", { method: "PUT", body: JSON.stringify(patch) });
      await Promise.all([loadSettings(), loadStatus()]);
      toast.success(message);
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setSavingSettings(false);
    }
  }

  async function toggleEnabled(next: boolean) {
    await saveSettings({ enabled: next }, next ? "Automatic updates enabled" : "Automatic updates disabled");
  }

  async function saveAdvanced() {
    const body: Json = {
      interval_seconds: Number(form.interval_seconds) || 86400,
      auto_apply_mode: form.auto_apply_mode === "trusted" ? "trusted" : "manual",
      item_ttl_days: Number(form.item_ttl_days) || 30,
      daily_input_token_limit: Number(form.daily_input_token_limit) || 200000,
      max_items_per_source: Number(form.max_items_per_source) || 10,
      max_items_per_run: Number(form.max_items_per_run) || 40,
      max_proposals_per_run: Number(form.max_proposals_per_run) || 6,
      max_entries: Number(form.max_entries) || 12,
      max_block_bytes: Number(form.max_block_bytes) || 8192,
      max_item_age_days: Number(form.max_item_age_days) || 120,
      model_profile_id: form.model_profile_id === "" ? 0 : Number(form.model_profile_id),
    };
    await saveSettings(body, "Update settings saved");
  }

  async function runNow() {
    try {
      await api("/skills/refresh/run", { method: "POST", body: JSON.stringify({}) });
      toast.success("Checking sources now");
      await loadStatus();
      setTimeout(() => {
        loadPending().catch(() => undefined);
        loadStatus().catch(() => undefined);
      }, 2500);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  function applyCatalog(index: string) {
    if (!index) return;
    const c = catalog[Number(index)];
    if (!c) return;
    setSourceForm({
      name: c.name ?? "",
      kind: c.kind ?? "rss",
      url: c.url ?? "",
      trust: c.trust ?? "community",
      auto_apply: Boolean(c.auto_apply),
      poll_interval_s: String(c.poll_interval_s ?? 86400),
      target_skills: Array.isArray(c.target_skills) ? c.target_skills.join(", ") : "",
      auth: "",
    });
    setSourceFormOpen(true);
  }

  async function addSource() {
    if (!String(sourceForm.name ?? "").trim() || !String(sourceForm.url ?? "").trim()) {
      toast.error("Name and URL are required");
      return;
    }
    try {
      await api("/skills/refresh/sources", {
        method: "POST",
        body: JSON.stringify({
          name: String(sourceForm.name).trim(),
          kind: String(sourceForm.kind ?? "rss"),
          url: String(sourceForm.url).trim(),
          trust: String(sourceForm.trust ?? "community"),
          auto_apply: Boolean(sourceForm.auto_apply),
          enabled: true,
          poll_interval_s: Number(sourceForm.poll_interval_s) || 86400,
          target_skills: String(sourceForm.target_skills ?? "")
            .split(",")
            .map((s) => s.trim())
            .filter(Boolean),
          auth: String(sourceForm.auth ?? ""),
        }),
      });
      toast.success("Source added");
      setSourceForm(EMPTY_SOURCE);
      setSourceFormOpen(false);
      await loadSources();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function patchSource(id: number, patch: Json, message: string) {
    try {
      await api(`/skills/refresh/sources/${id}`, { method: "PATCH", body: JSON.stringify(patch) });
      toast.success(message);
      await loadSources();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteSource(id: number) {
    if (typeof window !== "undefined" && !window.confirm("Delete this source? Existing notes are not removed.")) return;
    try {
      await api(`/skills/refresh/sources/${id}`, { method: "DELETE" });
      toast.success("Source deleted");
      await loadSources();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function testSource(id: number) {
    try {
      const result = await api<Json>(`/skills/refresh/sources/${id}/test`, { method: "POST", body: "{}" });
      setSourceTest({ id, result });
      if (result.ok) toast.success(`Source works — ${result.item_count} item(s) found`);
      else toast.error(`Source failed: ${String(result.error)}`);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function setSourceAuth(id: number) {
    if (typeof window === "undefined") return;
    const auth = window.prompt("Authorization header value. Leave blank to cancel.");
    if (auth == null || auth === "") return;
    await patchSource(id, { auth }, "Source authentication saved");
  }

  async function reviewProposal(id: number) {
    try {
      const detail = await api<Json>(`/skills/refresh/proposals/${id}`);
      setSelectedProposal(detail);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function approveProposal(id: number) {
    if (typeof window !== "undefined" && !window.confirm("Apply this suggested update to the skill file now?")) return;
    try {
      await api(`/skills/refresh/proposals/${id}/approve`, {
        method: "POST",
        body: JSON.stringify({ confirm: true }),
      });
      toast.success("Update applied");
      setSelectedProposal(null);
      await Promise.all([loadPending(), loadStatus()]);
      if (revSkill) await loadRevisions(revSkill);
    } catch (e) {
      toast.error(errText(e));
      await loadPending();
    }
  }

  async function rejectProposal(id: number) {
    let note = "";
    if (typeof window !== "undefined") {
      const value = window.prompt("Reason for rejecting this update (optional):", "");
      if (value == null) return;
      note = value;
    }
    try {
      await api(`/skills/refresh/proposals/${id}/reject`, { method: "POST", body: JSON.stringify({ note }) });
      toast.success("Update rejected");
      setSelectedProposal(null);
      await loadPending();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function regenerateProposal(id: number) {
    try {
      const result = await api<Json>(`/skills/refresh/proposals/${id}/regenerate`, { method: "POST", body: "{}" });
      toast.success(`New suggestion #${result.proposal?.id}`);
      await loadPending();
      if (result.proposal?.id) await reviewProposal(Number(result.proposal.id));
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function showRevisionDiff(rev: number) {
    if (!revSkill) return;
    try {
      const result = await api<Json>(`/skills/${encodeURIComponent(revSkill)}/revisions/${rev}/diff`);
      setRevDiff(result);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function rollback(rev: number) {
    if (!revSkill || typeof window === "undefined") return;
    if (!window.confirm(`Restore ${revSkill} to version ${rev}? The current file is saved as a new version first.`))
      return;
    try {
      const result = await api<Json>(`/skills/${encodeURIComponent(revSkill)}/rollback`, {
        method: "POST",
        body: JSON.stringify({ revision: rev, confirm: true, note: revNote }),
      });
      toast.success(`Restored version ${result.revision?.revision}`);
      setRevNote("");
      await loadRevisions(revSkill);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  const activeRun = Number(status?.active_run_id ?? 0);
  const enabled = Boolean(settings?.enabled);

  return (
    <div className="flex flex-1 flex-col gap-4">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">Skill updates</h1>
        <p className="max-w-3xl text-sm text-muted-foreground">
          Keeps existing skills current. It reads public security sources and suggests short, cited notes. It does not
          train the model, read project data, or change a file until you approve a suggestion.
        </p>
      </div>

      <Card>
        <CardHeader className="py-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="text-sm">Automatic checks</CardTitle>
              <CardDescription>
                {enabled
                  ? "Sources are checked on a schedule."
                  : "Automatic checks are off. You can still run a manual check."}
              </CardDescription>
            </div>
            <Badge variant={enabled ? "default" : "outline"}>{enabled ? "On" : "Off"}</Badge>
          </div>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          <div className="flex flex-wrap items-center gap-3">
            <div className="flex items-center gap-2">
              <Switch checked={enabled} onCheckedChange={toggleEnabled} disabled={savingSettings} />
              <span className="text-xs text-muted-foreground">{savingSettings ? "Saving…" : "Scheduled checks"}</span>
            </div>
            <Button size="sm" onClick={runNow} disabled={activeRun > 0 || sources.length === 0}>
              {activeRun > 0 ? "Checking…" : "Check now"}
            </Button>
            <span className="text-xs text-muted-foreground">
              Last check: {fmtTime(status?.last_run?.finished_at ?? status?.last_run?.started_at)} · Next:{" "}
              {fmtTime(status?.next_run_at)} · Sources: {sources.length} · Waiting: {proposals.length}
            </span>
          </div>
          {!enabled && (
            <p className="text-xs text-muted-foreground">
              The switch only controls the schedule. Manual checks use the same review flow.
            </p>
          )}
          {sources.length === 0 && (
            <p className="text-xs text-muted-foreground">Add at least one source below before running a check.</p>
          )}

          <details className="rounded-md border p-3">
            <summary className="cursor-pointer text-xs font-medium">Schedule, model, and review mode</summary>
            <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-3">
              <Field label="Check interval (seconds)">
                <Input
                  type="number"
                  value={String(form.interval_seconds ?? "")}
                  onChange={(e) => setForm((f) => ({ ...f, interval_seconds: e.target.value }))}
                />
              </Field>
              <Field label="Model profile">
                <NativeSelect
                  value={String(form.model_profile_id ?? "")}
                  onChange={(e) => setForm((f) => ({ ...f, model_profile_id: e.target.value }))}
                >
                  <NativeSelectOption value="">(use active profile / automatic draft)</NativeSelectOption>
                  {profiles.map((p) => (
                    <NativeSelectOption key={p.id} value={String(p.id)}>
                      {p.name}
                      {p.is_default ? " (default)" : ""}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Field>
              <Field label="Review mode">
                <NativeSelect
                  value={String(form.auto_apply_mode ?? "manual")}
                  onChange={(e) => setForm((f) => ({ ...f, auto_apply_mode: e.target.value }))}
                >
                  <NativeSelectOption value="manual">Review every update</NativeSelectOption>
                  <NativeSelectOption value="trusted">Auto-apply trusted sources</NativeSelectOption>
                </NativeSelect>
              </Field>
            </div>
            {profiles.length === 0 && (
              <p className="mt-2 text-xs text-muted-foreground">
                No model profile is configured. Notes are drafted deterministically from source metadata; that is still
                useful and fully reviewed.
              </p>
            )}
            {form.auto_apply_mode === "trusted" && (
              <p className="mt-2 text-xs text-amber-600 dark:text-amber-400">
                Automatic apply is only possible for enabled sources marked “allow auto-apply” in the official or vendor
                trust tier. Everything else still waits for review.
              </p>
            )}
            <details className="mt-3 rounded border p-2">
              <summary className="cursor-pointer text-xs text-muted-foreground">Advanced limits</summary>
              <div className="mt-2 grid grid-cols-2 gap-2 md:grid-cols-4">
                <Field label="Item retention (days)">
                  <Input
                    type="number"
                    value={String(form.item_ttl_days ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, item_ttl_days: e.target.value }))}
                  />
                </Field>
                <Field label="Daily token budget">
                  <Input
                    type="number"
                    value={String(form.daily_input_token_limit ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, daily_input_token_limit: e.target.value }))}
                  />
                </Field>
                <Field label="Items per source">
                  <Input
                    type="number"
                    value={String(form.max_items_per_source ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_items_per_source: e.target.value }))}
                  />
                </Field>
                <Field label="Items per check">
                  <Input
                    type="number"
                    value={String(form.max_items_per_run ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_items_per_run: e.target.value }))}
                  />
                </Field>
                <Field label="Suggestions per check">
                  <Input
                    type="number"
                    value={String(form.max_proposals_per_run ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_proposals_per_run: e.target.value }))}
                  />
                </Field>
                <Field label="Notes per skill">
                  <Input
                    type="number"
                    value={String(form.max_entries ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_entries: e.target.value }))}
                  />
                </Field>
                <Field label="Note block size (bytes)">
                  <Input
                    type="number"
                    value={String(form.max_block_bytes ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_block_bytes: e.target.value }))}
                  />
                </Field>
                <Field label="Ignore items older than (days)">
                  <Input
                    type="number"
                    value={String(form.max_item_age_days ?? "")}
                    onChange={(e) => setForm((f) => ({ ...f, max_item_age_days: e.target.value }))}
                  />
                </Field>
              </div>
            </details>
            <div className="mt-3">
              <Button size="sm" variant="outline" onClick={saveAdvanced} disabled={savingSettings}>
                Save settings
              </Button>
            </div>
          </details>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Updates waiting for review ({proposals.length})</CardTitle>
          <CardDescription>Every suggested change is shown before it is applied.</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-2 text-sm">
          {proposals.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              Nothing waiting. Run a check when you want fresh suggestions.
            </p>
          ) : (
            proposals.map((p) => (
              <div key={p.id} className="rounded-md border p-3">
                <div className="flex flex-wrap items-start gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{p.skill_name}</span>
                      <Badge variant={riskVariant(String(p.risk))}>{String(p.risk)} risk</Badge>
                      <span className="text-xs text-muted-foreground">{fmtTime(p.created_at)}</span>
                    </div>
                    <p className="mt-1 break-words text-xs text-muted-foreground">{p.summary}</p>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    <Button size="sm" variant="outline" onClick={() => reviewProposal(Number(p.id))}>
                      Review
                    </Button>
                    <Button size="sm" onClick={() => approveProposal(Number(p.id))}>
                      Approve
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => rejectProposal(Number(p.id))}>
                      Reject
                    </Button>
                  </div>
                </div>
                {selectedProposal && selectedProposal.proposal?.id === p.id && (
                  <div className="mt-3 flex flex-col gap-2 border-t pt-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-xs font-medium">Suggested change</span>
                      <span className="ms-auto flex gap-1">
                        <Button size="sm" variant="outline" onClick={() => setSelectedProposal(null)}>
                          Close
                        </Button>
                        <Button
                          size="sm"
                          onClick={() => approveProposal(Number(p.id))}
                          disabled={!selectedProposal.base_valid}
                        >
                          Approve
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => rejectProposal(Number(p.id))}>
                          Reject
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => regenerateProposal(Number(p.id))}>
                          Regenerate
                        </Button>
                      </span>
                    </div>
                    {!selectedProposal.base_valid && (
                      <p className="text-xs text-amber-600 dark:text-amber-400">
                        This skill changed after the suggestion was drafted. Regenerate it before approving.
                      </p>
                    )}
                    {selectedProposal.proposal?.rationale && (
                      <p className="text-xs text-muted-foreground">{selectedProposal.proposal.rationale}</p>
                    )}
                    <div className="text-xs font-medium">Sources</div>
                    {(selectedProposal.sources ?? []).length === 0 ? (
                      <p className="text-xs text-muted-foreground">No citations recorded.</p>
                    ) : (
                      <ul className="flex flex-col gap-1 text-xs">
                        {(selectedProposal.sources ?? []).map((s: Json) => (
                          <li key={s.ref_key} className="rounded border p-1">
                            <a className="underline" href={s.canonical_url} target="_blank" rel="noreferrer noopener">
                              {s.title || s.canonical_url}
                            </a>
                            {s.publisher ? <span className="text-muted-foreground"> — {s.publisher}</span> : null}
                          </li>
                        ))}
                      </ul>
                    )}
                    <div className="text-xs font-medium">Suggested notes</div>
                    <Pre>{String(selectedProposal.proposal?.diff || "(no changes)")}</Pre>
                  </div>
                )}
              </div>
            ))
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2 py-3">
          <div>
            <CardTitle className="text-sm">Sources ({sources.length})</CardTitle>
            <CardDescription>Public feeds or advisory pages used to draft notes.</CardDescription>
          </div>
          <Button size="sm" variant="outline" onClick={() => setSourceFormOpen((v) => !v)}>
            {sourceFormOpen ? "Cancel" : "Add source"}
          </Button>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          {sourceFormOpen && (
            <div className="flex flex-col gap-2 rounded-md border p-3">
              <div className="flex flex-wrap items-end gap-2">
                <Field label="Use a suggested source">
                  <NativeSelect value="" onChange={(e) => applyCatalog(e.target.value)}>
                    <NativeSelectOption value="">(optional)</NativeSelectOption>
                    {catalog.map((c, i) => (
                      <NativeSelectOption key={c.key ?? c.name} value={String(i)}>
                        {c.name} · {c.kind} · {c.trust}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
              </div>
              <div className="grid grid-cols-1 gap-2 md:grid-cols-4">
                <Field label="Name">
                  <Input
                    value={String(sourceForm.name ?? "")}
                    onChange={(e) => setSourceForm((f) => ({ ...f, name: e.target.value }))}
                  />
                </Field>
                <Field label="URL">
                  <Input
                    value={String(sourceForm.url ?? "")}
                    onChange={(e) => setSourceForm((f) => ({ ...f, url: e.target.value }))}
                    placeholder="https://example.org/feed.xml"
                  />
                </Field>
                <Field label="Type">
                  <NativeSelect
                    value={String(sourceForm.kind ?? "rss")}
                    onChange={(e) => setSourceForm((f) => ({ ...f, kind: e.target.value }))}
                  >
                    {SOURCE_KINDS.map((k) => (
                      <NativeSelectOption key={k} value={k}>
                        {k}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
                <Field label="Trust">
                  <NativeSelect
                    value={String(sourceForm.trust ?? "community")}
                    onChange={(e) => setSourceForm((f) => ({ ...f, trust: e.target.value }))}
                  >
                    {TRUST_TIERS.map((tier) => (
                      <NativeSelectOption key={tier} value={tier}>
                        {tier}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
              </div>
              <details className="rounded border p-2">
                <summary className="cursor-pointer text-xs text-muted-foreground">Optional settings</summary>
                <div className="mt-2 grid grid-cols-1 gap-2 md:grid-cols-3">
                  <Field label="Check interval (seconds)">
                    <Input
                      value={String(sourceForm.poll_interval_s ?? "86400")}
                      onChange={(e) => setSourceForm((f) => ({ ...f, poll_interval_s: e.target.value }))}
                    />
                  </Field>
                  <Field label="Target skills (comma-separated)">
                    <Input
                      value={String(sourceForm.target_skills ?? "")}
                      onChange={(e) => setSourceForm((f) => ({ ...f, target_skills: e.target.value }))}
                      placeholder="(all skills)"
                    />
                  </Field>
                  <Field label="Auth header (optional)">
                    <Input
                      type="password"
                      value={String(sourceForm.auth ?? "")}
                      onChange={(e) => setSourceForm((f) => ({ ...f, auth: e.target.value }))}
                      placeholder="Bearer …"
                    />
                  </Field>
                </div>
                <label className="mt-2 flex items-center gap-2 text-xs">
                  <input
                    type="checkbox"
                    checked={Boolean(sourceForm.auto_apply)}
                    onChange={(e) => setSourceForm((f) => ({ ...f, auto_apply: e.target.checked }))}
                  />
                  Allow automatic apply when review mode is “trusted”
                </label>
              </details>
              <div>
                <Button size="sm" onClick={addSource}>
                  Add source
                </Button>
              </div>
            </div>
          )}

          {sources.length === 0 ? (
            <p className="text-xs text-muted-foreground">No sources yet. Add one above to start checking.</p>
          ) : (
            <div className="flex flex-col gap-2">
              {sources.map((s) => (
                <div key={s.id} className="rounded-md border p-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Switch
                      checked={Boolean(s.enabled)}
                      onCheckedChange={() =>
                        patchSource(s.id, { enabled: !s.enabled }, s.enabled ? "Source disabled" : "Source enabled")
                      }
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{s.name}</span>
                        <Badge variant="outline">{s.trust}</Badge>
                        {s.auto_apply && <Badge variant="secondary">auto-apply</Badge>}
                        {s.has_auth && <Badge variant="outline">auth</Badge>}
                      </div>
                      <div className="mt-0.5 break-all font-mono text-xs text-muted-foreground">{s.url}</div>
                      {s.last_error && (
                        <div className="mt-1 text-xs text-red-600 dark:text-red-400">{s.last_error}</div>
                      )}
                      <div className="mt-1 text-xs text-muted-foreground">
                        Last checked: {fmtTime(s.last_polled_at)} · Next: {fmtTime(s.next_poll_at)}
                      </div>
                    </div>
                    <div className="flex flex-wrap gap-1">
                      <Button size="sm" variant="outline" onClick={() => testSource(s.id)}>
                        Test
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => deleteSource(s.id)}>
                        Delete
                      </Button>
                    </div>
                  </div>
                  <details className="mt-2 border-t pt-2">
                    <summary className="cursor-pointer text-xs text-muted-foreground">Advanced</summary>
                    <div className="mt-2 flex flex-wrap items-center gap-3 text-xs">
                      <label className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={Boolean(s.auto_apply)}
                          onChange={(e) =>
                            patchSource(s.id, { auto_apply: e.target.checked }, "Source auto-apply updated")
                          }
                        />
                        Allow auto-apply in trusted mode
                      </label>
                      <Button size="sm" variant="outline" onClick={() => setSourceAuth(s.id)}>
                        Set auth
                      </Button>
                      {s.has_auth && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => patchSource(s.id, { clear_auth: true }, "Source auth cleared")}
                        >
                          Clear auth
                        </Button>
                      )}
                    </div>
                  </details>
                  {sourceTest && sourceTest.id === s.id && (
                    <div className="mt-2 rounded border p-2 text-xs">
                      {sourceTest.result.ok ? (
                        <div className="flex flex-col gap-1">
                          <div>
                            Found {sourceTest.result.item_count} item(s) from{" "}
                            <span className="font-mono">{sourceTest.result.final_url}</span>
                          </div>
                          {(sourceTest.result.items ?? []).slice(0, 5).map((item: Json, i: number) => (
                            <div key={i} className="text-muted-foreground">
                              {item.title}
                            </div>
                          ))}
                        </div>
                      ) : (
                        <div className="text-red-600 dark:text-red-400">{String(sourceTest.result.error)}</div>
                      )}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <details className="rounded-lg border bg-card">
        <summary className="cursor-pointer px-4 py-3 text-sm font-medium">History and versions</summary>
        <div className="flex flex-col gap-4 border-t p-4">
          <div>
            <h3 className="mb-2 text-xs font-medium">Recent checks</h3>
            {runs.length === 0 ? (
              <p className="text-xs text-muted-foreground">No checks yet.</p>
            ) : (
              <div className="overflow-auto">
                <table className="w-full text-start text-xs">
                  <thead>
                    <tr className="border-b text-muted-foreground">
                      <th className="p-1">When</th>
                      <th className="p-1">Trigger</th>
                      <th className="p-1">Result</th>
                      <th className="p-1">New items</th>
                      <th className="p-1">Suggestions</th>
                      <th className="p-1">Auto-applied</th>
                      <th className="p-1">Error</th>
                    </tr>
                  </thead>
                  <tbody>
                    {runs.map((run) => (
                      <tr key={run.id} className="border-b align-top">
                        <td className="p-1">{fmtTime(run.started_at)}</td>
                        <td className="p-1">{run.trigger}</td>
                        <td className="p-1">
                          <Badge variant={statusVariant(String(run.status))}>{run.status}</Badge>
                        </td>
                        <td className="p-1">{run.items_new}</td>
                        <td className="p-1">{run.proposals_created}</td>
                        <td className="p-1">{run.proposals_auto_applied}</td>
                        <td className="max-w-[18rem] break-words p-1 text-red-600 dark:text-red-400">
                          {run.error || ""}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          <div>
            <div className="mb-2 flex flex-wrap items-end gap-2">
              <Field label="Skill">
                <NativeSelect value={revSkill} onChange={(e) => setRevSkill(e.target.value)}>
                  {skills.map((s) => (
                    <NativeSelectOption key={s.name} value={s.name}>
                      {s.name}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Field>
              <Button size="sm" variant="outline" onClick={() => revSkill && loadRevisions(revSkill)}>
                Reload
              </Button>
            </div>
            {revisions?.drifted && (
              <p className="mb-2 text-xs text-amber-600 dark:text-amber-400">
                The skill file changed outside the recorded versions. Saving a new version will preserve it before the
                next change.
              </p>
            )}
            {revisions && (
              <div className="overflow-auto">
                <table className="w-full text-start text-xs">
                  <thead>
                    <tr className="border-b text-muted-foreground">
                      <th className="p-1">Version</th>
                      <th className="p-1">Source</th>
                      <th className="p-1">Applied</th>
                      <th className="p-1">Note</th>
                      <th className="p-1">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(revisions.revisions ?? []).map((r: Json) => (
                      <tr key={r.revision} className="border-b">
                        <td className="p-1 font-mono">{r.revision}</td>
                        <td className="p-1">{r.source}</td>
                        <td className="p-1">{fmtTime(r.applied_at)}</td>
                        <td className="max-w-[18rem] break-words p-1">{r.note}</td>
                        <td className="flex flex-wrap gap-1 p-1">
                          <Button size="sm" variant="outline" onClick={() => showRevisionDiff(Number(r.revision))}>
                            Diff
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => rollback(Number(r.revision))}>
                            Restore
                          </Button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <Field label="Restore note (optional)">
              <Input value={revNote} onChange={(e) => setRevNote(e.target.value)} />
            </Field>
            {revDiff && (
              <div className="mt-2 flex flex-col gap-1">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-medium">Version {revDiff.revision} changes</span>
                  <Button size="sm" variant="outline" onClick={() => setRevDiff(null)}>
                    Close
                  </Button>
                </div>
                <Pre>{String(revDiff.diff || "(no changes)")}</Pre>
              </div>
            )}
          </div>

          {intel && (
            <details className="rounded border p-2">
              <summary className="cursor-pointer text-xs font-medium">
                Current notes in {String(intel.skill)} {intel.has_block ? `(${intel.block_bytes} bytes)` : "(none yet)"}
              </summary>
              <div className="mt-2">
                {Array.isArray(intel.entries) && intel.entries.length > 0 ? (
                  <ul className="flex flex-col gap-1 text-xs">
                    {intel.entries.map((entry: string, i: number) => (
                      <li key={i} className="rounded border p-1 font-mono break-words">
                        {entry}
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="text-xs text-muted-foreground">No reviewed notes yet.</p>
                )}
              </div>
            </details>
          )}
        </div>
      </details>
    </div>
  );
}
