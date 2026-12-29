"use client";

import * as React from "react";

import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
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
  if (!v) return "-";
  const d = new Date(v);
  if (Number.isNaN(d.getTime())) return String(v);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-xs">
      <span className="text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

interface ListenerRow {
  port: number;
  transport: string;
  mode: string;
  tls: boolean;
  enabled: boolean;
  interactive: boolean;
  record_input: boolean;
  max_sessions: number;
  idle_timeout_s: number;
  status?: string;
  status_detail?: string;
}

const MODES = ["auto", "http", "https", "dns", "smtp", "smtps", "ldap", "ldaps", "tls", "raw_tcp", "raw_udp"];

function toRows(ls: Json[]): ListenerRow[] {
  return (ls ?? []).map((l) => ({
    port: Number(l.port) || 0,
    transport: String(l.transport ?? "tcp"),
    mode: String(l.mode ?? "auto"),
    tls: Boolean(l.tls),
    enabled: Boolean(l.enabled),
    interactive: Boolean(l.interactive),
    record_input: Boolean(l.record_input),
    max_sessions: Number(l.max_sessions) || 16,
    idle_timeout_s: Number(l.idle_timeout_s) || 900,
    status: l.status,
    status_detail: l.status_detail,
  }));
}

export default function OOBNodesPage() {
  const [nodes, setNodes] = React.useState<Json[]>([]);
  const [listenersMap, setListenersMap] = React.useState<Record<string, Json[]>>({});
  const [counts, setCounts] = React.useState<Json>({});
  const [quarantine, setQuarantine] = React.useState<Json[]>([]);

  const [name, setName] = React.useState("");
  const [kind, setKind] = React.useState("artex_node");
  const [apiUrl, setApiUrl] = React.useState("");
  const [baseDomain, setBaseDomain] = React.useState("");
  const [token, setToken] = React.useState("");
  const [isDefault, setIsDefault] = React.useState(true);

  const [selectedId, setSelectedId] = React.useState<number | null>(null);
  const [rows, setRows] = React.useState<ListenerRow[]>([]);
  const [testResult, setTestResult] = React.useState<Json | null>(null);
  const [termPort, setTermPort] = React.useState("");

  const [defaults, setDefaults] = React.useState<Json>({
    provider: "interactsh",
    node_id: 0,
    shell_mode: "node",
    shell_host: "",
    shell_port: 4444,
    shell_tls: false,
    shell_domain: "",
  });
  const [dnslog, setDnslog] = React.useState<Json>({ enabled: false, server: "", domain: "", token_set: false });
  const [dnslogToken, setDnslogToken] = React.useState<string | undefined>(undefined);
  const [savingDefaults, setSavingDefaults] = React.useState(false);

  React.useEffect(() => {
    api<Json>("/oob/settings")
      .then((d) => setDefaults((cur) => ({ ...cur, ...d })))
      .catch((e) => toast.error(errText(e)));
    api<Json>("/settings/dnslog")
      .then((d) =>
        setDnslog({ enabled: !!d.enabled, server: d.server ?? "", domain: d.domain ?? "", token_set: !!d.token_set }),
      )
      .catch((e) => toast.error(errText(e)));
  }, []);

  async function saveDefaults() {
    setSavingDefaults(true);
    try {
      const d = await api<Json>("/oob/settings", { method: "PUT", body: JSON.stringify(defaults) });
      setDefaults((cur) => ({ ...cur, ...d }));
      toast.success("OOB defaults saved");
    } catch (e) {
      toast.error(errText(e));
    } finally {
      setSavingDefaults(false);
    }
  }

  async function saveDNSLog() {
    try {
      const body: Json = { enabled: !!dnslog.enabled, server: dnslog.server ?? "", domain: dnslog.domain ?? "" };
      if (dnslogToken !== undefined) body.token = dnslogToken;
      const d = await api<Json>("/settings/dnslog", { method: "PUT", body: JSON.stringify(body) });
      setDnslog({ enabled: !!d.enabled, server: d.server ?? "", domain: d.domain ?? "", token_set: !!d.token_set });
      setDnslogToken(undefined);
      toast.success("Interactsh settings saved");
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function testDNSLog() {
    try {
      await api<Json>("/settings/dnslog/test", { method: "POST", body: "{}" });
      toast.success("Interactsh test succeeded");
    } catch (e) {
      toast.error(errText(e));
    }
  }

  const load = React.useCallback(async () => {
    const [n, q] = await Promise.all([api<Json>("/oob/nodes"), api<Json>("/oob/quarantine")]);
    const ns: Json[] = n.nodes ?? [];
    setNodes(ns);
    setListenersMap(n.listeners ?? {});
    setCounts(n.counts ?? {});
    setQuarantine(q.sessions ?? []);
    setSelectedId((cur) => {
      if (cur != null && ns.some((x) => x.id === cur)) return cur;
      return ns.length > 0 ? ns[0].id : null;
    });
  }, []);

  React.useEffect(() => {
    load().catch((e) => toast.error(errText(e)));
    const timer = setInterval(() => {
      load().catch(() => undefined);
    }, 5000);
    return () => clearInterval(timer);
  }, [load]);

  const selected = React.useMemo(() => nodes.find((n) => n.id === selectedId) ?? null, [nodes, selectedId]);

  const loadListeners = React.useCallback(async (id: number | null) => {
    if (id == null) {
      setRows([]);
      return;
    }
    try {
      const r = await api<Json>(`/oob/nodes/${id}/listeners`);
      setRows(toRows(r.listeners ?? []));
    } catch (e) {
      toast.error(errText(e));
    }
  }, []);

  React.useEffect(() => {
    setTestResult(null);
    setRows(toRows(listenersMap[String(selectedId)] ?? []));
    if (selectedId != null) {
      loadListeners(selectedId).catch(() => undefined);
    }
  }, [selectedId, listenersMap, loadListeners]);

  async function createNode() {
    if (!name.trim() || !apiUrl.trim() || !baseDomain.trim()) {
      toast.error("name, api_url and base_domain are required");
      return;
    }
    try {
      const created = await api<Json>("/oob/nodes", {
        method: "POST",
        body: JSON.stringify({
          name: name.trim(),
          kind,
          api_url: apiUrl.trim(),
          base_domain: baseDomain.trim(),
          token: token.trim(),
          is_default: isDefault,
        }),
      });
      toast.success(`node created: ${created.name}`);
      setName("");
      setApiUrl("");
      setBaseDomain("");
      setToken("");
      await load();
      setSelectedId(created.id);
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function testNode(id: number) {
    try {
      const r = await api<Json>(`/oob/nodes/${id}/test`, { method: "POST", body: "{}" });
      setTestResult(r);
      if (r.ok) toast.success("node reachable");
      else toast.error(`node test failed: ${r.error}`);
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function patchNode(id: number, body: Json) {
    try {
      await api(`/oob/nodes/${id}`, { method: "PATCH", body: JSON.stringify(body) });
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteNode(id: number) {
    if (typeof window !== "undefined" && !window.confirm("Delete this OOB node?")) return;
    try {
      await api(`/oob/nodes/${id}`, { method: "DELETE" });
      toast.success("node deleted");
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function terminateNodeSessions(id: number) {
    try {
      const body: Json = { reason: "operator terminated all sessions on node" };
      if (termPort.trim()) body.port = Number(termPort);
      const r = await api<Json>(`/oob/nodes/${id}/terminate`, { method: "POST", body: JSON.stringify(body) });
      toast.success(`terminated ${r.terminated ?? 0} session(s)`);
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  function updateRow(idx: number, patch: Partial<ListenerRow>) {
    setRows((prev) =>
      prev.map((r, i) => {
        if (i !== idx) return r;
        const next = { ...r, ...patch };
        if (next.interactive && next.mode !== "raw_tcp" && next.mode !== "tls") next.mode = "raw_tcp";
        if (next.interactive) next.transport = "tcp";
        return next;
      }),
    );
  }

  function addRow() {
    setRows((prev) => [
      ...prev,
      {
        port: 8080 + prev.length,
        transport: "tcp",
        mode: "auto",
        tls: false,
        enabled: true,
        interactive: false,
        record_input: false,
        max_sessions: 16,
        idle_timeout_s: 900,
      },
    ]);
  }

  async function saveListeners() {
    if (selectedId == null) return;
    const payload = rows
      .filter((r) => r.port > 0)
      .map((r) => ({
        port: Number(r.port),
        transport: r.transport,
        mode: r.mode,
        tls: r.tls,
        enabled: r.enabled,
        interactive: r.interactive,
        record_input: r.record_input,
        max_sessions: Number(r.max_sessions) || 16,
        idle_timeout_s: Number(r.idle_timeout_s) || 900,
      }));
    try {
      const r = await api<Json>(`/oob/nodes/${selectedId}/listeners`, {
        method: "PUT",
        body: JSON.stringify({ listeners: payload }),
      });
      setRows(toRows(r.listeners ?? []));
      toast.success("listeners applied to node");
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function deleteQuarantine(sid: string) {
    try {
      await api(`/oob/quarantine/${sid}`, { method: "DELETE" });
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  async function purgeQuarantine() {
    if (typeof window !== "undefined" && !window.confirm("Purge all closed quarantine sessions?")) return;
    try {
      const r = await api<Json>("/oob/quarantine/purge", { method: "POST", body: JSON.stringify({ confirm: true }) });
      toast.success(`deleted ${r.deleted}, live skipped ${r.live_skipped}`);
      await load();
    } catch (e) {
      toast.error(errText(e));
    }
  }

  return (
    <div className="flex flex-1 flex-col gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight">OOB Nodes</h1>
        <p className="text-muted-foreground text-sm">
          Default OOB testing uses Interactsh. Register a self-hosted artex-oob node when you need project-scoped
          endpoints or reverse shells; node admin tokens are sealed at rest and never returned by the API.
        </p>
      </div>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Default OOB & reverse shell</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <Field label="Default OOB testing provider">
              <NativeSelect
                value={String(defaults.provider ?? "interactsh")}
                onChange={(e) => setDefaults((cur) => ({ ...cur, provider: e.target.value }))}
              >
                <NativeSelectOption value="interactsh">Interactsh (default)</NativeSelectOption>
                <NativeSelectOption value="node">Self-hosted OOB node</NativeSelectOption>
              </NativeSelect>
            </Field>
            <Field label="Reverse-shell endpoint">
              <NativeSelect
                value={String(defaults.shell_mode ?? "node")}
                onChange={(e) => setDefaults((cur) => ({ ...cur, shell_mode: e.target.value }))}
              >
                <NativeSelectOption value="node">Project OOB node listener (auto-attributed)</NativeSelectOption>
                <NativeSelectOption value="custom">Custom host:port</NativeSelectOption>
              </NativeSelect>
            </Field>
          </div>

          {String(defaults.provider ?? "interactsh") === "interactsh" && (
            <div className="flex flex-col gap-2 rounded-md border p-3">
              <div className="text-xs font-medium">Interactsh (OOB callbacks)</div>
              <div className="grid grid-cols-1 gap-2 md:grid-cols-3">
                <Field label="Server URL">
                  <Input
                    value={String(dnslog.server ?? "")}
                    onChange={(e) => setDnslog((cur) => ({ ...cur, server: e.target.value }))}
                    placeholder="https://interactsh.example.com"
                  />
                </Field>
                <Field label="Callback domain">
                  <Input
                    value={String(dnslog.domain ?? "")}
                    onChange={(e) => setDnslog((cur) => ({ ...cur, domain: e.target.value }))}
                    placeholder="callbacks.example.com"
                  />
                </Field>
                <Field label="Token (blank keeps current)">
                  <Input
                    type="password"
                    autoComplete="new-password"
                    value={dnslogToken ?? ""}
                    onChange={(e) => setDnslogToken(e.target.value)}
                    placeholder={dnslog.token_set ? "Configured" : ""}
                  />
                </Field>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <label className="flex items-center gap-1 text-xs">
                  <input
                    type="checkbox"
                    checked={!!dnslog.enabled}
                    onChange={(e) => setDnslog((cur) => ({ ...cur, enabled: e.target.checked }))}
                  />
                  Enable Interactsh
                </label>
                <Button size="sm" onClick={saveDNSLog}>
                  Save Interactsh
                </Button>
                <Button size="sm" variant="outline" onClick={testDNSLog} disabled={!dnslog.enabled}>
                  Test
                </Button>
              </div>
            </div>
          )}

          {String(defaults.shell_mode ?? "node") === "custom" ? (
            <div className="grid grid-cols-1 gap-2 rounded-md border p-3 md:grid-cols-4">
              <Field label="Shell host">
                <Input
                  value={String(defaults.shell_host ?? "")}
                  onChange={(e) => setDefaults((cur) => ({ ...cur, shell_host: e.target.value }))}
                  placeholder="vps.example.com or 203.0.113.10"
                />
              </Field>
              <Field label="Port">
                <Input
                  type="number"
                  value={String(defaults.shell_port ?? 4444)}
                  onChange={(e) => setDefaults((cur) => ({ ...cur, shell_port: Number(e.target.value) || 0 }))}
                />
              </Field>
              <Field label="TLS">
                <span className="flex h-8 items-center gap-1 text-xs">
                  <input
                    type="checkbox"
                    checked={!!defaults.shell_tls}
                    onChange={(e) => setDefaults((cur) => ({ ...cur, shell_tls: e.target.checked }))}
                  />
                  TLS listener
                </span>
              </Field>
              <Field label="SNI / domain (optional)">
                <Input
                  value={String(defaults.shell_domain ?? "")}
                  onChange={(e) => setDefaults((cur) => ({ ...cur, shell_domain: e.target.value }))}
                  placeholder="shell.example.com"
                />
              </Field>
              <p className="text-muted-foreground text-xs md:col-span-4">
                A custom endpoint is used verbatim by the task&apos;s reverse-shell tool. ZephyrRT cannot see sessions
                on a listener it does not host, so there is no automatic attribution or in-panel console.
              </p>
            </div>
          ) : (
            <p className="text-muted-foreground text-xs">
              Uses each project&apos;s OOB node and an enabled interactive TCP/TLS listener; sessions are attributed to
              the task automatically.
            </p>
          )}

          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" onClick={saveDefaults} disabled={savingDefaults}>
              {savingDefaults ? "Saving…" : "Save defaults"}
            </Button>
            <span className="text-xs text-muted-foreground">
              Interactsh carries HTTP/DNS OOB callbacks only. Raw TCP/TLS reverse shells need a node listener or a
              custom endpoint.
            </span>
          </div>
        </CardContent>
      </Card>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-[380px_1fr]">
        <div className="flex flex-col gap-3">
          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Register OOB node</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 text-sm">
              <div className="grid grid-cols-2 gap-2">
                <Field label="Name">
                  <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="local-oob" />
                </Field>
                <Field label="Kind">
                  <NativeSelect value={kind} onChange={(e) => setKind(e.target.value)}>
                    <NativeSelectOption value="artex_node">artex_node</NativeSelectOption>
                    <NativeSelectOption value="interactsh">
                      interactsh (stored only — use the Interactsh defaults above)
                    </NativeSelectOption>
                  </NativeSelect>
                </Field>
                <Field label="Admin API URL">
                  <Input
                    value={apiUrl}
                    onChange={(e) => setApiUrl(e.target.value)}
                    placeholder="http://127.0.0.1:8787"
                  />
                </Field>
                <Field label="Base OOB domain">
                  <Input value={baseDomain} onChange={(e) => setBaseDomain(e.target.value)} placeholder="oob.local" />
                </Field>
                <Field label="Admin bearer token">
                  <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} />
                </Field>
              </div>
              <label className="flex items-center gap-2 text-xs">
                <input type="checkbox" checked={isDefault} onChange={(e) => setIsDefault(e.target.checked)} />
                default node for new projects/endpoints
              </label>
              <div>
                <Button size="sm" onClick={createNode}>
                  Register node
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between py-3">
              <CardTitle className="text-sm">
                Nodes ({nodes.length}) · live sessions {counts.live_sessions ?? 0} · quarantine {counts.quarantine ?? 0}
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 text-sm">
              {nodes.length === 0 ? (
                <p className="text-xs text-muted-foreground">No OOB nodes registered yet.</p>
              ) : (
                nodes.map((n) => (
                  <div
                    key={n.id}
                    className={`rounded-md border p-2 text-xs ${selectedId === n.id ? "border-primary bg-primary/5" : ""}`}
                  >
                    <button
                      type="button"
                      className="flex w-full flex-wrap items-center gap-2 text-start"
                      onClick={() => setSelectedId(n.id)}
                    >
                      <span className="font-medium">{n.name}</span>
                      <Badge variant={n.status === "online" ? "default" : "outline"}>{n.status || "unknown"}</Badge>
                      <Badge variant="outline">{n.kind}</Badge>
                      {n.is_default && <Badge>default</Badge>}
                      <span className="ms-auto font-mono">{n.base_domain}</span>
                    </button>
                    <div className="mt-1 break-all font-mono text-muted-foreground">{n.api_url}</div>
                    <div className="mt-1 text-muted-foreground">
                      last poll: {fmtTime(n.last_poll_at)} · last seen: {fmtTime(n.last_seen_at)}
                    </div>
                    {n.last_error && <div className="mt-1 text-red-600 dark:text-red-400">error: {n.last_error}</div>}
                    <div className="mt-2 flex flex-wrap gap-1">
                      <Button size="sm" variant="outline" onClick={() => testNode(n.id)}>
                        Test
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => patchNode(n.id, { is_default: !n.is_default })}
                      >
                        {n.is_default ? "Unset default" : "Make default"}
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => terminateNodeSessions(n.id)}>
                        Terminate sessions
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => deleteNode(n.id)}>
                        Delete
                      </Button>
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </div>

        <div className="flex min-w-0 flex-col gap-3">
          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">{selected ? `Node: ${selected.name} — listeners` : "Listeners"}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 text-sm">
              {!selected ? (
                <p className="text-xs text-muted-foreground">Select a node.</p>
              ) : selected.kind !== "artex_node" ? (
                <p className="text-xs text-muted-foreground">
                  Interactsh project nodes are stored for reference but not polled in this build. Use the default
                  Interactsh settings above for OOB callbacks, or an artex_node for project endpoints and shell
                  sessions.
                </p>
              ) : (
                <>
                  <div className="flex flex-wrap items-center gap-2 text-xs">
                    <span className="text-muted-foreground">Terminate all sessions on port:</span>
                    <Input
                      className="h-7 w-24"
                      value={termPort}
                      onChange={(e) => setTermPort(e.target.value)}
                      placeholder="any"
                    />
                    <Button size="sm" variant="outline" onClick={() => terminateNodeSessions(selected.id)}>
                      Terminate
                    </Button>
                    {testResult && (
                      <span className="font-mono">
                        test: {testResult.ok ? "ok" : String(testResult.error)}
                        {testResult.health?.version ? ` (v${testResult.health.version})` : ""}
                      </span>
                    )}
                  </div>
                  <div className="overflow-auto">
                    <table className="w-full text-start text-xs">
                      <thead>
                        <tr className="border-b text-muted-foreground">
                          <th className="p-1">Port</th>
                          <th className="p-1">Transport</th>
                          <th className="p-1">Mode</th>
                          <th className="p-1">TLS</th>
                          <th className="p-1">Enabled</th>
                          <th className="p-1">Interactive</th>
                          <th className="p-1">Record input</th>
                          <th className="p-1">Max sessions</th>
                          <th className="p-1">Idle s</th>
                          <th className="p-1">Status</th>
                          <th className="p-1" />
                        </tr>
                      </thead>
                      <tbody>
                        {rows.map((r, idx) => (
                          <tr key={idx} className="border-b">
                            <td className="p-1">
                              <Input
                                className="h-7 w-16"
                                value={String(r.port)}
                                onChange={(e) => updateRow(idx, { port: Number(e.target.value) || 0 })}
                              />
                            </td>
                            <td className="p-1">
                              <NativeSelect
                                className="h-7 w-20"
                                value={r.transport}
                                onChange={(e) => updateRow(idx, { transport: e.target.value })}
                              >
                                <NativeSelectOption value="tcp">tcp</NativeSelectOption>
                                <NativeSelectOption value="udp">udp</NativeSelectOption>
                              </NativeSelect>
                            </td>
                            <td className="p-1">
                              <NativeSelect
                                className="h-7 w-24"
                                value={r.mode}
                                onChange={(e) => updateRow(idx, { mode: e.target.value })}
                              >
                                {MODES.map((m) => (
                                  <NativeSelectOption key={m} value={m}>
                                    {m}
                                  </NativeSelectOption>
                                ))}
                              </NativeSelect>
                            </td>
                            <td className="p-1 text-center">
                              <input
                                type="checkbox"
                                checked={r.tls}
                                onChange={(e) => updateRow(idx, { tls: e.target.checked })}
                              />
                            </td>
                            <td className="p-1 text-center">
                              <input
                                type="checkbox"
                                checked={r.enabled}
                                onChange={(e) => updateRow(idx, { enabled: e.target.checked })}
                              />
                            </td>
                            <td className="p-1 text-center">
                              <input
                                type="checkbox"
                                checked={r.interactive}
                                onChange={(e) => updateRow(idx, { interactive: e.target.checked })}
                              />
                            </td>
                            <td className="p-1 text-center">
                              <input
                                type="checkbox"
                                checked={r.record_input}
                                onChange={(e) => updateRow(idx, { record_input: e.target.checked })}
                              />
                            </td>
                            <td className="p-1">
                              <Input
                                className="h-7 w-14"
                                value={String(r.max_sessions)}
                                onChange={(e) => updateRow(idx, { max_sessions: Number(e.target.value) || 16 })}
                              />
                            </td>
                            <td className="p-1">
                              <Input
                                className="h-7 w-16"
                                value={String(r.idle_timeout_s)}
                                onChange={(e) => updateRow(idx, { idle_timeout_s: Number(e.target.value) || 900 })}
                              />
                            </td>
                            <td className="p-1">
                              {r.status ?? "-"} {r.status_detail ? `(${r.status_detail})` : ""}
                            </td>
                            <td className="p-1">
                              <Button
                                size="sm"
                                variant="outline"
                                onClick={() => setRows((p) => p.filter((_, i) => i !== idx))}
                              >
                                Remove
                              </Button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <p className="text-muted-foreground text-xs">
                    Interactive listeners must be TCP with mode raw_tcp or tls. Toggling interactive forces that
                    constraint. Changes are pushed to the running node immediately and reported statuses are stored.
                  </p>
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="outline" onClick={addRow}>
                      Add listener
                    </Button>
                    <Button size="sm" onClick={saveListeners}>
                      Save & apply listeners
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => selectedId != null && loadListeners(selectedId)}>
                      Reload from panel
                    </Button>
                  </div>
                </>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between py-3">
              <CardTitle className="text-sm">Quarantine ({quarantine.length})</CardTitle>
              <Button size="sm" variant="outline" onClick={purgeQuarantine}>
                Purge closed
              </Button>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 text-sm">
              <p className="text-muted-foreground text-xs">
                Sessions that could not be attributed to a project (missing/invalid token, unknown endpoint, closed
                project, etc.) are quarantined. Claim them into a project from the project&apos;s Reverse-shell sessions
                tab with a valid probe id.
              </p>
              {quarantine.length === 0 ? (
                <p className="text-xs text-muted-foreground">Quarantine is empty.</p>
              ) : (
                <div className="overflow-auto">
                  <table className="w-full text-start text-xs">
                    <thead>
                      <tr className="border-b text-muted-foreground">
                        <th className="p-1">Session</th>
                        <th className="p-1">State</th>
                        <th className="p-1">Attribution</th>
                        <th className="p-1">Remote</th>
                        <th className="p-1">Port</th>
                        <th className="p-1">Node</th>
                        <th className="p-1">Started</th>
                        <th className="p-1">Transcript</th>
                        <th className="p-1">Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {quarantine.map((q) => (
                        <tr key={q.id} className="border-b">
                          <td className="p-1 font-mono" title={q.id}>
                            {String(q.id).slice(0, 8)}
                          </td>
                          <td className="p-1">
                            <Badge variant={q.state === "live" || q.state === "detached" ? "default" : "outline"}>
                              {q.state}
                            </Badge>
                          </td>
                          <td className="p-1">{q.attribution}</td>
                          <td className="p-1 font-mono">{q.remote_addr}</td>
                          <td className="p-1">{q.listener_port}</td>
                          <td className="p-1">{q.node_id}</td>
                          <td className="p-1">{fmtTime(q.started_at)}</td>
                          <td className="p-1">{q.transcript_state}</td>
                          <td className="p-1">
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={q.state === "live" || q.state === "detached"}
                              onClick={() => deleteQuarantine(q.id)}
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
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}
