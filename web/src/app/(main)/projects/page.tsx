"use client";

import * as React from "react";

import { toast } from "sonner";

import { LootView } from "@/components/loot-view";
import { OOBConsoleOverlay } from "@/components/oob-console";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { apiFetch, errorMessage } from "@/lib/api-fetch";
import { formatBytes } from "@/lib/format";
import { useActiveCompanyID } from "@/stores/company/company-store";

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

async function copyText(text: string): Promise<void> {
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    toast.success("copied");
  } catch {
    toast.error("copy failed");
  }
}

function fmtTime(v?: string | null): string {
  if (!v) return "-";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return String(v);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

function toLocalInput(iso?: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

function shortId(v?: string): string {
  return v ? v.slice(0, 8) : "-";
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

function Panel({ title, children, right }: { title: string; children: React.ReactNode; right?: React.ReactNode }) {
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2 py-3">
        <CardTitle className="text-sm">{title}</CardTitle>
        {right}
      </CardHeader>
      <CardContent className="flex flex-col gap-2 text-sm">{children}</CardContent>
    </Card>
  );
}

// ---------- Engagement tab ----------

function EngagementTab({ pid, onChanged }: { pid: number; onChanged: () => void }) {
  const [project, setProject] = React.useState<Json | null>(null);
  const [allowed, setAllowed] = React.useState<string[]>([]);
  const [mode, setMode] = React.useState("black_box");
  const [policy, setPolicy] = React.useState("operator_approval");
  const [retention, setRetention] = React.useState("7");
  const [authRef, setAuthRef] = React.useState("");
  const [windowStart, setWindowStart] = React.useState("");
  const [windowEnd, setWindowEnd] = React.useState("");
  const [roeShells, setRoeShells] = React.useState("operator_confirm");
  const [note, setNote] = React.useState("");

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/engagement`);
    setProject(r.project);
    setAllowed(r.allowed_next_stages ?? []);
    setMode(r.project.engagement_mode ?? "black_box");
    setPolicy(r.project.scope_policy ?? "operator_approval");
    setRetention(String(r.project.retention_days ?? 7));
    setAuthRef(r.project.authorization_ref ?? "");
    setWindowStart(toLocalInput(r.project.window_start));
    setWindowEnd(toLocalInput(r.project.window_end));
    const roe = (r.project.roe ?? {}) as Json;
    setRoeShells(String(roe.interactive_shells ?? "operator_confirm"));
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  async function save() {
    if (!project) return;
    const body: Json = {
      engagement_mode: mode,
      scope_policy: policy,
      retention_days: Number(retention) || 7,
      authorization_ref: authRef,
      roe: { ...((project.roe ?? {}) as Json), interactive_shells: roeShells },
      note,
    };
    if (windowStart) body.window_start = new Date(windowStart).toISOString();
    if (windowEnd) body.window_end = new Date(windowEnd).toISOString();
    try {
      await api(`/projects/${pid}/engagement`, { method: "POST", body: JSON.stringify(body) });
      toast.success("engagement updated");
      await load();
      onChanged();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function transition(stage: string) {
    try {
      await api(`/projects/${pid}/engagement`, {
        method: "POST",
        body: JSON.stringify({ engagement_stage: stage, note: note || `moved to ${stage}` }),
      });
      toast.success(`stage -> ${stage}`);
      await load();
      onChanged();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  if (!project) return <p className="text-muted-foreground">Loading engagement…</p>;
  return (
    <div className="flex flex-col gap-3">
      <Panel
        title={`Stage: ${String(project.engagement_stage)}`}
        right={<Badge variant="outline">{String(project.status)}</Badge>}
      >
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground text-xs">Next stage:</span>
          {allowed.length === 0 ? (
            <span className="text-xs text-muted-foreground">(terminal stage)</span>
          ) : (
            allowed.map((s) => (
              <Button key={s} size="sm" variant="outline" onClick={() => transition(s)}>
                Move to {s}
              </Button>
            ))
          )}
        </div>
        <Input
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Transition note (stored in audit log)"
        />
      </Panel>
      <Panel title="Rules of engagement & window">
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label="Engagement mode">
            <NativeSelect value={mode} onChange={(e) => setMode(e.target.value)}>
              <NativeSelectOption value="black_box">black_box</NativeSelectOption>
              <NativeSelectOption value="grey_box">grey_box</NativeSelectOption>
              <NativeSelectOption value="white_box">white_box</NativeSelectOption>
            </NativeSelect>
          </Field>
          <Field label="Scope policy">
            <NativeSelect value={policy} onChange={(e) => setPolicy(e.target.value)}>
              <NativeSelectOption value="operator_approval">operator_approval</NativeSelectOption>
              <NativeSelectOption value="auto_subdomains">auto_subdomains</NativeSelectOption>
            </NativeSelect>
          </Field>
          <Field label="Retention days (OOB raw bodies)">
            <Input type="number" value={retention} onChange={(e) => setRetention(e.target.value)} />
          </Field>
          <Field label="Authorization reference">
            <Input
              value={authRef}
              onChange={(e) => setAuthRef(e.target.value)}
              placeholder="SOW / ticket / letter ref"
            />
          </Field>
          <Field label="Window start (local time)">
            <Input type="datetime-local" value={windowStart} onChange={(e) => setWindowStart(e.target.value)} />
          </Field>
          <Field label="Window end (local time)">
            <Input type="datetime-local" value={windowEnd} onChange={(e) => setWindowEnd(e.target.value)} />
          </Field>
          <Field label="RoE: interactive_shells">
            <NativeSelect value={roeShells} onChange={(e) => setRoeShells(e.target.value)}>
              <NativeSelectOption value="operator_confirm">operator_confirm</NativeSelectOption>
              <NativeSelectOption value="allowed">allowed (still requires confirm per attach)</NativeSelectOption>
              <NativeSelectOption value="denied">denied</NativeSelectOption>
            </NativeSelect>
          </Field>
        </div>
        <div>
          <Button size="sm" onClick={save}>
            Save engagement settings
          </Button>
        </div>
      </Panel>
    </div>
  );
}

// ---------- Scope tab ----------

function ScopeTab({ pid }: { pid: number }) {
  const [rules, setRules] = React.useState<Json[]>([]);
  const [effect, setEffect] = React.useState("allow");
  const [kind, setKind] = React.useState("domain");
  const [raw, setRaw] = React.useState("");
  const [reason, setReason] = React.useState("");

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/scope`);
    setRules(r.rules ?? []);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  async function add() {
    if (!raw.trim()) {
      toast.error("value is required");
      return;
    }
    try {
      await api(`/projects/${pid}/scope`, {
        method: "POST",
        body: JSON.stringify({ kind, effect, raw: raw.trim(), reason }),
      });
      setRaw("");
      setReason("");
      toast.success("scope rule added");
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function remove(rid: number) {
    try {
      await api(`/projects/${pid}/scope/${rid}`, { method: "DELETE" });
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="rounded-md border bg-muted/30 p-2 text-xs text-muted-foreground">
        Scope is per project (one pentest). These rules apply only to this engagement; they are not shared with other
        projects under the same company.
      </p>
      <Panel title="Add scope rule">
        <div className="grid grid-cols-1 gap-2 md:grid-cols-6">
          <Field label="Effect">
            <NativeSelect value={effect} onChange={(e) => setEffect(e.target.value)}>
              <NativeSelectOption value="allow">allow</NativeSelectOption>
              <NativeSelectOption value="deny">deny</NativeSelectOption>
            </NativeSelect>
          </Field>
          <Field label="Kind">
            <NativeSelect value={kind} onChange={(e) => setKind(e.target.value)}>
              <NativeSelectOption value="domain">domain</NativeSelectOption>
              <NativeSelectOption value="url">url</NativeSelectOption>
              <NativeSelectOption value="ip">ip</NativeSelectOption>
              <NativeSelectOption value="cidr">cidr</NativeSelectOption>
              <NativeSelectOption value="keyword">keyword</NativeSelectOption>
              <NativeSelectOption value="icp">icp</NativeSelectOption>
            </NativeSelect>
          </Field>
          <div className="md:col-span-2">
            <Field label="Value">
              <Input
                value={raw}
                onChange={(e) => setRaw(e.target.value)}
                placeholder="https://app.example.com/path or example.com / 10.0.0.5 / 10.0.0.0/24"
              />
            </Field>
          </div>
          <Field label="Reason">
            <Input value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
          <div className="flex items-end">
            <Button size="sm" onClick={add}>
              Add rule
            </Button>
          </div>
        </div>
        <p className="text-muted-foreground text-xs">
          Deny always wins over allow. Discovery candidates only become allow rules after operator approval.
        </p>
      </Panel>
      <Panel title={`Scope rules (${rules.length})`}>
        {rules.length === 0 ? (
          <p className="text-muted-foreground text-xs">No scope rules yet.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Effect</th>
                  <th className="p-1">Kind</th>
                  <th className="p-1">Value</th>
                  <th className="p-1">Reason</th>
                  <th className="p-1">Origin</th>
                  <th className="p-1">Approved</th>
                  <th className="p-1" />
                </tr>
              </thead>
              <tbody>
                {rules.map((r) => (
                  <tr key={r.id} className="border-b">
                    <td className="p-1">
                      <Badge variant={r.effect === "deny" ? "destructive" : "outline"}>{r.effect}</Badge>
                    </td>
                    <td className="p-1">{r.kind}</td>
                    <td className="p-1 font-mono">{r.domain || r.net || r.value || r.raw}</td>
                    <td className="p-1">{r.reason}</td>
                    <td className="p-1">{r.origin}</td>
                    <td className="p-1">{r.approved_by_operator ? "yes" : "no"}</td>
                    <td className="p-1">
                      <Button size="sm" variant="outline" onClick={() => remove(r.id)}>
                        Delete
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- Project chat ----------

function ProjectChatTab({ pid }: { pid: number }) {
  const [items, setItems] = React.useState<Json[]>([]);

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/conversations?project_id=${pid}`);
    setItems(Array.isArray(r.conversations) ? (r.conversations as Json[]) : []);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  function openChat(conversationId?: number) {
    const query = new URLSearchParams({ project: String(pid) });
    if (conversationId) query.set("c", String(conversationId));
    window.open(`/chat?${query.toString()}`, "_self");
  }

  return (
    <div className="flex flex-col gap-3">
      <Panel
        title="Project chat"
        right={
          <Button size="sm" onClick={() => openChat()}>
            Open project chat
          </Button>
        }
      >
        <p className="text-muted-foreground text-xs">
          Conversations in this project share its isolation boundary. Their tools only see this project&apos;s tasks and
          findings, browser navigation is limited to the project&apos;s approved scope, and shell/HTTP execution is
          reserved for tasks.
        </p>
      </Panel>
      <Panel title={`Recent conversations (${items.length})`}>
        {items.length === 0 ? (
          <p className="text-muted-foreground text-xs">No conversations in this project yet.</p>
        ) : (
          <div className="flex flex-col gap-1">
            {items.map((c) => (
              <button
                key={String(c.id)}
                type="button"
                onClick={() => openChat(Number(c.id))}
                className="hover:bg-accent/50 flex min-w-0 items-center gap-2 rounded-md px-2 py-1 text-start text-xs"
              >
                <span className="min-w-0 flex-1 truncate">{String(c.title || "New conversation")}</span>
                <span className="text-muted-foreground shrink-0 font-mono">{String(c.agent_key)}</span>
                {c.running ? <Badge variant="outline">running</Badge> : null}
              </button>
            ))}
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- Intake tab ----------

function IntakeTab({ pid, onOpenDiscovery }: { pid: number; onOpenDiscovery: () => void }) {
  const [data, setData] = React.useState<Json | null>(null);
  const [busy, setBusy] = React.useState(false);
  const dataRef = React.useRef<Json | null>(null);
  dataRef.current = data;

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/intake`);
    setData(r);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
    // Keep polling only while the run is still moving; a ready or failed run
    // does not change until the operator acts.
    const timer = setInterval(() => {
      const status = String((dataRef.current?.run as Json | null | undefined)?.status ?? "");
      if (["uploading", "queued", "extracting", "translating"].includes(status)) {
        load().catch(() => undefined);
      }
    }, 3000);
    return () => clearInterval(timer);
  }, [load]);

  const run = data?.run as Json | null | undefined;
  const draft = (run?.draft ?? {}) as Json;
  const template = (draft.template ?? null) as Json | null;
  const files = (data?.files ?? []) as Json[];
  const pending = (data?.pending_credentials ?? []) as Json[];
  const active = ["uploading", "queued", "extracting", "translating"].includes(String(run?.status ?? ""));

  async function retry() {
    if (!run) return;
    if (
      !window.confirm(
        "Regenerate the draft? The current paused intake task is deleted and replaced; generated scope candidates stay pending.",
      )
    ) {
      return;
    }
    setBusy(true);
    try {
      await api(`/projects/${pid}/intake/${run.id}/retry`, { method: "POST" });
      await load();
      toast.success("Intake retry queued");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setBusy(false);
    }
  }

  async function approve(id: number) {
    try {
      await api(`/projects/${pid}/credentials/${id}/approve`, { method: "POST" });
      await load();
      toast.success("Credential approved");
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function removePending(id: number) {
    if (!window.confirm("Reject this credential proposal?")) return;
    try {
      await api(`/projects/${pid}/credentials/${id}`, { method: "DELETE" });
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  if (!run) {
    return (
      <Panel title="Project intake">
        <p className="text-muted-foreground text-xs">
          No intake folder has been uploaded. Create a new project with an intake folder, or use the API to upload one.
        </p>
      </Panel>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      <Panel
        title={`Intake run #${run.id}`}
        right={
          <div className="flex gap-1">
            {(run.status === "failed" || run.status === "ready") && (
              <Button size="sm" variant="outline" onClick={retry} disabled={busy}>
                Retry intake
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={onOpenDiscovery}>
              Review scope candidates
            </Button>
            {run.task_id ? (
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  window.open(`/function/tasks/detail?id=${encodeURIComponent(String(run.task_id))}`, "_self")
                }
              >
                Open paused task
              </Button>
            ) : (
              <Button size="sm" variant="outline" onClick={() => window.open("/function/tasks", "_self")}>
                Open tasks
              </Button>
            )}
          </div>
        }
      >
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <Badge variant={run.status === "failed" ? "destructive" : run.status === "ready" ? "default" : "outline"}>
            {run.status}
          </Badge>
          <span>{run.task_id ? `task #${run.task_id}` : "no task yet"}</span>
          <span>{run.file_count} files</span>
          <span>{(Number(run.total_bytes ?? 0) / 1024 / 1024).toFixed(2)} MB</span>
          {run.model ? <span>model: {run.model}</span> : null}
          {active ? <span className="text-muted-foreground">working…</span> : null}
        </div>
        {run.error ? <p className="text-destructive text-xs">{run.error}</p> : null}
        <p className="text-muted-foreground text-xs">
          The paused task is created only once the draft is ready, and it never runs on its own. Scope suggestions stay
          pending discovery candidates; extracted credentials stay pending until approved. Nothing is authorized
          automatically.
        </p>
      </Panel>

      <Panel title={`Files (${files.length})`}>
        {files.length === 0 ? (
          <p className="text-muted-foreground text-xs">No files.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Path</th>
                  <th className="p-1">Size</th>
                  <th className="p-1">Status</th>
                  <th className="p-1">Text</th>
                  <th className="p-1">Detail</th>
                </tr>
              </thead>
              <tbody>
                {files.map((f) => (
                  <tr key={String(f.id)} className="border-b">
                    <td className="p-1 font-mono">{f.rel_path}</td>
                    <td className="p-1">{formatBytes(Number(f.size ?? 0))}</td>
                    <td className="p-1">{f.status}</td>
                    <td className="p-1">{f.text_chars}</td>
                    <td className="p-1 text-muted-foreground">{f.error}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel title="Generated task draft">
        {draft.task ? (
          <div className="flex flex-col gap-1 text-xs">
            {template ? (
              <div className="rounded-md border bg-muted/40 px-2 py-1.5">
                <div>
                  <span className="text-muted-foreground">Template: </span>
                  {String(template.name || template.uid || "unknown")}
                  {template.confidence ? ` · ${String(template.confidence)} confidence` : ""}
                  {template.applied ? " · applied" : ""}
                </div>
                {template.target ? (
                  <div>
                    <span className="text-muted-foreground">Target: </span>
                    {String(template.target)}
                  </div>
                ) : null}
                {template.reason ? (
                  <div className="text-muted-foreground">Why: {String(template.reason)}</div>
                ) : null}
              </div>
            ) : null}
            <div>
              <span className="text-muted-foreground">Name: </span>
              {draft.task.name}
            </div>
            <div>
              <span className="text-muted-foreground">Description: </span>
              {draft.task.description}
            </div>
            <div>
              <span className="text-muted-foreground">Goal: </span>
              {draft.task.goal}
            </div>
            <div className="text-muted-foreground">
              Scope suggestions: {(draft.scope ?? []).length} · credentials: {(draft.credentials ?? []).length}
            </div>
          </div>
        ) : (
          <p className="text-muted-foreground text-xs">No draft yet.</p>
        )}
      </Panel>

      <Panel title={`Pending credentials (${pending.length})`}>
        {pending.length === 0 ? (
          <p className="text-muted-foreground text-xs">No pending credential proposals.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Domain</th>
                  <th className="p-1">Username</th>
                  <th className="p-1">Password</th>
                  <th className="p-1">Note</th>
                  <th className="p-1" />
                </tr>
              </thead>
              <tbody>
                {pending.map((c) => (
                  <tr key={String(c.id)} className="border-b">
                    <td className="p-1 font-mono">{c.domain}</td>
                    <td className="p-1">{c.username}</td>
                    <td className="p-1 font-mono">{c.password}</td>
                    <td className="p-1">{c.note}</td>
                    <td className="flex gap-1 p-1">
                      <Button size="sm" onClick={() => void approve(Number(c.id))}>
                        Approve
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => void removePending(Number(c.id))}>
                        Reject
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {draft.documentation ? (
        <Panel title="Extracted documentation">
          <pre className="max-h-72 overflow-auto whitespace-pre-wrap font-mono text-xs">{draft.documentation}</pre>
        </Panel>
      ) : null}
    </div>
  );
}

// ---------- Credentials tab ----------

function ProjectCredentialsTab({ pid, onChanged }: { pid: number; onChanged: () => void }) {
  const [creds, setCreds] = React.useState<Json[]>([]);
  const [domain, setDomain] = React.useState("");
  const [username, setUsername] = React.useState("");
  const [password, setPassword] = React.useState("");
  const [note, setNote] = React.useState("");
  const [saving, setSaving] = React.useState(false);

  const load = React.useCallback(async () => {
    const rows = await api<Json[]>(`/projects/${pid}/credentials`);
    setCreds(Array.isArray(rows) ? rows : []);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  async function add() {
    if (!domain.trim() || !username.trim()) {
      toast.error("domain and username are required");
      return;
    }
    setSaving(true);
    try {
      await api(`/projects/${pid}/credentials`, {
        method: "POST",
        body: JSON.stringify({ domain: domain.trim(), username: username.trim(), password, note: note.trim() }),
      });
      setDomain("");
      setUsername("");
      setPassword("");
      setNote("");
      await load();
      onChanged();
      toast.success("Project credential saved");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setSaving(false);
    }
  }

  async function remove(id: number) {
    if (!window.confirm("Delete this project credential?")) return;
    try {
      await api(`/projects/${pid}/credentials/${id}`, { method: "DELETE" });
      await load();
      onChanged();
      toast.success("Credential deleted");
    } catch (e) {
      toast.error(errText(e));
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <Panel title="Add project credential">
        <p className="text-muted-foreground text-xs">
          Shared test accounts for this project. Passwords are encrypted at rest and masked in the API; the agent reads
          them only inside the sandbox boundary.
        </p>
        <div className="grid grid-cols-1 gap-2 md:grid-cols-5">
          <Field label="Domain">
            <Input value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="portal.contoso.example" />
          </Field>
          <Field label="Username">
            <Input value={username} onChange={(e) => setUsername(e.target.value)} placeholder="tester" />
          </Field>
          <Field label="Password">
            <Input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••"
            />
          </Field>
          <Field label="Note">
            <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="role / scope" />
          </Field>
          <div className="flex items-end">
            <Button size="sm" onClick={add} disabled={saving}>
              Save credential
            </Button>
          </div>
        </div>
      </Panel>
      <Panel title={`Project credentials (${creds.length})`}>
        {creds.length === 0 ? (
          <p className="text-muted-foreground text-xs">No project credentials yet.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Domain</th>
                  <th className="p-1">Username</th>
                  <th className="p-1">Password</th>
                  <th className="p-1">Note</th>
                  <th className="p-1">Source</th>
                  <th className="p-1" />
                </tr>
              </thead>
              <tbody>
                {creds.map((c) => (
                  <tr key={String(c.id)} className="border-b">
                    <td className="p-1 font-mono">{c.domain}</td>
                    <td className="p-1">{c.username}</td>
                    <td className="p-1 font-mono">{c.password}</td>
                    <td className="p-1">{c.note}</td>
                    <td className="p-1">{c.source}</td>
                    <td className="p-1">
                      <Button size="sm" variant="outline" onClick={() => void remove(Number(c.id))}>
                        Delete
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- Documentation tab ----------

function DocumentationTab({
  pid,
  documentation,
  onSaved,
}: {
  pid: number;
  documentation: string;
  onSaved: () => void;
}) {
  const [doc, setDoc] = React.useState(documentation);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => setDoc(documentation), [documentation]);

  async function save() {
    setSaving(true);
    try {
      await api(`/projects/${pid}`, { method: "PATCH", body: JSON.stringify({ documentation: doc }) });
      onSaved();
      toast.success("Documentation saved");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Panel title="Project documentation">
      <p className="text-muted-foreground text-xs">
        Engagement notes, rules of engagement, credentials policy, contacts, authorization details and test-window
        caveats. Markdown is kept as text.
      </p>
      <textarea
        className="min-h-72 w-full rounded-md border bg-transparent p-2 font-mono text-xs"
        value={doc}
        onChange={(e) => setDoc(e.target.value)}
        placeholder="Authorization reference, contacts, test windows, excluded systems, escalation path..."
      />
      <div>
        <Button size="sm" onClick={save} disabled={saving}>
          Save documentation
        </Button>
      </div>
    </Panel>
  );
}

// ---------- Candidates tab ----------

function CandidatesTab({ pid }: { pid: number }) {
  const [cands, setCands] = React.useState<Json[]>([]);
  const [kind, setKind] = React.useState("domain");
  const [value, setValue] = React.useState("");
  const [source, setSource] = React.useState("operator");
  const [note, setNote] = React.useState("");

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/candidates`);
    setCands(r.candidates ?? []);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  async function add() {
    if (!value.trim()) return;
    try {
      await api(`/projects/${pid}/candidates`, {
        method: "POST",
        body: JSON.stringify({ kind, value: value.trim(), source, source_detail: note }),
      });
      setValue("");
      toast.success("candidate added");
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function decide(cid: number, action: "approve" | "reject", exclude = false) {
    try {
      await api(`/projects/${pid}/candidates/${cid}/${action}`, {
        method: "POST",
        body: JSON.stringify({
          note: note || undefined,
          exclude,
          reason: exclude ? note || "operator rejection" : undefined,
        }),
      });
      toast.success(`${action}d candidate`);
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <Panel title="Add discovery candidate">
        <div className="grid grid-cols-1 gap-2 md:grid-cols-4">
          <Field label="Kind">
            <NativeSelect value={kind} onChange={(e) => setKind(e.target.value)}>
              <NativeSelectOption value="domain">domain</NativeSelectOption>
              <NativeSelectOption value="url">url</NativeSelectOption>
              <NativeSelectOption value="ip">ip</NativeSelectOption>
              <NativeSelectOption value="cidr">cidr</NativeSelectOption>
            </NativeSelect>
          </Field>
          <Field label="Value">
            <Input value={value} onChange={(e) => setValue(e.target.value)} placeholder="api.example.com" />
          </Field>
          <Field label="Source">
            <Input value={source} onChange={(e) => setSource(e.target.value)} />
          </Field>
          <div className="flex items-end">
            <Button size="sm" onClick={add}>
              Add candidate
            </Button>
          </div>
        </div>
        <Field label="Note / source detail (used for approve/reject notes too)">
          <Input value={note} onChange={(e) => setNote(e.target.value)} />
        </Field>
        <p className="text-muted-foreground text-xs">
          Candidates stay outside scope until approved. Deny rules always win; rejecting can optionally add a deny rule.
        </p>
      </Panel>
      <Panel title={`Candidates (${cands.length})`}>
        {cands.length === 0 ? (
          <p className="text-muted-foreground text-xs">No candidates yet.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Kind</th>
                  <th className="p-1">Value</th>
                  <th className="p-1">Source</th>
                  <th className="p-1">Status</th>
                  <th className="p-1">Actions</th>
                </tr>
              </thead>
              <tbody>
                {cands.map((c) => (
                  <tr key={c.id} className="border-b">
                    <td className="p-1">{c.kind}</td>
                    <td className="p-1 font-mono">{c.value}</td>
                    <td className="p-1">{c.source}</td>
                    <td className="p-1">
                      <Badge
                        variant={
                          c.status === "approved" ? "default" : c.status === "rejected" ? "destructive" : "outline"
                        }
                      >
                        {c.status}
                      </Badge>
                    </td>
                    <td className="flex flex-wrap gap-1 p-1">
                      {c.status === "pending" && (
                        <>
                          <Button size="sm" variant="outline" onClick={() => decide(c.id, "approve")}>
                            Approve
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => decide(c.id, "reject")}>
                            Reject
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => decide(c.id, "reject", true)}>
                            Reject + deny rule
                          </Button>
                        </>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- OOB tab (endpoints / probes / interactions) ----------

function OOBTab({ pid }: { pid: number }) {
  const [eps, setEps] = React.useState<Json[]>([]);
  const [probes, setProbes] = React.useState<Json[]>([]);
  const [interactions, setInteractions] = React.useState<Json[]>([]);
  const [nodes, setNodes] = React.useState<Json[]>([]);
  const [epName, setEpName] = React.useState("");
  const [epSub, setEpSub] = React.useState("");
  const [epNode, setEpNode] = React.useState("");
  const [epMsg, setEpMsg] = React.useState("");
  const [probeLabel, setProbeLabel] = React.useState("");
  const [probeClass, setProbeClass] = React.useState("http");
  const [probeTarget, setProbeTarget] = React.useState("");
  const [probeParam, setProbeParam] = React.useState("");
  const [probeEndpoint, setProbeEndpoint] = React.useState("");
  const [probeTTL, setProbeTTL] = React.useState("604800");
  const [lastProbe, setLastProbe] = React.useState<Json | null>(null);
  const [detail, setDetail] = React.useState<Json | null>(null);
  const [filterKind, setFilterKind] = React.useState("");
  const [filterProto, setFilterProto] = React.useState("");
  const [filterProbe, setFilterProbe] = React.useState("");
  const [purgeDays, setPurgeDays] = React.useState("7");
  const [oobDefaults, setOobDefaults] = React.useState<Json>({ provider: "interactsh" });

  const loadAll = React.useCallback(async () => {
    const [e, p, i, n, s] = await Promise.all([
      api<Json>(`/projects/${pid}/oob/endpoints`),
      api<Json>(`/projects/${pid}/oob/probes`),
      api<Json>(`/projects/${pid}/oob/interactions?limit=100`),
      api<Json>(`/oob/nodes`),
      api<Json>(`/oob/settings`),
    ]);
    setEps(e.endpoints ?? []);
    setProbes(p.probes ?? []);
    setOobDefaults((cur) => ({ ...cur, ...s }));
    setInteractions(i.interactions ?? []);
    setNodes(n.nodes ?? []);
    setProbeEndpoint((cur) => cur || String((e.endpoints ?? [])[0]?.id ?? ""));
  }, [pid]);

  const loadInteractions = React.useCallback(async () => {
    const q = new URLSearchParams({ limit: "100" });
    if (filterKind) q.set("kind", filterKind);
    if (filterProto) q.set("protocol", filterProto);
    if (filterProbe) q.set("probe_id", filterProbe);
    const i = await api<Json>(`/projects/${pid}/oob/interactions?${q.toString()}`);
    setInteractions(i.interactions ?? []);
  }, [pid, filterKind, filterProto, filterProbe]);

  React.useEffect(() => {
    loadAll().catch((e) => toast.error(errText(e)));
  }, [loadAll]);

  React.useEffect(() => {
    const timer = setInterval(() => {
      loadInteractions().catch(() => undefined);
    }, 3000);
    return () => clearInterval(timer);
  }, [loadInteractions]);

  async function createEndpoint() {
    try {
      const body: Json = { name: epName || undefined, subdomain: epSub || undefined };
      if (epNode) body.node_id = Number(epNode);
      const res = await api<Json>(`/projects/${pid}/oob/endpoints`, { method: "POST", body: JSON.stringify(body) });
      setEpName("");
      setEpSub("");
      setEpMsg(`endpoint domain: ${res.domain}`);
      toast.success(`endpoint created: ${res.domain}`);
      await loadAll();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function setEndpointStatus(eid: number, status: string) {
    try {
      await api(`/projects/${pid}/oob/endpoints/${eid}`, { method: "PATCH", body: JSON.stringify({ status }) });
      await loadAll();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteEndpoint(eid: number) {
    try {
      await api(`/projects/${pid}/oob/endpoints/${eid}`, { method: "DELETE" });
      await loadAll();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function createProbe() {
    try {
      const body: Json = {
        endpoint_id: Number(probeEndpoint) || 0,
        label: probeLabel || "probe",
        payload_class: probeClass,
        target: probeTarget,
        param: probeParam,
        ttl_seconds: Number(probeTTL) || 604800,
      };
      const res = await api<Json>(`/projects/${pid}/oob/probes`, { method: "POST", body: JSON.stringify(body) });
      setLastProbe(res);
      setProbeLabel("");
      toast.success("probe allocated");
      await loadAll();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function closeProbe(probeId: string) {
    try {
      const r = await api<Json>(`/projects/${pid}/oob/probes/${probeId}/close`, { method: "POST", body: "{}" });
      toast.success(`probe closed; terminated sessions: ${r.terminated_sessions ?? 0}`);
      await loadAll();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function viewInteraction(iid: number) {
    try {
      const r = await api<Json>(`/projects/${pid}/oob/interactions/${iid}?include_body=1`);
      setDetail(r);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteInteraction(row: Json) {
    try {
      await api(`/projects/${pid}/oob/interactions/${row.id}`, { method: "DELETE" });
      toast.success("interaction deleted");
      if (detail && detail.interaction?.id === row.id) setDetail(null);
      await loadInteractions();
    } catch (e) {
      const msg = errText(e);
      if (msg.toLowerCase().includes("pinned")) {
        if (typeof window !== "undefined" && window.confirm(`${msg}\n\nUnbind from findings and delete?`)) {
          try {
            await api(`/projects/${pid}/oob/interactions/${row.id}?unbind=1&confirm=1`, { method: "DELETE" });
            toast.success("interaction unbound and deleted");
            if (detail && detail.interaction?.id === row.id) setDetail(null);
            await loadInteractions();
          } catch (e2) {
            toast.error(errText(e2));
          }
        }
      } else {
        toast.error(msg);
      }
    }
  }

  async function purge(body: Json) {
    try {
      const r = await api<Json>(`/projects/${pid}/oob/interactions/purge`, {
        method: "POST",
        body: JSON.stringify({ ...body, confirm: true }),
      });
      toast.success(`deleted ${r.deleted}, pinned skipped ${r.pinned_skipped}, blobs ${r.blobs_deleted}`);
      await loadInteractions();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("copied");
    } catch {
      toast.error("clipboard unavailable");
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="rounded-md border bg-muted/30 p-2 text-xs text-muted-foreground">
        Default OOB testing provider:{" "}
        <b>{String(oobDefaults.provider) === "node" ? "self-hosted OOB node" : "Interactsh"}</b> (System → OOB).{" "}
        {String(oobDefaults.provider) === "node"
          ? "The endpoint/probe system below is the default OOB path."
          : "The endpoint/probe system below is for self-hosted artex-oob nodes and reverse shells."}
      </p>
      <Panel title={`Endpoints (${eps.length})`}>
        <div className="grid grid-cols-1 gap-2 md:grid-cols-4">
          <Field label="Name (optional)">
            <Input value={epName} onChange={(e) => setEpName(e.target.value)} />
          </Field>
          <Field label="Subdomain (optional, default project slug)">
            <Input value={epSub} onChange={(e) => setEpSub(e.target.value)} />
          </Field>
          <Field label="Node (optional, default node)">
            <NativeSelect value={epNode} onChange={(e) => setEpNode(e.target.value)}>
              <NativeSelectOption value="">(default)</NativeSelectOption>
              {nodes
                .filter((n) => n.kind === "artex_node")
                .map((n) => (
                  <NativeSelectOption key={n.id} value={String(n.id)}>
                    {n.name} ({n.base_domain})
                  </NativeSelectOption>
                ))}
            </NativeSelect>
          </Field>
          <div className="flex items-end">
            <Button size="sm" onClick={createEndpoint}>
              Create endpoint
            </Button>
          </div>
        </div>
        {epMsg && <p className="font-mono text-xs">{epMsg}</p>}
        {eps.length === 0 ? (
          <p className="text-muted-foreground text-xs">No endpoints. Register an OOB node in System → OOB first.</p>
        ) : (
          <table className="w-full text-start text-xs">
            <thead>
              <tr className="border-b text-muted-foreground">
                <th className="p-1">Name</th>
                <th className="p-1">Domain</th>
                <th className="p-1">Status</th>
                <th className="p-1">Node</th>
                <th className="p-1">Actions</th>
              </tr>
            </thead>
            <tbody>
              {eps.map((ep) => (
                <tr key={ep.id} className="border-b">
                  <td className="p-1">{ep.name}</td>
                  <td className="p-1 font-mono">
                    <button type="button" className="underline" onClick={() => copy(ep.domain)}>
                      {ep.domain}
                    </button>
                  </td>
                  <td className="p-1">
                    <Badge variant={ep.status === "active" ? "default" : "outline"}>{ep.status}</Badge>
                  </td>
                  <td className="p-1">{ep.node_name || ep.node_id}</td>
                  <td className="flex gap-1 p-1">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setEndpointStatus(ep.id, ep.status === "active" ? "disabled" : "active")}
                    >
                      {ep.status === "active" ? "Disable" : "Enable"}
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => deleteEndpoint(ep.id)}>
                      Delete
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Panel>

      <Panel title={`Probes (${probes.length})`}>
        <div className="grid grid-cols-1 gap-2 md:grid-cols-7">
          <Field label="Endpoint">
            <NativeSelect value={probeEndpoint} onChange={(e) => setProbeEndpoint(e.target.value)}>
              {eps.map((ep) => (
                <NativeSelectOption key={ep.id} value={String(ep.id)}>
                  {ep.name} ({ep.domain})
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field label="Label">
            <Input value={probeLabel} onChange={(e) => setProbeLabel(e.target.value)} placeholder="ssrf-login" />
          </Field>
          <Field label="Payload class">
            <Input
              value={probeClass}
              onChange={(e) => setProbeClass(e.target.value)}
              placeholder="http / dns / smtp / reverse_shell"
            />
          </Field>
          <Field label="Target">
            <Input value={probeTarget} onChange={(e) => setProbeTarget(e.target.value)} />
          </Field>
          <Field label="Param">
            <Input value={probeParam} onChange={(e) => setProbeParam(e.target.value)} />
          </Field>
          <Field label="TTL seconds">
            <Input value={probeTTL} onChange={(e) => setProbeTTL(e.target.value)} />
          </Field>
          <div className="flex items-end">
            <Button size="sm" onClick={createProbe}>
              Allocate probe
            </Button>
          </div>
        </div>
        {lastProbe && (
          <div className="rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
            <div>
              Raw token (shown once): <code className="font-mono">{String(lastProbe.token)}</code>{" "}
              <Button size="sm" variant="outline" onClick={() => copy(String(lastProbe.token))}>
                Copy
              </Button>
            </div>
            <div>
              Callback domain: <code className="font-mono">{String(lastProbe.callback_domain)}</code>{" "}
              <Button size="sm" variant="outline" onClick={() => copy(String(lastProbe.callback_domain))}>
                Copy
              </Button>
            </div>
          </div>
        )}
        {probes.length === 0 ? (
          <p className="text-muted-foreground text-xs">No probes yet.</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">ID</th>
                  <th className="p-1">Label</th>
                  <th className="p-1">Class</th>
                  <th className="p-1">Callback domain</th>
                  <th className="p-1">Status</th>
                  <th className="p-1">Expires</th>
                  <th className="p-1">Actions</th>
                </tr>
              </thead>
              <tbody>
                {probes.map((p) => (
                  <tr key={p.id} className="border-b">
                    <td className="p-1 font-mono" title={p.id}>
                      {shortId(p.id)}
                    </td>
                    <td className="p-1">{p.label}</td>
                    <td className="p-1">{p.payload_class}</td>
                    <td className="p-1 font-mono">
                      <button type="button" className="underline" onClick={() => copy(p.callback_domain)}>
                        {p.callback_domain}
                      </button>
                    </td>
                    <td className="p-1">
                      <Badge variant={p.status === "active" ? "default" : "outline"}>{p.status}</Badge>
                    </td>
                    <td className="p-1">{fmtTime(p.expires_at)}</td>
                    <td className="flex gap-1 p-1">
                      <Button size="sm" variant="outline" onClick={() => copy(p.callback_domain)}>
                        Copy
                      </Button>
                      {p.status === "active" && (
                        <Button size="sm" variant="outline" onClick={() => closeProbe(p.id)}>
                          Close
                        </Button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel
        title={`Interactions (${interactions.length})`}
        right={
          <div className="flex flex-wrap items-center gap-1">
            <Input
              className="h-7 w-28 text-xs"
              placeholder="probe id"
              value={filterProbe}
              onChange={(e) => setFilterProbe(e.target.value)}
            />
            <Input
              className="h-7 w-24 text-xs"
              placeholder="kind"
              value={filterKind}
              onChange={(e) => setFilterKind(e.target.value)}
            />
            <Input
              className="h-7 w-24 text-xs"
              placeholder="protocol"
              value={filterProto}
              onChange={(e) => setFilterProto(e.target.value)}
            />
            <Button
              size="sm"
              variant="outline"
              onClick={() => loadInteractions().catch((e) => toast.error(errText(e)))}
            >
              Refresh
            </Button>
          </div>
        }
      >
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span className="text-muted-foreground">Purge:</span>
          <Button size="sm" variant="outline" onClick={() => purge({ expired_only: true })}>
            Expired only
          </Button>
          <Input className="h-7 w-16" value={purgeDays} onChange={(e) => setPurgeDays(e.target.value)} />
          <Button size="sm" variant="outline" onClick={() => purge({ older_than_days: Number(purgeDays) || 7 })}>
            Older than days
          </Button>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              if (typeof window !== "undefined" && window.confirm("Purge ALL unpinned interactions in this project?")) {
                purge({ all: true });
              }
            }}
          >
            All unpinned
          </Button>
          <span className="text-muted-foreground">Pinned (finding-bound) evidence is never purged.</span>
        </div>
        {interactions.length === 0 ? (
          <p className="text-muted-foreground text-xs">No interactions observed yet (polling every 3s).</p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">ID</th>
                  <th className="p-1">Observed</th>
                  <th className="p-1">Kind</th>
                  <th className="p-1">Proto</th>
                  <th className="p-1">Probe</th>
                  <th className="p-1">Attribution</th>
                  <th className="p-1">Remote</th>
                  <th className="p-1">Summary</th>
                  <th className="p-1">Actions</th>
                </tr>
              </thead>
              <tbody>
                {interactions.map((x) => (
                  <tr key={x.id} className="border-b align-top">
                    <td className="p-1 font-mono">{x.id}</td>
                    <td className="p-1">{fmtTime(x.observed_at)}</td>
                    <td className="p-1">
                      {x.interaction_kind} {x.pinned && <Badge variant="default">pinned</Badge>}
                    </td>
                    <td className="p-1">{x.protocol}</td>
                    <td className="p-1">{x.probe_label || shortId(x.probe_id)}</td>
                    <td className="p-1">{x.attribution}</td>
                    <td className="p-1 font-mono">{x.remote_addr}</td>
                    <td className="max-w-[18rem] p-1 break-words">{x.summary}</td>
                    <td className="flex gap-1 p-1">
                      <Button size="sm" variant="outline" onClick={() => viewInteraction(x.id)}>
                        View
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => deleteInteraction(x)}>
                        Delete
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {detail && (
          <div className="flex flex-col gap-2 rounded-md border p-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium">Interaction #{detail.interaction?.id}</span>
              <Button size="sm" variant="outline" onClick={() => setDetail(null)}>
                Close detail
              </Button>
            </div>
            <Pre>{JSON.stringify(detail.interaction, null, 2)}</Pre>
            {typeof detail.body_text === "string" && (
              <>
                <div className="text-xs font-medium">Raw body {detail.body_truncated ? "(truncated)" : ""}</div>
                <Pre>{detail.body_text}</Pre>
              </>
            )}
            {typeof detail.transcript_text === "string" && (
              <>
                <div className="text-xs font-medium">Transcript {detail.transcript_truncated ? "(truncated)" : ""}</div>
                <Pre>{detail.transcript_text}</Pre>
              </>
            )}
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- Sessions tab ----------

function SessionsTab({
  pid,
  tasks,
  onAttach,
}: {
  pid: number;
  tasks: Json[];
  onAttach: (wsUrl: string, title: string) => void;
}) {
  const [sessions, setSessions] = React.useState<Json[]>([]);
  const [quarantine, setQuarantine] = React.useState<Json[]>([]);
  const [probes, setProbes] = React.useState<Json[]>([]);
  const [endpoints, setEndpoints] = React.useState<Json[]>([]);
  const [nodes, setNodes] = React.useState<Json[]>([]);
  const [detail, setDetail] = React.useState<Json | null>(null);
  const [taskFilter, setTaskFilter] = React.useState("");
  const [reason, setReason] = React.useState("operator console");
  const [confirm, setConfirm] = React.useState(false);
  const [force, setForce] = React.useState(false);
  const [claimId, setClaimId] = React.useState<string | null>(null);
  const [claimProbe, setClaimProbe] = React.useState("");
  const [claimNote, setClaimNote] = React.useState("");
  const [claimConfirm, setClaimConfirm] = React.useState(false);

  const load = React.useCallback(async () => {
    const [s, q, p, e, n] = await Promise.all([
      api<Json>(`/projects/${pid}/oob/sessions?limit=100`),
      api<Json>(`/oob/quarantine`),
      api<Json>(`/projects/${pid}/oob/probes`),
      api<Json>(`/projects/${pid}/oob/endpoints`),
      api<Json>(`/oob/nodes`),
    ]);
    setSessions(s.sessions ?? []);
    setQuarantine(q.sessions ?? []);
    setProbes(p.probes ?? []);
    setEndpoints(e.endpoints ?? []);
    setNodes(n.nodes ?? []);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
    const timer = setInterval(() => {
      load().catch(() => undefined);
    }, 3000);
    return () => clearInterval(timer);
  }, [load]);

  async function view(sid: string) {
    try {
      const r = await api<Json>(`/projects/${pid}/oob/sessions/${sid}?include_transcript=1`);
      setDetail(r);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function attach(sid: string) {
    if (!confirm) {
      toast.error("tick the explicit attach confirmation first");
      return;
    }
    try {
      const r = await api<Json>(`/projects/${pid}/oob/sessions/${sid}/attach`, {
        method: "POST",
        body: JSON.stringify({ confirm: true, reason: reason || "operator console", force }),
      });
      onAttach(String(r.ws_url), `session ${shortId(sid)}`);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function terminate(sid: string) {
    try {
      await api(`/projects/${pid}/oob/sessions/${sid}/terminate`, {
        method: "POST",
        body: JSON.stringify({ reason: "operator terminated from projects UI" }),
      });
      toast.success("terminate requested");
      await load();
      if (detail && detail.session?.id === sid) await view(sid);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function del(sid: string) {
    try {
      await api(`/projects/${pid}/oob/sessions/${sid}`, { method: "DELETE" });
      toast.success("session deleted");
      if (detail && detail.session?.id === sid) setDetail(null);
      await load();
    } catch (e) {
      const msg = errText(e);
      if (msg.toLowerCase().includes("pinned")) {
        if (typeof window !== "undefined" && window.confirm(`${msg}\n\nUnbind from findings and delete?`)) {
          try {
            await api(`/projects/${pid}/oob/sessions/${sid}?unbind=1&confirm=1`, { method: "DELETE" });
            toast.success("session unbound and deleted");
            if (detail && detail.session?.id === sid) setDetail(null);
            await load();
          } catch (e2) {
            toast.error(errText(e2));
          }
        }
      } else {
        toast.error(msg);
      }
    }
  }

  async function claim(sid: string) {
    if (!claimConfirm) {
      toast.error("tick confirm before claiming");
      return;
    }
    try {
      await api<Json>(`/projects/${pid}/oob/quarantine/${sid}/claim`, {
        method: "POST",
        body: JSON.stringify({ probe_id: claimProbe.trim(), note: claimNote.trim(), confirm: true }),
      });
      toast.success("quarantine session claimed into project");
      setClaimId(null);
      setClaimProbe("");
      setClaimNote("");
      setClaimConfirm(false);
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteQuarantine(sid: string) {
    try {
      await api(`/oob/quarantine/${sid}`, { method: "DELETE" });
      toast.success("quarantine session deleted");
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  const taskLabel = React.useMemo(() => {
    const m = new Map<number, string>();
    for (const t of tasks) {
      const id = Number(t.id);
      const label = String(t.name ?? "").trim() || String(t.description ?? "").trim() || "";
      m.set(id, label ? `#${id} ${label}` : `#${id}`);
    }
    return m;
  }, [tasks]);

  const visibleSessions = React.useMemo(
    () => (taskFilter === "" ? sessions : sessions.filter((s) => String(s.task_id ?? "") === taskFilter)),
    [sessions, taskFilter],
  );

  const nodeById = React.useMemo(() => {
    const m = new Map<number, Json>();
    for (const n of nodes) m.set(Number(n.id), n);
    return m;
  }, [nodes]);
  const endpointById = React.useMemo(() => {
    const m = new Map<number, Json>();
    for (const e of endpoints) m.set(Number(e.id), e);
    return m;
  }, [endpoints]);
  const reverseProbes = React.useMemo(
    () => probes.filter((p) => p.payload_class === "reverse_shell" && p.status === "active"),
    [probes],
  );
  const probeCallbackHost = React.useCallback(
    (p: Json): string => {
      const ep = endpointById.get(Number(p.endpoint_id));
      const node = ep ? nodeById.get(Number(ep.node_id)) : undefined;
      const caps = node?.capabilities as Json | undefined;
      return String(caps?.public_host ?? node?.base_domain ?? ep?.domain ?? "");
    },
    [endpointById, nodeById],
  );

  return (
    <div className="flex flex-col gap-3">
      <Panel title={`Provisioned reverse-shell endpoints (${reverseProbes.length})`}>
        {reverseProbes.length === 0 ? (
          <p className="text-muted-foreground text-xs">
            No task-owned reverse-shell endpoint in this project. Open a task&apos;s <b>Reverse shells</b> tab and
            provision one; it will appear here with its callback address.
          </p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Task</th>
                  <th className="p-1">Callback</th>
                  <th className="p-1">Sentinel</th>
                  <th className="p-1">Sessions</th>
                  <th className="p-1">Status</th>
                  <th className="p-1">Last interaction</th>
                </tr>
              </thead>
              <tbody>
                {reverseProbes.map((p) => {
                  const token = String(p.callback_domain ?? "").split(".")[0];
                  const sentinel = token ? `OOB1:${token}` : "";
                  const host = probeCallbackHost(p);
                  const ports = ((p.callback_services ?? []) as Json[]).filter(
                    (svc) => svc.interactive && svc.transport === "tcp",
                  );
                  const callbacks = ports.map((svc) => `${host}:${svc.port} (${svc.mode}${svc.tls ? ", tls" : ""})`);
                  const n = sessions.filter((s) => s.probe_id === p.id).length;
                  return (
                    <tr key={String(p.id)} className="border-b align-top">
                      <td className="whitespace-nowrap p-1">
                        {p.task_id ? (taskLabel.get(Number(p.task_id)) ?? `#${p.task_id}`) : "unattributed"}
                      </td>
                      <td className="p-1 font-mono">{callbacks.length ? callbacks.join(", ") : host || "—"}</td>
                      <td className="p-1">
                        <button
                          type="button"
                          className="font-mono underline decoration-dotted"
                          onClick={() => void copyText(sentinel)}
                          title="Copy sentinel"
                        >
                          {sentinel || "—"}
                        </button>
                      </td>
                      <td className="p-1 tabular-nums">{n}</td>
                      <td className="p-1">
                        <Badge variant="outline">{p.status}</Badge>
                      </td>
                      <td className="whitespace-nowrap p-1 text-muted-foreground">
                        {p.last_interaction_at ? fmtTime(String(p.last_interaction_at)) : "—"}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <Panel
        title={`Project shell sessions (${visibleSessions.length}${taskFilter ? ` / ${sessions.length}` : ""})`}
        right={
          <Button size="sm" variant="outline" onClick={() => load().catch((e) => toast.error(errText(e)))}>
            Refresh
          </Button>
        }
      >
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <Field label="Task">
            <NativeSelect value={taskFilter} onChange={(e) => setTaskFilter(e.target.value)} className="h-7 w-64">
              <NativeSelectOption value="">All tasks</NativeSelectOption>
              {tasks.map((t) => (
                <NativeSelectOption key={String(t.id)} value={String(t.id)}>
                  {taskLabel.get(Number(t.id))}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <label className="flex items-center gap-1">
            <input type="checkbox" checked={confirm} onChange={(e) => setConfirm(e.target.checked)} />I confirm
            interactive attach is authorized (RoE / window / scope)
          </label>
          <label className="flex items-center gap-1">
            <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} />
            force takeover
          </label>
          <Input
            className="h-7 w-64 text-xs"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="attach reason"
          />
        </div>
        <p className="text-muted-foreground text-xs">
          Each session is owned by the task whose probe it arrived through. Attach is only allowed in the <b>testing</b>{" "}
          stage with an open window, RoE allowing shells, and the remote IP inside approved allow scope (minus deny).
          Console input is operator-only in this build.
        </p>
        {visibleSessions.length === 0 ? (
          <p className="text-muted-foreground text-xs">
            {taskFilter ? "No shell sessions for this task." : "No shell sessions for this project."}
          </p>
        ) : (
          <div className="overflow-auto">
            <table className="w-full text-start text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">Session</th>
                  <th className="p-1">Task</th>
                  <th className="p-1">State</th>
                  <th className="p-1">Attribution</th>
                  <th className="p-1">Remote</th>
                  <th className="p-1">Port</th>
                  <th className="p-1">Started</th>
                  <th className="p-1">Bytes in/out</th>
                  <th className="p-1">Actions</th>
                </tr>
              </thead>
              <tbody>
                {visibleSessions.map((s) => (
                  <tr key={s.id} className="border-b align-top">
                    <td className="p-1 font-mono" title={s.id}>
                      {shortId(s.id)} {s.pinned && <Badge variant="default">pinned</Badge>}
                    </td>
                    <td className="p-1 whitespace-nowrap">
                      {s.task_id ? (
                        (taskLabel.get(Number(s.task_id)) ?? `#${s.task_id}`)
                      ) : (
                        <span className="text-muted-foreground">unattributed</span>
                      )}
                    </td>
                    <td className="p-1">
                      <Badge variant={s.state === "live" || s.state === "detached" ? "default" : "outline"}>
                        {s.state}
                      </Badge>
                    </td>
                    <td className="p-1">{s.attribution}</td>
                    <td className="p-1 font-mono">{s.remote_addr}</td>
                    <td className="p-1">{s.listener_port}</td>
                    <td className="p-1">{fmtTime(s.started_at)}</td>
                    <td className="p-1">
                      {s.bytes_in}/{s.bytes_out}
                    </td>
                    <td className="flex flex-wrap gap-1 p-1">
                      <Button size="sm" variant="outline" onClick={() => view(s.id)}>
                        View
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!confirm || (s.state !== "live" && s.state !== "detached")}
                        onClick={() => attach(s.id)}
                      >
                        Attach
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={s.state !== "live" && s.state !== "detached"}
                        onClick={() => terminate(s.id)}
                      >
                        Terminate
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={s.state === "live" || s.state === "detached"}
                        onClick={() => del(s.id)}
                      >
                        Delete
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {detail && (
          <div className="flex flex-col gap-2 rounded-md border p-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium">Session {shortId(detail.session?.id)}</span>
              <Button size="sm" variant="outline" onClick={() => setDetail(null)}>
                Close
              </Button>
            </div>
            <Pre>{JSON.stringify(detail.session, null, 2)}</Pre>
            {typeof detail.transcript_text === "string" && (
              <>
                <div className="text-xs font-medium">Transcript {detail.transcript_truncated ? "(truncated)" : ""}</div>
                <Pre>{detail.transcript_text}</Pre>
              </>
            )}
          </div>
        )}
      </Panel>

      <Panel title={`Quarantine (unattributed/out-of-project sessions) — ${quarantine.length}`}>
        {quarantine.length === 0 ? (
          <p className="text-muted-foreground text-xs">No quarantined sessions.</p>
        ) : (
          <div className="flex flex-col gap-2">
            {quarantine.map((q) => (
              <div key={q.id} className="rounded-md border p-2 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono" title={q.id}>
                    {shortId(q.id)}
                  </span>
                  <Badge variant="outline">{q.state}</Badge>
                  <span>attribution: {q.attribution || "(none)"}</span>
                  <span className="font-mono">remote: {q.remote_addr || "-"}</span>
                  <span>port: {q.listener_port}</span>
                  <span>started: {fmtTime(q.started_at)}</span>
                  <span className="ms-auto flex gap-1">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setClaimId(claimId === q.id ? null : q.id);
                        setClaimConfirm(false);
                      }}
                    >
                      Claim into project…
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={q.state === "live" || q.state === "detached"}
                      onClick={() => deleteQuarantine(q.id)}
                    >
                      Delete
                    </Button>
                  </span>
                </div>
                {claimId === q.id && (
                  <div className="mt-2 flex flex-col gap-2 border-t pt-2">
                    <p className="text-muted-foreground">
                      Claiming binds this session to the task that owns a probe in this project. Pick the task/probe
                      that will do the connection back; quarantine sessions are invisible to all projects until claimed.
                    </p>
                    <div className="flex flex-wrap items-end gap-2">
                      <Field label="Task / probe">
                        <NativeSelect
                          value={claimProbe}
                          onChange={(e) => setClaimProbe(e.target.value)}
                          className="h-7 w-80"
                        >
                          <NativeSelectOption value="">Select task / probe…</NativeSelectOption>
                          {probes.map((p) => {
                            const owner = p.task_id ? (taskLabel.get(Number(p.task_id)) ?? `#${p.task_id}`) : "no task";
                            return (
                              <NativeSelectOption key={String(p.id)} value={String(p.id)}>
                                {owner} · {p.label || "probe"} · {p.payload_class || "probe"}
                              </NativeSelectOption>
                            );
                          })}
                        </NativeSelect>
                      </Field>
                      <Field label="Claim note (required)">
                        <Input
                          className="h-7 w-72 text-xs"
                          value={claimNote}
                          onChange={(e) => setClaimNote(e.target.value)}
                        />
                      </Field>
                      <label className="flex items-center gap-1">
                        <input
                          type="checkbox"
                          checked={claimConfirm}
                          onChange={(e) => setClaimConfirm(e.target.checked)}
                        />
                        confirm
                      </label>
                      <Button size="sm" onClick={() => claim(q.id)}>
                        Claim
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </Panel>
    </div>
  );
}

// ---------- Report tab ----------

function ReportTab({ pid }: { pid: number }) {
  const [report, setReport] = React.useState<Json | null>(null);

  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/report`);
    setReport(r);
  }, [pid]);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
  }, [load]);

  async function download(format: string) {
    try {
      const res = await apiFetch(`/projects/${pid}/report?format=${encodeURIComponent(format)}`);
      if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`));
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `project-${pid}-report.${format}`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <Panel
        title="Project report"
        right={
          <div className="flex gap-1">
            <Button size="sm" variant="outline" onClick={() => load().catch((e) => toast.error(errText(e)))}>
              Refresh
            </Button>
            <Button size="sm" variant="outline" onClick={() => download("md")}>
              Markdown
            </Button>
            <Button size="sm" variant="outline" onClick={() => download("csv")}>
              CSV
            </Button>
            <Button size="sm" variant="outline" onClick={() => download("json")}>
              JSON
            </Button>
          </div>
        }
      >
        {!report ? (
          <p className="text-muted-foreground text-xs">Loading report…</p>
        ) : (
          <Pre>{JSON.stringify(report, null, 2)}</Pre>
        )}
      </Panel>
    </div>
  );
}

// ---------- Audit tab ----------

function AuditTab({ pid }: { pid: number }) {
  const [rows, setRows] = React.useState<Json[]>([]);
  const load = React.useCallback(async () => {
    const r = await api<Json>(`/projects/${pid}/audit?limit=200`);
    setRows(r.audit ?? []);
  }, [pid]);
  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
    const timer = setInterval(() => {
      load().catch(() => undefined);
    }, 5000);
    return () => clearInterval(timer);
  }, [load]);
  return (
    <Panel
      title={`Audit trail (${rows.length})`}
      right={
        <Button size="sm" variant="outline" onClick={() => load().catch((e) => toast.error(errText(e)))}>
          Refresh
        </Button>
      }
    >
      {rows.length === 0 ? (
        <p className="text-muted-foreground text-xs">No audit rows yet.</p>
      ) : (
        <div className="overflow-auto">
          <table className="w-full text-start text-xs">
            <thead>
              <tr className="border-b text-muted-foreground">
                <th className="p-1">Time</th>
                <th className="p-1">Actor</th>
                <th className="p-1">Action</th>
                <th className="p-1">Target</th>
                <th className="p-1">Detail</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((a) => (
                <tr key={a.id} className="border-b align-top">
                  <td className="p-1">{fmtTime(a.created_at ?? a.occurred_at ?? a.at)}</td>
                  <td className="p-1">{a.actor ?? a.actor_username}</td>
                  <td className="p-1">{a.action}</td>
                  <td className="p-1 font-mono">{a.target}</td>
                  <td className="max-w-[24rem] p-1 break-words font-mono">
                    {typeof a.detail === "string" ? a.detail : JSON.stringify(a.detail)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

// ---------- Main page ----------

export default function ProjectsPage() {
  const companyId = useActiveCompanyID();
  const [companies, setCompanies] = React.useState<Json[]>([]);
  const [projects, setProjects] = React.useState<Json[]>([]);
  const [selectedId, setSelectedId] = React.useState<number | null>(null);
  const [detail, setDetail] = React.useState<Json | null>(null);
  const [tab, setTab] = React.useState("overview");
  const [consoleState, setConsoleState] = React.useState<{ wsUrl: string; title: string } | null>(null);

  const [showCreate, setShowCreate] = React.useState(false);
  const [pName, setPName] = React.useState("");
  const [pSlug, setPSlug] = React.useState("");
  const [pCompany, setPCompany] = React.useState("");
  const [pMode, setPMode] = React.useState("black_box");
  const [pRetention, setPRetention] = React.useState("7");
  const [pAuthRef, setPAuthRef] = React.useState("");
  const [pStart, setPStart] = React.useState("");
  const [pEnd, setPEnd] = React.useState("");
  const [pRoeShells, setPRoeShells] = React.useState("operator_confirm");
  const [newCompany, setNewCompany] = React.useState("");
  const [companyBusy, setCompanyBusy] = React.useState(false);
  const [intakeFiles, setIntakeFiles] = React.useState<File[]>([]);
  const [intakeBusy, setIntakeBusy] = React.useState(false);
  const [intakeProgress, setIntakeProgress] = React.useState({ done: 0, total: 0 });

  async function reloadCompanies() {
    const rows = await api<Json>("/companies");
    setCompanies(Array.isArray(rows) ? rows : []);
  }

  async function createCompany() {
    const name = newCompany.trim();
    if (!name) {
      toast.error("company name is required");
      return;
    }
    setCompanyBusy(true);
    try {
      await api("/companies", { method: "POST", body: JSON.stringify({ name, scope: [] }) });
      setNewCompany("");
      await reloadCompanies();
      toast.success("Company created");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setCompanyBusy(false);
    }
  }

  async function deleteCompany(id: number) {
    if (!window.confirm("Delete this company? Its projects are kept and become ungrouped.")) return;
    setCompanyBusy(true);
    try {
      await api(`/companies/${id}`, { method: "DELETE", body: JSON.stringify({ delete_assets: false }) });
      await reloadCompanies();
      await loadList();
      toast.success("Company deleted");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setCompanyBusy(false);
    }
  }

  const loadList = React.useCallback(async () => {
    const query = companyId ? `?company_id=${companyId}` : "";
    const p = await api<Json>(`/projects${query}`);
    setProjects(p.projects ?? []);
  }, [companyId]);

  React.useEffect(() => {
    api<Json>("/companies")
      .then((rows) => setCompanies(Array.isArray(rows) ? rows : []))
      .catch(() => setCompanies([]));
  }, []);

  React.useEffect(() => {
    setSelectedId(null);
    setDetail(null);
    setPCompany(companyId ? String(companyId) : "");
  }, [companyId]);

  const loadDetail = React.useCallback(async (id: number) => {
    const d = await api<Json>(`/projects/${id}`);
    setDetail(d);
  }, []);

  React.useEffect(() => {
    loadList().catch((e) => toast.error(errText(e)));
  }, [loadList]);

  React.useEffect(() => {
    if (selectedId == null) {
      setDetail(null);
      return;
    }
    loadDetail(selectedId).catch((e) => toast.error(errText(e)));
  }, [selectedId, loadDetail]);

  async function refreshSelected() {
    await loadList();
    if (selectedId != null) await loadDetail(selectedId);
  }

  async function uploadIntake(projectID: number) {
    if (intakeFiles.length === 0) return;
    const usable = intakeFiles.filter((f) => {
      const rel = (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name;
      return !rel.split("/").some((p) => p.startsWith(".") || p === "__MACOSX");
    });
    if (usable.length === 0) {
      toast.error("the selected folder has no usable files");
      return;
    }
    const total = usable.reduce((n, f) => n + f.size, 0);
    setIntakeBusy(true);
    setIntakeProgress({ done: 0, total: usable.length });
    let runID = 0;
    try {
      const begin = await api<Json>(`/projects/${projectID}/intake`, {
        method: "POST",
        body: JSON.stringify({ file_count: usable.length, total_bytes: total }),
      });
      runID = Number(begin.run?.id);
      if (!runID) throw new Error("intake run was not created");
      for (const file of usable) {
        const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name;
        const res = await apiFetch(`/projects/${projectID}/intake/${runID}/files?path=${encodeURIComponent(rel)}`, {
          method: "PUT",
          headers: { "Content-Type": file.type || "application/octet-stream" },
          body: file,
        });
        if (!res.ok) throw new Error(await errorMessage(res, `HTTP ${res.status}`));
        setIntakeProgress((p) => ({ ...p, done: p.done + 1 }));
      }
      await api(`/projects/${projectID}/intake/${runID}/complete`, { method: "POST" });
      toast.success("Intake folder uploaded; the task is paused until you resume it");
    } catch (e) {
      if (runID) {
        // Leave no half-uploaded run blocking the next attempt.
        await api(`/projects/${projectID}/intake/${runID}/cancel`, { method: "POST" }).catch(() => undefined);
      }
      throw e;
    } finally {
      setIntakeBusy(false);
    }
  }

  async function createProject() {
    if (!pName.trim()) {
      toast.error("project name is required");
      return;
    }
    const body: Json = {
      name: pName.trim(),
      engagement_mode: pMode,
      retention_days: Number(pRetention) || 7,
      authorization_ref: pAuthRef,
      roe: { interactive_shells: pRoeShells },
    };
    if (pSlug.trim()) body.slug = pSlug.trim();
    if (pCompany) body.company_id = Number(pCompany);
    if (pStart) body.window_start = new Date(pStart).toISOString();
    if (pEnd) body.window_end = new Date(pEnd).toISOString();
    try {
      const created = await api<Json>("/projects", { method: "POST", body: JSON.stringify(body) });
      const hadIntake = intakeFiles.length > 0;
      if (hadIntake) {
        try {
          await uploadIntake(created.id);
        } catch (e) {
          toast.error(`project created, but intake upload failed: ${errText(e)}`);
        }
      }
      toast.success(`project created: ${created.name}`);
      setPName("");
      setPSlug("");
      setIntakeFiles([]);
      setShowCreate(false);
      await loadList();
      setSelectedId(created.id);
      setTab(hadIntake ? "intake" : "overview");
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteProject(id: number) {
    try {
      await api(`/projects/${id}`, { method: "DELETE" });
      toast.success("project deleted");
      if (selectedId === id) setSelectedId(null);
      await loadList();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  const project: Json | null = detail?.project ?? null;
  const tabs: Array<[string, string]> = [
    ["overview", "Overview"],
    ["intake", "Intake"],
    ["chat", "Chat"],
    ["engagement", "Engagement & RoE"],
    ["scope", "Scope"],
    ["credentials", "Credentials"],
    ["documentation", "Documentation"],
    ["discovery", "Discovery candidates"],
    ["oob", "OOB endpoints/probes/interactions"],
    ["sessions", "Reverse-shell sessions"],
    ["loot", "Loot"],
    ["report", "Report"],
    ["audit", "Audit"],
  ];

  return (
    <div className="flex flex-1 flex-col gap-3">
      <div>
        <h1 className="text-base font-semibold tracking-tight">Projects</h1>
        <p className="text-muted-foreground text-sm">
          Projects are the isolation boundary. Scope, OOB data, findings and credentials are never shared between
          projects.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-[340px_1fr]">
        <div className="flex flex-col gap-3">
          <Panel title={`Companies (${companies.length})`}>
            <div className="flex flex-col gap-2">
              <p className="text-muted-foreground text-xs">
                Companies group and filter projects. They own no scope, assets or tasks; the project is the isolation
                boundary.
              </p>
              <div className="flex gap-2">
                <Input
                  value={newCompany}
                  onChange={(e) => setNewCompany(e.target.value)}
                  placeholder="New company name"
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void createCompany();
                  }}
                />
                <Button size="sm" onClick={() => void createCompany()} disabled={companyBusy}>
                  Add
                </Button>
              </div>
              <div className="flex flex-col gap-1">
                {companies.length === 0 && <p className="text-muted-foreground text-xs">No companies yet.</p>}
                {companies.map((c) => (
                  <div key={String(c.id)} className="flex items-center justify-between gap-2 rounded border px-2 py-1">
                    <span className="min-w-0 flex-1 truncate text-sm">{String(c.name)}</span>
                    <span className="text-muted-foreground text-xs tabular-nums">
                      {Number(c.project_count ?? 0)} projects
                    </span>
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      disabled={companyBusy}
                      onClick={() => void deleteCompany(Number(c.id))}
                    >
                      Delete
                    </Button>
                  </div>
                ))}
              </div>
            </div>
          </Panel>
          <Panel
            title={`Projects (${projects.length})`}
            right={
              <Button size="sm" variant="outline" onClick={() => setShowCreate((v) => !v)}>
                {showCreate ? "Cancel" : "New project"}
              </Button>
            }
          >
            {showCreate && (
              <div className="flex flex-col gap-2 rounded-md border p-2">
                <div className="grid grid-cols-2 gap-2">
                  <Field label="Name">
                    <Input value={pName} onChange={(e) => setPName(e.target.value)} placeholder="Acme external test" />
                  </Field>
                  <Field label="Slug (OOB subdomain)">
                    <Input value={pSlug} onChange={(e) => setPSlug(e.target.value)} placeholder="acme" />
                  </Field>
                  <Field label="Company (owner / department)">
                    <NativeSelect value={pCompany} onChange={(e) => setPCompany(e.target.value)}>
                      <NativeSelectOption value="">Unassigned</NativeSelectOption>
                      {companies.map((c) => (
                        <NativeSelectOption key={String(c.id)} value={String(c.id)}>
                          {String(c.name)}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </Field>
                  <Field label="Mode">
                    <NativeSelect value={pMode} onChange={(e) => setPMode(e.target.value)}>
                      <NativeSelectOption value="black_box">black_box</NativeSelectOption>
                      <NativeSelectOption value="grey_box">grey_box</NativeSelectOption>
                      <NativeSelectOption value="white_box">white_box</NativeSelectOption>
                    </NativeSelect>
                  </Field>
                  <Field label="Retention days">
                    <Input type="number" value={pRetention} onChange={(e) => setPRetention(e.target.value)} />
                  </Field>
                  <Field label="Authorization ref">
                    <Input value={pAuthRef} onChange={(e) => setPAuthRef(e.target.value)} />
                  </Field>
                  <Field label="Window start">
                    <Input type="datetime-local" value={pStart} onChange={(e) => setPStart(e.target.value)} />
                  </Field>
                  <Field label="Window end">
                    <Input type="datetime-local" value={pEnd} onChange={(e) => setPEnd(e.target.value)} />
                  </Field>
                  <Field label="RoE: interactive_shells">
                    <NativeSelect value={pRoeShells} onChange={(e) => setPRoeShells(e.target.value)}>
                      <NativeSelectOption value="operator_confirm">operator_confirm</NativeSelectOption>
                      <NativeSelectOption value="allowed">allowed</NativeSelectOption>
                      <NativeSelectOption value="denied">denied</NativeSelectOption>
                    </NativeSelect>
                  </Field>
                </div>
                <div className="rounded-md border border-dashed p-2">
                  <Field label="Intake folder (optional)">
                    <input
                      ref={(el) => {
                        // React has no typed webkitdirectory prop.
                        if (el) {
                          el.setAttribute("webkitdirectory", "");
                          el.setAttribute("directory", "");
                        }
                      }}
                      type="file"
                      multiple
                      className="block w-full text-xs file:me-2 file:rounded file:border-0 file:bg-muted file:px-2 file:py-1 file:text-xs"
                      onChange={(e) => setIntakeFiles(Array.from(e.target.files ?? []))}
                    />
                  </Field>
                  <p className="mt-1 text-muted-foreground text-xs">
                    {intakeFiles.length === 0
                      ? "Select a folder of engagement documents. The server extracts text and creates a paused task draft; scope and credentials require operator approval."
                      : `${intakeFiles.length} file(s), ${(intakeFiles.reduce((n, f) => n + f.size, 0) / 1024 / 1024).toFixed(2)} MB. The task will stay paused.`}
                  </p>
                </div>
                <div>
                  <Button size="sm" onClick={createProject} disabled={intakeBusy}>
                    {intakeBusy
                      ? intakeProgress.total > 0
                        ? `Uploading ${intakeProgress.done}/${intakeProgress.total}…`
                        : "Uploading intake…"
                      : "Create project"}
                  </Button>
                </div>
              </div>
            )}
            {projects.length === 0 ? (
              <p className="text-muted-foreground text-xs">
                {companyId ? "No projects for this company." : "No projects yet."}
              </p>
            ) : (
              <div className="flex flex-col gap-1">
                {projects.map((p) => (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => {
                      setSelectedId(p.id);
                      setTab("overview");
                    }}
                    className={`flex items-center gap-2 rounded-[8px] border px-2 py-1.5 text-start text-xs transition-colors ${
                      selectedId === p.id
                        ? "border-[var(--zephyr-ice)]/40 bg-accent"
                        : "border-transparent hover:bg-accent/60"
                    }`}
                  >
                    <span className="flex-1">
                      <span className="font-medium">{p.name}</span>
                      <span className="text-muted-foreground"> · {p.slug}</span>
                      <span className="text-muted-foreground"> · {p.company_name || "Unassigned"}</span>
                    </span>
                    <Badge variant="outline">{p.engagement_stage}</Badge>
                    {p.status !== "active" && <Badge variant="destructive">{p.status}</Badge>}
                  </button>
                ))}
              </div>
            )}
          </Panel>
        </div>

        <div className="flex min-w-0 flex-col gap-3">
          {selectedId == null || !project ? (
            <Card>
              <CardContent className="p-6 text-sm text-muted-foreground">
                Select a project or create one to manage engagement, scope, OOB endpoints/probes, interactions and
                reverse-shell sessions.
              </CardContent>
            </Card>
          ) : (
            <>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-lg font-semibold">{project.name}</h2>
                {project.company_name && <Badge variant="secondary">{project.company_name}</Badge>}
                <Badge>{project.engagement_stage}</Badge>
                <Badge variant="outline">{project.engagement_mode}</Badge>
                <Badge variant="outline">{project.scope_policy}</Badge>
                <span className="font-mono text-xs text-muted-foreground">/{project.slug}</span>
                <span className="text-xs text-muted-foreground">
                  allow {detail?.scope_counts?.allow ?? 0} · deny {detail?.scope_counts?.deny ?? 0}
                </span>
                <span className="ms-auto flex gap-1">
                  <Button size="sm" variant="outline" onClick={() => refreshSelected()}>
                    Refresh
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      if (typeof window !== "undefined" && window.confirm(`Delete project ${project.name}?`)) {
                        deleteProject(project.id);
                      }
                    }}
                  >
                    Delete project
                  </Button>
                </span>
              </div>

              <div className="flex flex-wrap gap-1">
                {tabs.map(([key, label]) => (
                  <Button key={key} size="sm" variant={tab === key ? "default" : "outline"} onClick={() => setTab(key)}>
                    {label}
                  </Button>
                ))}
              </div>

              {tab === "overview" && (
                <div className="flex flex-col gap-3">
                  <Panel title="Engagement summary">
                    <Pre>{JSON.stringify(project, null, 2)}</Pre>
                    <p className="text-muted-foreground text-xs">
                      Window: {fmtTime(project.window_start)} → {fmtTime(project.window_end)} · RoE:{" "}
                      {JSON.stringify(project.roe ?? {})}
                    </p>
                  </Panel>
                  <Panel title={`OOB endpoints (${(detail?.endpoints ?? []).length})`}>
                    {(detail?.endpoints ?? []).length === 0 ? (
                      <p className="text-muted-foreground text-xs">No endpoints.</p>
                    ) : (
                      <ul className="list-disc ps-4 text-xs">
                        {(detail?.endpoints ?? []).map((ep: Json) => (
                          <li key={ep.id}>
                            <span className="font-mono">{ep.domain}</span> ({ep.status}, node{" "}
                            {ep.node_name || ep.node_id})
                          </li>
                        ))}
                      </ul>
                    )}
                  </Panel>
                  <Panel title={`Tasks linked to this project (${(detail?.tasks ?? []).length})`}>
                    {(detail?.tasks ?? []).length === 0 ? (
                      <p className="text-muted-foreground text-xs">No tasks linked.</p>
                    ) : (
                      <Pre>{JSON.stringify(detail?.tasks ?? [], null, 2)}</Pre>
                    )}
                  </Panel>
                </div>
              )}
              {tab === "engagement" && (
                <EngagementTab pid={project.id} onChanged={() => refreshSelected().catch(() => undefined)} />
              )}
              {tab === "intake" && <IntakeTab pid={project.id} onOpenDiscovery={() => setTab("discovery")} />}
              {tab === "chat" && <ProjectChatTab pid={project.id} />}
              {tab === "scope" && <ScopeTab pid={project.id} />}
              {tab === "credentials" && (
                <ProjectCredentialsTab pid={project.id} onChanged={() => refreshSelected().catch(() => undefined)} />
              )}
              {tab === "documentation" && (
                <DocumentationTab
                  pid={project.id}
                  documentation={String(project.documentation ?? "")}
                  onSaved={() => refreshSelected().catch(() => undefined)}
                />
              )}
              {tab === "discovery" && <CandidatesTab pid={project.id} />}
              {tab === "oob" && <OOBTab pid={project.id} />}
              {tab === "sessions" && (
                <SessionsTab
                  pid={project.id}
                  tasks={detail?.tasks ?? []}
                  onAttach={(wsUrl, title) => setConsoleState({ wsUrl, title })}
                />
              )}
              {tab === "loot" && <LootView projectId={project.id} />}
              {tab === "report" && <ReportTab pid={project.id} />}
              {tab === "audit" && <AuditTab pid={project.id} />}
            </>
          )}
        </div>
      </div>

      {consoleState && (
        <OOBConsoleOverlay
          wsUrl={consoleState.wsUrl}
          title={consoleState.title}
          onClose={() => setConsoleState(null)}
        />
      )}
    </div>
  );
}
