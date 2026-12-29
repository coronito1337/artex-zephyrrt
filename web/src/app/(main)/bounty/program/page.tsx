"use client";

import * as React from "react";

import Link from "next/link";
import { useRouter } from "next/navigation";

import { toast } from "sonner";

import { AgentProfileSelect } from "@/components/agent-profile-select";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import type {
  BountyAccount,
  BountyProgram,
  BountyProgramStats,
  BountyReport,
  BountyScopeDiff,
  BountyScopeEntry,
  BountyScopeVersion,
} from "@/lib/bounty-types";
import type { DeleteTaskOptions } from "@/lib/types";

import { bountyApi, bountyErr, fmtBountyTime, fmtUSD } from "../_components/bounty-api";
import { Field, platformLabel, Severity } from "../_components/bounty-bits";

type Json = Record<string, unknown>;
type TaskRow = {
  id: string;
  name?: string;
  status?: string;
  project_name?: string;
  created_at?: string;
  turbo?: boolean;
};
type FindingRow = {
  id: string;
  finding_id?: string;
  name?: string;
  vuln_class?: string;
  severity?: string;
  status?: string;
};

type ScopeState = {
  approved?: BountyScopeVersion | null;
  versions?: BountyScopeVersion[];
  pending?: BountyScopeVersion | null;
  diff?: BountyScopeDiff | null;
};

