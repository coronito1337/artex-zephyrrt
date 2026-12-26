"use client";

import * as React from "react";

import { CopyIcon, RadioTowerIcon, RefreshCwIcon, ShieldAlertIcon, TerminalIcon } from "lucide-react";
import { toast } from "sonner";

import { OOBConsoleOverlay } from "@/components/oob-console";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { OOBShellSession, TaskReverseShellInfo } from "@/lib/types";

function fmtTime(value?: string): string {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString();
}

function shortId(id?: string): string {
  return id ? id.slice(0, 8) : "—";
}

async function copy(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(`${label} copied`);
  } catch {
    toast.error("Copy failed; select the text manually");
  }
}

function Field({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  if (!value) return null;
  return (
    <div className="flex flex-col gap-0.5">
      <span className="text-[10px] uppercase tracking-wide text-muted-foreground">{label}</span>
      <button
        type="button"
        onClick={() => copy(value, label)}
        className={`group flex items-center gap-1.5 text-left text-xs ${mono ? "font-mono" : ""}`}
        title="Click to copy"
      >
        <span className="break-all">{value}</span>
        <CopyIcon className="size-3 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
      </button>
    </div>
  );
}

function SessionRow({ s, onAttach }: { s: OOBShellSession; onAttach: (s: OOBShellSession) => void }) {
  const live = s.state === "live" || s.state === "detached";
  return (
    <tr className="border-b align-top">
      <td className="p-1 font-mono" title={s.id}>
        {shortId(s.id)} {s.pinned && <Badge variant="default">{t("pinned")}</Badge>}
      </td>
      <td className="p-1">
        <Badge variant={live ? "default" : "outline"}>{s.state}</Badge>
      </td>
      <td className="p-1">{s.attribution}</td>
      <td className="p-1 font-mono">{s.remote_addr || "—"}</td>
      <td className="p-1">{s.listener_port}</td>
      <td className="p-1">{fmtTime(s.started_at)}</td>
      <td className="p-1 tabular-nums">
        {s.bytes_in}/{s.bytes_out}
      </td>
      <td className="p-1">
        <Button size="sm" variant="outline" disabled={!live} onClick={() => onAttach(s)}>
          {t("Attach")}
        </Button>
      </td>
    </tr>
  );
}

export function ReverseShellTab({ taskId }: { taskId: string }) {
  const [info, setInfo] = React.useState<TaskReverseShellInfo | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [provisioning, setProvisioning] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [confirm, setConfirm] = React.useState(false);
  const [force, setForce] = React.useState(false);
  const [reason, setReason] = React.useState("operator console");
  const [consoleState, setConsoleState] = React.useState<{ wsUrl: string; title: string } | null>(null);

  const load = React.useCallback(async () => {
    try {
      const next = await api.taskReverseShell(taskId);
      setInfo(next);
      setError(null);
    } catch (e) {
      setError(String((e as Error)?.message ?? e));
    } finally {
      setLoading(false);
    }
  }, [taskId]);

  React.useEffect(() => {
    void load();
    const stop = setVisibleInterval(() => void load(), 5000);
    return stop;
  }, [load]);

  const provision = async () => {
    setProvisioning(true);
    try {
      const next = await api.provisionTaskReverseShell(taskId);
      setInfo(next);
      if (next.provisioned) toast.success("Reverse shell provisioned for this task");
      else toast.error(next.reason || "Could not provision a reverse shell");
    } catch (e) {
      toast.error(String((e as Error)?.message ?? e));
    } finally {
      setProvisioning(false);
    }
  };

  const attach = async (s: OOBShellSession) => {
    if (!info) return;
    if (!confirm) {
      toast.error("tick the explicit attach confirmation first");
      return;
    }
    try {
      const r = await api.attachTaskReverseShellSession(info.project_id, s.id, {
        confirm: true,
        reason: reason || "operator console",
        force,
      });
      setConsoleState({ wsUrl: r.ws_url, title: `session ${shortId(s.id)}` });
    } catch (e) {
      toast.error(String((e as Error)?.message ?? e));
    }
  };

  const header = (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex items-center gap-1.5 text-xs font-semibold">
        <RadioTowerIcon className="size-3.5 text-muted-foreground" />
        {t("Reverse shell for this task")}
      </div>
      <div className="flex items-center gap-1">
        {!info?.provisioned && (
          <Button size="sm" onClick={provision} disabled={provisioning || loading}>
            {provisioning ? t("Provisioning…") : t("Provision reverse shell")}
          </Button>
        )}
        <Button size="sm" variant="outline" onClick={() => void load()}>
          <RefreshCwIcon className="size-3.5" />
        </Button>
      </div>
    </div>
  );

  if (loading && !info) {
    return (
      <div className="flex flex-col gap-3">
        {header}
        <p className="text-xs text-muted-foreground">{t("Loading…")}</p>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex flex-col gap-3">
        {header}
        <p className="text-xs text-destructive">{error}</p>
      </div>
    );
  }

  if (!info) {
    return (
      <div className="flex flex-col gap-3">
        {header}
        <p className="text-xs text-muted-foreground">{t("No reverse-shell information for this task.")}</p>
      </div>
    );
  }

  if (!info.provisioned) {
    return (
      <div className="flex flex-col gap-3">
        {header}
        <div className="flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/5 p-3 text-xs">
          <ShieldAlertIcon className="mt-0.5 size-4 shrink-0 text-amber-500" />
          <div className="flex flex-col gap-1">
            <span className="font-medium">{t("No task-owned reverse shell yet")}</span>
            <span className="text-muted-foreground">
              {info.reason ||
                t(
                  "Attach the task to a project whose OOB node has an enabled interactive TCP/TLS listener, then provision the probe.",
                )}
            </span>
            {info.host && <Field label={t("OOB host")} value={info.host} mono />}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      {header}

      <div className="rounded-md border p-3">
        <div className="mb-2 grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label={t("OOB host")} value={info.host || ""} mono />
          <Field label={t("Callback domain (TLS SNI)")} value={info.callback_domain || ""} mono />
          <Field label={t("Sentinel token (raw TCP first line)")} value={info.sentinel || ""} mono />
          <div className="flex flex-col gap-0.5">
            <span className="text-[10px] uppercase tracking-wide text-muted-foreground">
              {t("Interactive listeners")}
            </span>
            <div className="flex flex-wrap gap-1">
              {info.ports.length === 0 ? (
                <span className="text-xs text-muted-foreground">{t("None")}</span>
              ) : (
                info.ports.map((p) => (
                  <Badge key={`${p.port}-${p.mode}`} variant="outline" className="font-mono text-[10px]">
                    {info.host}:{p.port} · {p.mode}
                    {p.tls ? " · tls" : ""}
                  </Badge>
                ))
              )}
            </div>
          </div>
        </div>
        {info.host_note && <p className="mb-2 text-[11px] text-amber-600">{info.host_note}</p>}
        {info.hint && <p className="border-t pt-2 text-[11px] text-muted-foreground">{info.hint}</p>}
        <p className="mt-1 text-[11px] text-muted-foreground">
          {info.probe_id
            ? t(
                "The probe is bound to this task, so a callback carrying the sentinel or SNI is attributed to it with no claim step.",
              )
            : t(
                "This is a custom external endpoint; ARTEX does not track sessions on a listener it does not host.",
              )}
        </p>
      </div>

      <div className="flex items-center gap-1.5 text-xs font-semibold">
        <TerminalIcon className="size-3.5 text-muted-foreground" />
        {t("Sessions ({count})", { count: info.sessions.length })}
      </div>

      {info.sessions.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {info.probe_id
            ? t(
                "No session has connected through this task's probe yet. The console becomes attachable when the stager checks in.",
              )
            : t("Sessions on a custom external endpoint are managed outside ARTEX.")}
        </p>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <label className="flex items-center gap-1">
              <input type="checkbox" checked={confirm} onChange={(e) => setConfirm(e.target.checked)} />
              {t("I confirm interactive attach is authorized (RoE / window / scope)")}
            </label>
            <label className="flex items-center gap-1">
              <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} />
              {t("force takeover")}
            </label>
            <Input
              className="h-7 w-64 text-xs"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder={t("attach reason")}
            />
          </div>
          <p className="text-muted-foreground text-xs">
            {t(
              "Attach is only allowed in the testing stage with an open window, RoE allowing shells, and the remote IP inside approved allow scope (minus deny). Console input is operator-only.",
            )}
          </p>
          <div className="overflow-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b text-muted-foreground">
                  <th className="p-1">{t("Session")}</th>
                  <th className="p-1">{t("State")}</th>
                  <th className="p-1">{t("Attribution")}</th>
                  <th className="p-1">{t("Remote")}</th>
                  <th className="p-1">{t("Port")}</th>
                  <th className="p-1">{t("Started")}</th>
                  <th className="p-1">{t("Bytes in/out")}</th>
                  <th className="p-1">{t("Actions")}</th>
                </tr>
              </thead>
              <tbody>
                {info.sessions.map((s) => (
                  <SessionRow key={s.id} s={s} onAttach={attach} />
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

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
