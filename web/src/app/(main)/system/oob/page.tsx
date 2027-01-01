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
  const [ngrokAuthtoken, setNgrokAuthtoken] = React.useState("");
  const [region, setRegion] = React.useState("");
  const [customDomain, setCustomDomain] = React.useState("");
  const [tcpEnabled, setTcpEnabled] = React.useState(true);
  const [isDefault, setIsDefault] = React.useState(true);
  const [httpPort, setHttpPort] = React.useState(18080);
  const [tcpPort, setTcpPort] = React.useState(14444);
  const [adminPort, setAdminPort] = React.useState(18787);
  const [inspectPort, setInspectPort] = React.useState(14040);

  const [selectedId, setSelectedId] = React.useState<number | null>(null);
  const [rows, setRows] = React.useState<ListenerRow[]>([]);
  const [testResult, setTestResult] = React.useState<Json | null>(null);
  const [termPort, setTermPort] = React.useState("");

  // Default baseDomain for ngrok to match server-side behavior
  React.useEffect(() => {
    if (kind === "ngrok" && baseDomain === "") {
      setBaseDomain("ngrok.local");
    }
  }, [kind, baseDomain]);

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

  // rowsDirtyRef tracks unsaved listener edits so the 5s background poll cannot
  // replace the table with the server's copy while the operator is editing.
  // rowsNodeRef records which node the table currently belongs to.
  const rowsNodeRef = React.useRef<number | null>(null);
  const rowsDirtyRef = React.useRef(false);

  const loadListeners = React.useCallback(async (id: number | null) => {
    if (id == null) {
      setRows([]);
      return;
    }
    try {
      const r = await api<Json>(`/oob/nodes/${id}/listeners`);
      setRows(toRows(r.listeners ?? []));
      rowsDirtyRef.current = false;
    } catch (e) {
      toast.error(errText(e));
    }
  }, []);

  // Re-seed the table only when the selected node changes. Depending on
  // listenersMap here re-ran this on every poll (load() sets a fresh object
  // every 5s) and wiped a listener row the operator had just added, so the add
  // form appeared to vanish.
  React.useEffect(() => {
    setTestResult(null);
    setRows(toRows(listenersMap[String(selectedId)] ?? []));
    rowsNodeRef.current = selectedId;
    rowsDirtyRef.current = false;
    if (selectedId != null) {
      loadListeners(selectedId).catch(() => undefined);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId]);

  // Refresh reported listener statuses from the poll, but never while there are
  // unsaved edits.
  React.useEffect(() => {
    if (rowsDirtyRef.current || rowsNodeRef.current !== selectedId) return;
    setRows(toRows(listenersMap[String(selectedId)] ?? []));
  }, [listenersMap, selectedId]);

  async function createNode() {
    if (!name.trim() || !baseDomain.trim()) {
      toast.error("name and base_domain are required");
      return;
    }
    if (kind === "artex_node" && !apiUrl.trim()) {
      toast.error("api_url is required for artex_node");
      return;
    }
    if (kind === "ngrok") {
      // ngrok authtoken is optional - HTTP works without it
      // reverse shells need a token to unlock public TCP
    }
    try {
      const payload: Json = {
        name: name.trim(),
        kind,
        base_domain: baseDomain.trim(),
        is_default: isDefault,
      };
      if (kind === "artex_node") {
        payload.api_url = apiUrl.trim();
        payload.token = token.trim();
      } else if (kind === "ngrok") {
        payload.api_url = "";
        payload.auth_token = ngrokAuthtoken.trim();
        payload.transport = {
          http_port: httpPort,
          tcp_port: tcpPort,
          admin_port: adminPort,
          inspect_port: inspectPort,
          region: region.trim() || undefined,
          custom_domain: customDomain.trim() || undefined,
          tcp_enabled: tcpEnabled,
        };
      }
      const created = await api<Json>("/oob/nodes", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      toast.success(`node created: ${created.name}`);
      setName("");
      setApiUrl("");
      setBaseDomain("");
      setToken("");
      setNgrokAuthtoken("");
      setRegion("");
      setCustomDomain("");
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
    rowsDirtyRef.current = true;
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
    rowsDirtyRef.current = true;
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
      rowsDirtyRef.current = false;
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
          <CardTitle className="text-sm">Reverse shells</CardTitle>
        </CardHeader>
        <CardContent className="text-sm">
          <p className="text-muted-foreground text-xs">
            Reverse shells always use the project&apos;s OOB node and an enabled interactive TCP/TLS listener; sessions are
            attributed to the task automatically. Configure listeners on the node below. External DNS/HTTP callbacks
            (Interactsh) are configured in{" "}
            <a className="underline" href="/system/interactsh">
              System → Interactsh
            </a>
            .
          </p>
          {selected && selected.kind === "ngrok" && !selected.has_ngrok_auth && (
            <div className="mt-2 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-800 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              ngrok reverse shells need an ngrok login (authtoken) and a TCP tunnel. Add your ngrok authtoken to unlock public TCP.
            </div>
          )}
          {selected && selected.kind === "ngrok" && selected.has_ngrok_auth && (
            <div className="mt-2 text-xs text-muted-foreground">
              Using the ngrok node with public TCP endpoint for reverse shells.
            </div>
          )}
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
                    <NativeSelectOption value="ngrok">ngrok</NativeSelectOption>
                  </NativeSelect>
                </Field>
                {kind === "ngrok" ? (
                  <>
                    <Field label="ngrok authtoken (optional)">
                      <Input
                        type="password"
                        value={ngrokAuthtoken}
                        onChange={(e) => setNgrokAuthtoken(e.target.value)}
                        placeholder="paste ngrok authtoken (stored sealed)"
                      />
                    </Field>
                    <Field label="Region (optional)">
                      <Input
                        value={region}
                        onChange={(e) => setRegion(e.target.value)}
                        placeholder="us, eu, ap, etc."
                      />
                    </Field>
                    <Field label="Custom domain (optional)">
                      <Input
                        value={customDomain}
                        onChange={(e) => setCustomDomain(e.target.value)}
                        placeholder="custom.ngrok.domain"
                      />
                    </Field>
                    <div className="col-span-2 text-xs text-muted-foreground">
                      HTTP works immediately. Reverse shells unlock after adding your ngrok authtoken.
                    </div>
                  </>
                ) : (
                  <>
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
                  </>
                )}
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
                      {n.kind === "ngrok" && n.has_ngrok_auth && <Badge variant="default">ngrok logged in</Badge>}
                      {n.is_default && <Badge>default</Badge>}
                      <span className="ms-auto font-mono">{n.base_domain}</span>
                    </button>
                    <div className="mt-1 break-all font-mono text-muted-foreground">{n.api_url}</div>
                    {n.kind === "ngrok" && n.capabilities && (
                      <div className="mt-1 space-y-1">
                        {(n.capabilities as any).public_url ? (
                          <div className="flex items-center gap-2 text-xs">
                            <span className="text-muted-foreground">public HTTP:</span>
                            <a
                              href={(n.capabilities as any).public_url}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="text-primary hover:underline"
                            >
                              {(n.capabilities as any).public_url}
                            </a>
                          </div>
                        ) : (
                          <div className="text-xs text-muted-foreground">
                            {!n.has_ngrok_auth
                              ? "public HTTP: not unlocked — add your ngrok authtoken"
                              : "public HTTP: not live — ngrok refused the stored authtoken (see error above)"}
                          </div>
                        )}
                        {(n.capabilities as any).tcp_host && (n.capabilities as any).tcp_port ? (
                          <div className="text-xs text-muted-foreground">
                            public TCP: {(n.capabilities as any).tcp_host}:{(n.capabilities as any).tcp_port}
                          </div>
                        ) : (
                          <div className="text-xs text-muted-foreground">
                            {!n.has_ngrok_auth
                              ? "public TCP: not unlocked — add your ngrok authtoken"
                              : "public TCP: not live — ngrok refused the stored authtoken (see error above)"}
                          </div>
                        )}
                        {(n.capabilities as any).inspect_url && (
                          <div className="flex items-center gap-2 text-xs">
                            <span className="text-muted-foreground">Open inspector:</span>
                            <a
                              href={(n.capabilities as any).inspect_url}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="text-primary hover:underline"
                            >
                              {(n.capabilities as any).inspect_url}
                            </a>
                          </div>
                        )}
                      </div>
                    )}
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
              ) : selected.kind !== "artex_node" && selected.kind !== "ngrok" ? (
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
                                onClick={() => {
                                  rowsDirtyRef.current = true;
                                  setRows((p) => p.filter((_, i) => i !== idx));
                                }}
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
                  {selected?.kind === "ngrok" && (
                    <p className="text-muted-foreground text-xs">
                      ngrok publishes only port {(() => {
                        const tr = selected.transport as any;
                        const httpPort = tr?.http_port ?? 18080;
                        const tcpEnabled = tr?.tcp_enabled ?? false;
                        const tcpPort = tr?.tcp_port ?? 14444;
                        if (!tcpEnabled) {
                          return `${httpPort} (http) — tcp is disabled`;
                        }
                        return `${httpPort} (http) and ${tcpPort} (tcp)`;
                      })()} — listeners on other ports will never be reachable.
                    </p>
                  )}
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