function EntryList({ entries }: { entries: BountyScopeEntry[] }) {
  if (!entries.length) return <p className="text-muted-foreground text-xs">none</p>;
  return (
    <div className="max-h-72 overflow-auto rounded-md border">
      <table className="w-full text-xs">
        <thead className="sticky top-0 bg-muted/60 text-start">
          <tr>
            <th className="p-1.5 text-start">Effect</th>
            <th className="p-1.5 text-start">Kind</th>
            <th className="p-1.5 text-start">Asset type</th>
            <th className="p-1.5 text-start">Value</th>
            <th className="p-1.5 text-start">Instruction</th>
          </tr>
        </thead>
        <tbody>
          {entries.map((e) => (
            <tr key={e.id || `${e.effect}-${e.kind}-${e.value}`} className="border-t align-top">
              <td className="p-1.5">
                <Badge variant={e.effect === "deny" ? "destructive" : "secondary"}>{e.effect}</Badge>
              </td>
              <td className="p-1.5 font-mono">{e.kind}</td>
              <td className="p-1.5">{e.asset_type || "—"}</td>
              <td className="max-w-72 break-words p-1.5 font-mono">{e.value || "—"}</td>
              <td className="max-w-80 break-words p-1.5 text-muted-foreground">{e.instruction || e.notes || "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const emptyRunDeleteOptions = (): DeleteTaskOptions => ({
  delete_assets: false,
  delete_traffic: false,
  delete_files: false,
  delete_findings: false,
  delete_llm_records: false,
});

// DeleteRunDialog removes one Bounty run (a normal task in the program's hidden
// project) through the program-scoped endpoint. Cleanup is opt-in: findings and
// their reports survive unless the operator explicitly deletes them.
function DeleteRunDialog({ programID, run, onDeleted }: { programID: number; run: TaskRow; onDeleted: () => void }) {
  const [open, setOpen] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);
  const [options, setOptions] = React.useState<DeleteTaskOptions>(emptyRunDeleteOptions);
  const prefix = `bounty-run-delete-${run.id}`;
  const runLabel = run.name ? run.name : run.id;

  const setOption = (key: keyof DeleteTaskOptions, checked: boolean) =>
    setOptions((current) => ({ ...current, [key]: checked }));

  const handleOpenChange = (next: boolean) => {
    if (deleting) return;
    setOpen(next);
    if (next) setOptions(emptyRunDeleteOptions());
  };

  const remove = async () => {
    setDeleting(true);
    try {
      const result = await bountyApi<{ cleanup_warning?: string }>(
        `/bounty/programs/${programID}/runs/${encodeURIComponent(run.id)}`,
        { method: "DELETE", body: JSON.stringify(options) },
      );
      if (result.cleanup_warning) {
        toast.warning(`Run deleted; some external cleanup did not finish: ${result.cleanup_warning}`);
      } else {
        toast.success("Run deleted");
      }
      setOpen(false);
      onDeleted();
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setDeleting(false);
    }
  };

  return (
    <AlertDialog open={open} onOpenChange={handleOpenChange}>
      <AlertDialogTrigger asChild>
        <Button size="sm" variant="ghost" className="text-destructive">
          Delete
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete run "{runLabel}"?</AlertDialogTitle>
          <AlertDialogDescription>
            The run's task, execution records and exploration graph are permanently deleted. Choose any related data to
            remove as well; anything left unticked is kept.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="flex flex-col gap-2 text-sm">
          <label htmlFor={`${prefix}-findings`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-findings`}
              checked={options.delete_findings}
              onCheckedChange={(checked) => setOption("delete_findings", checked === true)}
            />
            <span>Findings from this run (also deletes their bounty reports)</span>
          </label>
          <label htmlFor={`${prefix}-traffic`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-traffic`}
              checked={options.delete_traffic}
              onCheckedChange={(checked) => setOption("delete_traffic", checked === true)}
            />
            <span>Captured traffic</span>
          </label>
          <label htmlFor={`${prefix}-files`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-files`}
              checked={options.delete_files}
              onCheckedChange={(checked) => setOption("delete_files", checked === true)}
            />
            <span>Run workspace files</span>
          </label>
          <label htmlFor={`${prefix}-assets`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-assets`}
              checked={options.delete_assets}
              onCheckedChange={(checked) => setOption("delete_assets", checked === true)}
            />
            <span>Assets not used by any other task</span>
          </label>
          <label htmlFor={`${prefix}-records`} className="flex items-center gap-2">
            <Checkbox
              id={`${prefix}-records`}
              checked={options.delete_llm_records}
              onCheckedChange={(checked) => setOption("delete_llm_records", checked === true)}
            />
            <span>LLM request records</span>
          </label>
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={deleting}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={deleting}
            onClick={(event) => {
              event.preventDefault();
              void remove();
            }}
          >
            {deleting ? "Deleting…" : "Delete run"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export default function BountyProgramPage() {
  const router = useRouter();
  const [id, setId] = React.useState(0);
  React.useEffect(() => {
    const raw = new URLSearchParams(window.location.search).get("id");
    setId(Number(raw));
  }, []);
  const [tab, setTab] = React.useState("overview");
  const [program, setProgram] = React.useState<BountyProgram | null>(null);
  const [accounts, setAccounts] = React.useState<BountyAccount[]>([]);
  const [accountID, setAccountID] = React.useState("");
  const [stats, setStats] = React.useState<BountyProgramStats | null>(null);
  const [scope, setScope] = React.useState<ScopeState>({});
  const [runs, setRuns] = React.useState<TaskRow[]>([]);
  const [findings, setFindings] = React.useState<FindingRow[]>([]);
  const [reports, setReports] = React.useState<BountyReport[]>([]);
  const [selected, setSelected] = React.useState<BountyReport | null>(null);
  const [busy, setBusy] = React.useState("");
  const [loading, setLoading] = React.useState(true);

  const [goal, setGoal] = React.useState("");
  const [runName, setRunName] = React.useState("");
  const [timeoutSec, setTimeoutSec] = React.useState("3600");
  const [llmProfileID, setLlmProfileID] = React.useState("");
  const [agentProfileID, setAgentProfileID] = React.useState("");
  const [agentProfileApply, setAgentProfileApply] = React.useState(false);
  const [profiles, setProfiles] = React.useState<
    Array<{ id: string; name: string; model: string; is_default?: boolean }>
  >([]);
  const [autoAcceptRun, setAutoAcceptRun] = React.useState(false);
  const [turboBusy, setTurboBusy] = React.useState<string | null>(null);

  const [autoScan, setAutoScan] = React.useState(false);
  const [brute, setBrute] = React.useState(false);
  const [maxRps, setMaxRps] = React.useState("0");
  const [autoAccept, setAutoAccept] = React.useState(false);

  const [weaknessID, setWeaknessID] = React.useState("");
  const [scopeID, setScopeID] = React.useState("");
  const [customFields, setCustomFields] = React.useState("{}");
  const [payoutAmount, setPayoutAmount] = React.useState("");
  const [payoutBonus, setPayoutBonus] = React.useState("");
  const [manualText, setManualText] = React.useState("");
  const [manualPolicy, setManualPolicy] = React.useState("");

  const loadProgram = React.useCallback(async () => {
    const r = await bountyApi<{ program: BountyProgram; stats?: BountyProgramStats | null }>(`/bounty/programs/${id}`);
    setProgram(r.program);
    setStats(r.stats ?? null);
    const policy = (r.program?.policy ?? {}) as Json;
    setAutoScan(Boolean(policy.automated_scanning));
    setBrute(Boolean(policy.brute_force));
    setMaxRps(String(policy.max_requests_per_second ?? 0));
    const auto = Boolean(policy.auto_accept_approvals);
    setAutoAccept(auto);
    setAutoAcceptRun(auto);
    setAccountID(r.program?.account_id ? String(r.program.account_id) : "");
  }, [id]);

  const loadAccounts = React.useCallback(async () => {
    const r = await bountyApi<{ accounts: BountyAccount[] }>("/bounty/accounts");
    setAccounts(r.accounts ?? []);
  }, []);

  const loadScope = React.useCallback(async () => {
    const r = await bountyApi<ScopeState>(`/bounty/programs/${id}/scope`);
    setScope(r);
  }, [id]);

  const loadRuns = React.useCallback(async () => {
    const r = await bountyApi<{ tasks: TaskRow[] }>(`/bounty/programs/${id}/runs`);
    setRuns(r.tasks ?? []);
  }, [id]);

  const loadFindings = React.useCallback(async () => {
    const r = await bountyApi<{ findings: FindingRow[] }>(`/bounty/programs/${id}/findings`);
    setFindings(r.findings ?? []);
  }, [id]);

  const loadReports = React.useCallback(async () => {
    const r = await bountyApi<{ reports: BountyReport[] }>(`/bounty/programs/${id}/reports`);
    setReports(r.reports ?? []);
  }, [id]);

  const loadAll = React.useCallback(async () => {
    try {
      await Promise.all([loadProgram(), loadScope(), loadRuns(), loadFindings(), loadReports(), loadAccounts()]);
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setLoading(false);
    }
  }, [loadProgram, loadScope, loadRuns, loadFindings, loadReports, loadAccounts]);

  React.useEffect(() => {
    if (Number.isFinite(id) && id > 0) void loadAll();
  }, [id, loadAll]);

  React.useEffect(() => {
    void bountyApi<{ profiles?: Array<{ id: string; name: string; model: string; is_default?: boolean }> }>(
      "/llm/profiles",
    )
      .then((r) => setProfiles(r.profiles ?? []))
      .catch(() => {
        // Optional: without profiles the run follows the global or agent bindings.
      });
  }, []);

  const savePolicy = async () => {
    if (!program) return;
    setBusy("policy");
    try {
      const policy = {
        ...((program.policy ?? {}) as Json),
        automated_scanning: autoScan,
        brute_force: brute,
        max_requests_per_second: Number(maxRps) || 0,
        auto_accept_approvals: autoAccept,
      };
      await bountyApi(`/bounty/programs/${id}`, {
        method: "PATCH",
        body: JSON.stringify({
          policy,
          account_id: accountID ? Number(accountID) : 0,
          sync_enabled: Boolean(accountID),
        }),
      });
      toast.success("Policy flags saved");
      await loadProgram();
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const sync = async () => {
    setBusy("sync");
    try {
      const r = await bountyApi<{ unchanged?: boolean; version?: { id: number } | null }>(
        `/bounty/programs/${id}/sync`,
        {
          method: "POST",
          body: "{}",
        },
      );
      toast.success(r.unchanged ? "Scope unchanged" : "Scope fetched; review the pending diff");
      await Promise.all([loadProgram(), loadScope()]);
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const removeProgram = async () => {
    if (!program) return;
    if (
      !window.confirm(
        `Remove program "${program.name}"? This deletes its hidden project, approved scope, runs, findings and reports. This cannot be undone.`,
      )
    )
      return;
    setBusy("remove");
    try {
      const r = await bountyApi<{ runs_deleted?: number }>(`/bounty/programs/${program.id}`, { method: "DELETE" });
      toast.success(
        r.runs_deleted
          ? `Program removed with ${r.runs_deleted} run${r.runs_deleted === 1 ? "" : "s"}`
          : "Program removed",
      );
      router.push("/bounty");
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const approve = async (versionID: number) => {
    if (!window.confirm("Approve this snapshot? Its allow/deny rules become the enforced project scope.")) return;
    setBusy(`approve-${versionID}`);
    try {
      await bountyApi(`/bounty/versions/${versionID}/approve`, { method: "POST", body: "{}" });
      toast.success("Scope approved");
      await Promise.all([loadProgram(), loadScope()]);
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const reject = async (versionID: number) => {
    if (!window.confirm("Reject this pending snapshot?")) return;
    setBusy(`reject-${versionID}`);
    try {
      await bountyApi(`/bounty/versions/${versionID}/reject`, { method: "POST", body: "{}" });
      toast.success("Snapshot rejected");
      await loadScope();
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const createRun = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!goal.trim()) return;
    setBusy("run");
    try {
      await bountyApi(`/bounty/programs/${id}/runs`, {
        method: "POST",
        body: JSON.stringify({
          name: runName,
          goal,
          timeout_seconds: Number(timeoutSec) || 0,
          seed_first_intent: true,
          plan_quiet_mode: true,
          turbo: autoAcceptRun,
          ...(llmProfileID ? { llm_profile_id: Number(llmProfileID) } : {}),
          ...(agentProfileID
            ? { agent_profile_id: Number(agentProfileID), apply_agent_profile: agentProfileApply }
            : {}),
        }),
      });
      setGoal("");
      setRunName("");
      toast.success("Bounty run started");
      await loadRuns();
      setTab("runs");
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const toggleRunTurbo = async (taskID: string, next: boolean) => {
    setTurboBusy(taskID);
    try {
      const task = await bountyApi<TaskRow>(`/tasks/${taskID}`, {
        method: "PATCH",
        body: JSON.stringify({ turbo: next }),
      });
      setRuns((prev) =>
        prev.map((run) =>
          run.id === taskID ? { ...run, turbo: typeof task.turbo === "boolean" ? task.turbo : next } : run,
        ),
      );
      toast.success(next ? "Approvals will be auto-accepted for this run" : "Approvals will wait for you");
    } catch (e) {
      toast.error(bountyErr(e));
      await loadRuns();
    } finally {
      setTurboBusy(null);
    }
  };

  const createReport = async (findingID: number) => {
    setBusy(`report-${findingID}`);
    try {
      const r = await bountyApi<BountyReport>(`/bounty/programs/${id}/reports`, {
        method: "POST",
        body: JSON.stringify({ finding_id: findingID }),
      });
      toast.success("Report draft created");
      await loadReports();
      setSelected(r);
      setTab("reports");
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const openReport = async (reportID: number) => {
    try {
      const r = await bountyApi<{ report: BountyReport }>(`/bounty/reports/${reportID}`);
      setSelected(r.report);
      const fields = (r.report.platform_fields ?? {}) as Json;
      setWeaknessID(String(fields.weakness_id ?? ""));
      setScopeID(String(fields.structured_scope_id ?? ""));
      setCustomFields(JSON.stringify(fields.custom_fields ?? {}, null, 2));
      setTab("reports");
    } catch (e) {
      toast.error(bountyErr(e));
    }
  };

  const saveReport = async () => {
    if (!selected) return;
    setBusy("report-save");
    try {
      let parsedFields: Json = {};
      try {
        parsedFields = customFields.trim() ? JSON.parse(customFields) : {};
      } catch {
        throw new Error("custom fields must be valid JSON");
      }
      const platform_fields = {
        ...(selected.platform_fields ?? {}),
        weakness_id: Number(weaknessID) || 0,
        structured_scope_id: Number(scopeID) || 0,
        custom_fields: parsedFields,
      };
      const r = await bountyApi<BountyReport>(`/bounty/reports/${selected.id}`, {
        method: "PATCH",
        body: JSON.stringify({ ...selected, platform_fields }),
      });
      setSelected(r);
      toast.success("Report saved");
      await loadReports();
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const copyReport = async () => {
    if (!selected) return;
    const text = `# ${selected.title}\n\nSeverity: ${selected.severity}\nCWE: ${selected.cwe}\nAsset: ${selected.asset}\n\n${selected.body_md}\n\n## Impact\n\n${selected.impact_md}`;
    try {
      await navigator.clipboard.writeText(text);
      toast.success("Report copied");
    } catch {
      toast.error("copy failed");
    }
  };

  const submitReport = async () => {
    if (!selected) return;
    if (!window.confirm("Submit this report to HackerOne now? This creates a real report.")) return;
    setBusy("submit");
    try {
      const custom = customFields.trim() ? JSON.parse(customFields) : {};
      const r = await bountyApi<{ platform_url?: string }>(`/bounty/reports/${selected.id}/submit`, {
        method: "POST",
        body: JSON.stringify({
          weakness_id: Number(weaknessID) || 0,
          structured_scope_id: Number(scopeID) || 0,
          severity: selected.severity,
          custom_fields: custom,
        }),
      });
      toast.success(r.platform_url ? `Submitted: ${r.platform_url}` : "Submitted");
      await Promise.all([loadReports(), openReport(selected.id)]);
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  const addManualScope = async (e: React.FormEvent) => {
    e.preventDefault();
    const entries = manualText
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => {
        const parts = line.split(/\s+/);
        let effect = "allow";
        if (parts.length > 2 && (parts[parts.length - 1] === "allow" || parts[parts.length - 1] === "deny")) {
          effect = parts.pop() as string;
        }
        const kind = (parts.shift() ?? "").toLowerCase();
        return {
          kind,
          effect,
          asset_type: kind,
          value: parts.join(" "),
          eligible_bounty: effect === "allow",
          eligible_submission: effect === "allow",
        };
      })
      .filter((e) => e.kind && e.value);
    if (!entries.length) {
      toast.error("Add at least one line: '<kind> <value> [allow|deny]'");
      return;
    }
    setBusy("manual-scope");
    try {
      await bountyApi(`/bounty/programs/${id}/scope/manual`, {
        method: "POST",
        body: JSON.stringify({ policy_text: manualPolicy, entries }),
      });
      setManualText("");
      setManualPolicy("");
      toast.success("Manual snapshot added; review and approve it");
      await Promise.all([loadProgram(), loadScope()]);
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const addPayout = async () => {
    if (!selected) return;
    setBusy("payout");
    try {
      await bountyApi(`/bounty/reports/${selected.id}/payouts`, {
        method: "POST",
        body: JSON.stringify({ amount: Number(payoutAmount) || 0, bonus: Number(payoutBonus) || 0, currency: "USD" }),
      });
      setPayoutAmount("");
      setPayoutBonus("");
      toast.success("Payout recorded");
      await openReport(selected.id);
      await loadProgram();
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setBusy("");
    }
  };

  if (loading) return <p className="p-6 text-muted-foreground text-sm">Loading program…</p>;
  if (!program) return <p className="p-6 text-destructive text-sm">Program not found.</p>;

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-4 p-1">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="font-semibold text-2xl tracking-tight">{program.name}</h1>
            <Badge variant="secondary">{platformLabel(program.platform)}</Badge>
            {program.region ? <Badge variant="outline">{program.region.toUpperCase()}</Badge> : null}
            <Badge variant={program.status === "active" ? "default" : "outline"}>{program.status}</Badge>
          </div>
          <p className="mt-1 text-muted-foreground text-xs">
            {program.handle} ·{" "}
            <Link className="underline" href={program.url} target="_blank">
              program page
            </Link>{" "}
            · last sync {fmtBountyTime(program.last_synced_at)} · {stats?.allow_entries ?? 0} allow /{" "}
            {stats?.deny_entries ?? 0} deny · {fmtUSD(stats?.awarded_usd)} paid
          </p>
          {program.last_sync_error ? (
            <p className="mt-1 text-destructive text-xs">last sync: {program.last_sync_error}</p>
          ) : null}
        </div>
        <div className="flex gap-1.5">
          <Button size="sm" variant="outline" onClick={sync} disabled={!program.sync_enabled || !!busy}>
            {busy === "sync" ? "Syncing…" : "Sync scope"}
          </Button>
          <Button size="sm" variant="outline" asChild>
            <Link href="/bounty">All programs</Link>
          </Button>
          <Button
            size="sm"
            variant="ghost"
            className="text-destructive hover:text-destructive"
            onClick={() => void removeProgram()}
            disabled={!!busy}
          >
            {busy === "remove" ? "Removing…" : "Remove program"}
          </Button>
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="scope">Scope{stats?.pending_scope ? ` (${stats.pending_scope})` : ""}</TabsTrigger>
          <TabsTrigger value="runs">Runs</TabsTrigger>
          <TabsTrigger value="reports">Reports</TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="mt-3 flex flex-col gap-3">
          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Program rules</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <div className="grid gap-2 sm:grid-cols-3 lg:grid-cols-5">
                <Field label="Automated scanners allowed">
                  <NativeSelect value={autoScan ? "1" : "0"} onChange={(e) => setAutoScan(e.target.value === "1")}>
                    <NativeSelectOption value="0">No / not confirmed</NativeSelectOption>
                    <NativeSelectOption value="1">Yes</NativeSelectOption>
                  </NativeSelect>
                </Field>
                <Field label="Credential brute force">
                  <NativeSelect value={brute ? "1" : "0"} onChange={(e) => setBrute(e.target.value === "1")}>
                    <NativeSelectOption value="0">No</NativeSelectOption>
                    <NativeSelectOption value="1">Yes</NativeSelectOption>
                  </NativeSelect>
                </Field>
                <Field label="Auto-accept approvals (new runs)">
                  <NativeSelect value={autoAccept ? "1" : "0"} onChange={(e) => setAutoAccept(e.target.value === "1")}>
                    <NativeSelectOption value="0">No, ask me</NativeSelectOption>
                    <NativeSelectOption value="1">Yes, use Turbo</NativeSelectOption>
                  </NativeSelect>
                </Field>
                <Field label="Sync account">
                  <NativeSelect value={accountID} onChange={(e) => setAccountID(e.target.value)}>
                    <NativeSelectOption value="">No account</NativeSelectOption>
                    {accounts
                      .filter(
                        (a) =>
                          a.platform === program.platform &&
                          (program.platform !== "bugcrowd" || a.region === program.region),
                      )
                      .map((a) => (
                        <NativeSelectOption key={a.id} value={String(a.id)}>
                          {a.label || `${a.platform} ${a.username}`} {a.token_hint}
                        </NativeSelectOption>
                      ))}
                  </NativeSelect>
                </Field>
                <Field label="Max requests / second / host">
                  <Input value={maxRps} onChange={(e) => setMaxRps(e.target.value)} inputMode="numeric" />
                </Field>
                <div className="flex items-end">
                  <Button size="sm" onClick={savePolicy} disabled={busy === "policy"}>
                    Save flags
                  </Button>
                </div>
              </div>
              <p className="text-muted-foreground text-xs">
                These flags are the confirmed operator policy. Conservative defaults are enforced by the bounty guidance
                even when unset. Auto-accept uses Turbo mode: block rules, deny rules and human-only approvals still
                wait for an operator. A report is always a draft: the agent never submits.
              </p>
              <div className="max-h-80 overflow-auto whitespace-pre-wrap rounded-md border bg-muted/30 p-3 text-xs">
                {program.policy_text || "No policy text was fetched yet. Sync the program to load it."}
              </div>
            </CardContent>
          </Card>
          <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
            {[
              ["Allow entries", stats?.allow_entries ?? 0],
              ["Deny entries", stats?.deny_entries ?? 0],
              ["Open reports", stats?.reports_open ?? 0],
              ["Spend", fmtUSD(stats?.cost_usd)],
              ["Paid", fmtUSD(stats?.awarded_usd)],
              ["Net", fmtUSD((stats?.awarded_usd ?? 0) - (stats?.cost_usd ?? 0))],
            ].map(([label, value]) => (
              <Card key={String(label)}>
                <CardContent className="p-3">
                  <p className="text-muted-foreground text-xs">{label}</p>
                  <p className="mt-1 font-semibold text-xl">{value}</p>
                </CardContent>
              </Card>
            ))}
          </div>
        </TabsContent>

        <TabsContent value="scope" className="mt-3 flex flex-col gap-3">
          {scope.pending ? (
            <Card className="border-destructive/40">
              <CardHeader className="flex flex-row items-center justify-between gap-2 py-3">
                <CardTitle className="text-sm">Pending snapshot #{scope.pending.id}</CardTitle>
                <div className="flex gap-1.5">
                  <Button
                    size="sm"
                    onClick={() => {
                      if (scope.pending) void approve(scope.pending.id);
                    }}
                    disabled={!!busy}
                  >
                    Approve
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      if (scope.pending) void reject(scope.pending.id);
                    }}
                    disabled={!!busy}
                  >
                    Reject
                  </Button>
                </div>
              </CardHeader>
              <CardContent className="flex flex-col gap-2 text-xs">
                <p className="text-muted-foreground">
                  The approved scope stays in force until you approve this snapshot. Removed assets become denied
                  immediately after approval. {scope.diff?.policy_changed ? "The policy text changed." : ""}
                </p>
                <div className="grid gap-3 lg:grid-cols-3">
                  <div>
                    <p className="mb-1 font-medium">Added ({scope.diff?.added?.length ?? 0})</p>
                    <EntryList entries={scope.diff?.added ?? []} />
                  </div>
                  <div>
                    <p className="mb-1 font-medium">Removed ({scope.diff?.removed?.length ?? 0})</p>
                    <EntryList entries={scope.diff?.removed ?? []} />
                  </div>
                  <div>
                    <p className="mb-1 font-medium">Changed ({scope.diff?.changed?.length ?? 0})</p>
                    <EntryList entries={scope.diff?.changed ?? []} />
                  </div>
                </div>
              </CardContent>
            </Card>
          ) : (
            <p className="text-muted-foreground text-xs">No pending snapshot. Sync the program to check for changes.</p>
          )}

          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">
                Approved scope {scope.approved ? `#${scope.approved.id}` : "(none)"}
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2">
              {scope.approved ? (
                <>
                  <p className="text-muted-foreground text-xs">
                    fetched {fmtBountyTime(scope.approved.fetched_at)} · approved{" "}
                    {fmtBountyTime(scope.approved.approved_at)} · {scope.approved.entries?.length ?? 0} entries
                  </p>
                  <EntryList entries={scope.approved.entries ?? []} />
                </>
              ) : (
                <p className="text-muted-foreground text-xs">Approve a snapshot before starting a run.</p>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Add a manual snapshot</CardTitle>
            </CardHeader>
            <CardContent>
              <form className="grid gap-2" onSubmit={addManualScope}>
                <Field label="Entries — one per line: kind value [allow|deny]">
                  <Textarea
                    value={manualText}
                    onChange={(e) => setManualText(e.target.value)}
                    className="min-h-24 font-mono text-xs"
                    placeholder={
                      "domain example.com\ndomain blog.example.com deny\nurl_prefix https://api.example.com/v1 allow\ncidr 10.0.0.0/24 allow"
                    }
                  />
                </Field>
                <Field label="Policy text (optional, markdown/plain)">
                  <Textarea
                    value={manualPolicy}
                    onChange={(e) => setManualPolicy(e.target.value)}
                    className="min-h-20 text-xs"
                  />
                </Field>
                <div>
                  <Button size="sm" type="submit" disabled={busy === "manual-scope"}>
                    Add snapshot
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Snapshots</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-1 text-xs">
              {(scope.versions ?? []).map((v) => (
                <div key={v.id} className="flex items-center justify-between rounded border px-2 py-1">
                  <span>
                    #{v.id} · {v.source} · {v.status} · {fmtBountyTime(v.fetched_at)}
                  </span>
                  {v.status === "pending" ? (
                    <Button size="sm" variant="ghost" onClick={() => approve(v.id)} disabled={!!busy}>
                      Approve
                    </Button>
                  ) : null}
                </div>
              ))}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="runs" className="mt-3 flex flex-col gap-3">
          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Start a bounty run</CardTitle>
            </CardHeader>
            <CardContent>
              <form className="grid gap-2 sm:grid-cols-4" onSubmit={createRun}>
                <Field label="Goal">
                  <Input
                    value={goal}
                    onChange={(e) => setGoal(e.target.value)}
                    placeholder="Find high-impact bugs in the API"
                    required
                  />
                </Field>
                <Field label="Name (optional)">
                  <Input value={runName} onChange={(e) => setRunName(e.target.value)} />
                </Field>
                <Field label="Timeout (seconds)">
                  <Input value={timeoutSec} onChange={(e) => setTimeoutSec(e.target.value)} inputMode="numeric" />
                </Field>
                <Field label="LLM profile">
                  <NativeSelect value={llmProfileID} onChange={(e) => setLlmProfileID(e.target.value)}>
                    <NativeSelectOption value="">Follow global / agent bindings</NativeSelectOption>
                    {profiles.map((p) => (
                      <NativeSelectOption key={p.id} value={p.id}>
                        {p.name} ({p.model}){p.is_default ? " · default" : ""}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
                <Field label="Agent profile (optional)">
                  <AgentProfileSelect
                    module="bounty"
                    value={agentProfileID}
                    onValueChange={setAgentProfileID}
                    applyGlobal={agentProfileApply}
                    onApplyGlobalChange={setAgentProfileApply}
                  />
                </Field>
                <div className="flex flex-col justify-end gap-1 sm:col-span-4">
                  <label htmlFor="bounty-run-auto-accept" className="flex cursor-pointer items-center gap-2 text-xs">
                    <Checkbox
                      id="bounty-run-auto-accept"
                      checked={autoAcceptRun}
                      onCheckedChange={(checked) => setAutoAcceptRun(checked === true)}
                    />
                    <span>Auto-accept approval requests for this run (Turbo)</span>
                  </label>
                  <p className="text-muted-foreground text-xs">
                    Defaults to this program's flag. Block rules, deny rules and human-only approvals still wait for an
                    operator.
                  </p>
                  <p className="text-muted-foreground text-xs">
                    A selected LLM profile runs the planner, workers, goal decomposer and reporter for this Bounty run,
                    even if those agents have their own global bindings.
                  </p>
                  <p className="text-muted-foreground text-xs">
                    An Agent profile instead assigns a model per agent for this run only; roles it leaves unbound follow
                    the LLM profile above. Tick the global box to make it the saved agent setup as well.
                  </p>
                </div>
                <div className="flex items-end">
                  <Button size="sm" type="submit" disabled={busy === "run" || !scope.approved}>
                    Start run
                  </Button>
                </div>
              </form>
              {!scope.approved ? (
                <p className="mt-1 text-destructive text-xs">Approve a scope snapshot first.</p>
              ) : null}
            </CardContent>
          </Card>
          <Card>
            <CardHeader className="py-3">
              <CardTitle className="text-sm">Runs</CardTitle>
              <p className="text-muted-foreground text-xs">
                Auto-accept can be changed while a run is live. Block rules, deny rules and human-only approvals still
                wait for an operator.
              </p>
            </CardHeader>
            <CardContent className="flex flex-col gap-1 text-xs">
              {runs.length === 0 ? (
                <p className="text-muted-foreground">No run yet.</p>
              ) : (
                runs.map((t) => (
                  <div
                    key={t.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded border px-2 py-1"
                  >
                    <div>
                      <Link
                        className="font-medium hover:underline"
                        href={`/function/tasks/detail?id=${encodeURIComponent(t.id)}`}
                      >
                        {t.name || t.id}
                      </Link>
                      <span className="ms-2 text-muted-foreground">{t.status}</span>
                      {t.project_name ? <span className="ms-2 text-muted-foreground">{t.project_name}</span> : null}
                    </div>
                    <div className="flex flex-wrap items-center gap-3">
                      <label
                        htmlFor={`bounty-run-turbo-${t.id}`}
                        className="flex cursor-pointer items-center gap-1.5 text-muted-foreground"
                        title="Accept this run's approval requests automatically"
                      >
                        <span>Auto-accept</span>
                        <Switch
                          id={`bounty-run-turbo-${t.id}`}
                          checked={t.turbo === true}
                          disabled={turboBusy === t.id}
                          onCheckedChange={(checked) => void toggleRunTurbo(t.id, checked)}
                          className="scale-75"
                        />
                      </label>
                      <span className="text-muted-foreground">{fmtBountyTime(t.created_at)}</span>
                      <DeleteRunDialog programID={id} run={t} onDeleted={() => void loadAll()} />
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="reports" className="mt-3 flex flex-col gap-3">
          <div className="grid gap-3 lg:grid-cols-2">
            <Card>
              <CardHeader className="py-3">
                <CardTitle className="text-sm">Findings</CardTitle>
              </CardHeader>
              <CardContent className="flex max-h-96 flex-col gap-1 overflow-auto text-xs">
                {findings.length === 0 ? (
                  <p className="text-muted-foreground">No finding yet.</p>
                ) : (
                  findings.map((f) => (
                    <div
                      key={f.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded border px-2 py-1"
                    >
                      <div className="min-w-0">
                        <span className="truncate font-medium">{f.name || f.vuln_class || f.id}</span>
                        <span className="ms-2 inline-flex gap-1">
                          <Severity value={f.severity} />
                          <Badge variant="outline">{f.status || "pending"}</Badge>
                        </span>
                      </div>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => createReport(Number(f.finding_id))}
                        disabled={!f.finding_id || !!busy}
                      >
                        Create report
                      </Button>
                    </div>
                  ))
                )}
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="py-3">
                <CardTitle className="text-sm">Reports</CardTitle>
              </CardHeader>
              <CardContent className="flex max-h-96 flex-col gap-1 overflow-auto text-xs">
                {reports.length === 0 ? (
                  <p className="text-muted-foreground">No report draft yet.</p>
                ) : (
                  reports.map((r) => (
                    <button
                      key={r.id}
                      type="button"
                      onClick={() => openReport(r.id)}
                      className="flex flex-wrap items-center justify-between gap-2 rounded border px-2 py-1 text-start hover:bg-accent"
                    >
                      <span className="truncate">{r.title || `Report #${r.id}`}</span>
                      <span className="flex shrink-0 gap-1">
                        <Severity value={r.severity} />
                        <Badge variant="outline">{r.status}</Badge>
                      </span>
                    </button>
                  ))
                )}
              </CardContent>
            </Card>
          </div>

          {selected ? (
            <Card>
              <CardHeader className="flex flex-row items-center justify-between gap-2 py-3">
                <CardTitle className="text-sm">Report #{selected.id}</CardTitle>
                <div className="flex flex-wrap gap-1.5">
                  <Button size="sm" variant="outline" onClick={copyReport}>
                    Copy Markdown
                  </Button>
                  <Button size="sm" variant="outline" onClick={saveReport} disabled={busy === "report-save"}>
                    Save
                  </Button>
                  {program.platform === "hackerone" ? (
                    <Button size="sm" onClick={submitReport} disabled={busy === "submit"}>
                      Submit to HackerOne
                    </Button>
                  ) : null}
                </div>
              </CardHeader>
              <CardContent className="grid gap-2 sm:grid-cols-2">
                <Field label="Title">
                  <Input value={selected.title} onChange={(e) => setSelected({ ...selected, title: e.target.value })} />
                </Field>
                <Field label="Status">
                  <NativeSelect
                    value={selected.status}
                    onChange={(e) => setSelected({ ...selected, status: e.target.value as BountyReport["status"] })}
                  >
                    {[
                      "draft",
                      "ready",
                      "submitted",
                      "triaged",
                      "needs_info",
                      "duplicate",
                      "informative",
                      "resolved",
                      "paid",
                      "closed",
                    ].map((s) => (
                      <NativeSelectOption key={s} value={s}>
                        {s}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
                <Field label="Severity">
                  <NativeSelect
                    value={selected.severity}
                    onChange={(e) => setSelected({ ...selected, severity: e.target.value })}
                  >
                    {["critical", "high", "medium", "low", ""].map((s) => (
                      <NativeSelectOption key={s} value={s}>
                        {s || "—"}
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                </Field>
                <Field label="CWE">
                  <Input
                    value={selected.cwe}
                    onChange={(e) => setSelected({ ...selected, cwe: e.target.value })}
                    placeholder="CWE-639"
                  />
                </Field>
                <Field label="Affected asset">
                  <Input value={selected.asset} onChange={(e) => setSelected({ ...selected, asset: e.target.value })} />
                </Field>
                <Field label="CVSS vector (optional)">
                  <Input
                    value={selected.cvss_vector}
                    onChange={(e) => setSelected({ ...selected, cvss_vector: e.target.value })}
                  />
                </Field>
                <Field label="HackerOne weakness id">
                  <Input value={weaknessID} onChange={(e) => setWeaknessID(e.target.value)} inputMode="numeric" />
                </Field>
                <Field label="HackerOne structured scope id">
                  <Input value={scopeID} onChange={(e) => setScopeID(e.target.value)} inputMode="numeric" />
                </Field>
                <Field label="Custom fields (JSON)">
                  <Textarea
                    value={customFields}
                    onChange={(e) => setCustomFields(e.target.value)}
                    className="min-h-20 font-mono text-xs"
                  />
                </Field>
                <Field label="Report body (Markdown)">
                  <Textarea
                    value={selected.body_md}
                    onChange={(e) => setSelected({ ...selected, body_md: e.target.value })}
                    className="min-h-48 font-mono text-xs"
                  />
                </Field>
                <Field label="Impact">
                  <Textarea
                    value={selected.impact_md}
                    onChange={(e) => setSelected({ ...selected, impact_md: e.target.value })}
                    className="min-h-32 text-xs"
                  />
                </Field>
                <div className="flex flex-wrap items-end gap-2 sm:col-span-2">
                  <Field label="Payout amount (USD)">
                    <Input value={payoutAmount} onChange={(e) => setPayoutAmount(e.target.value)} inputMode="decimal" />
                  </Field>
                  <Field label="Bonus (USD)">
                    <Input value={payoutBonus} onChange={(e) => setPayoutBonus(e.target.value)} inputMode="decimal" />
                  </Field>
                  <Button size="sm" variant="outline" onClick={addPayout} disabled={busy === "payout"}>
                    Add payout
                  </Button>
                  <span className="text-muted-foreground text-xs">{selected.payouts?.length ?? 0} payout(s)</span>
                </div>
              </CardContent>
            </Card>
          ) : null}
        </TabsContent>
      </Tabs>
    </div>
  );
}
