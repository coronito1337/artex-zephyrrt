"use client";

import * as React from "react";

import Link from "next/link";

import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import type { BountyAccount, BountyProgram, BountyProgramStats } from "@/lib/bounty-types";

import { bountyApi, bountyErr, fmtBountyTime, fmtUSD } from "./_components/bounty-api";
import { Field, platformLabel } from "./_components/bounty-bits";

type ProgramView = { program: BountyProgram; stats?: BountyProgramStats | null; sync_error?: string };

export default function BountyPage() {
  const [accounts, setAccounts] = React.useState<BountyAccount[]>([]);
  const [programs, setPrograms] = React.useState<ProgramView[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [busy, setBusy] = React.useState("");

  // account form
  const [aPlatform, setAPlatform] = React.useState("hackerone");
  const [aRegion, setARegion] = React.useState("us");
  const [aLabel, setALabel] = React.useState("");
  const [aUser, setAUser] = React.useState("");
  const [aToken, setAToken] = React.useState("");

  // program form
  const [pPlatform, setPPlatform] = React.useState("hackerone");
  const [pRegion, setPRegion] = React.useState("us");
  const [pHandle, setPHandle] = React.useState("");
  const [pName, setPName] = React.useState("");
  const [pAccount, setPAccount] = React.useState("");
  const [pFetch, setPFetch] = React.useState(true);

  const load = React.useCallback(async () => {
    try {
      const [a, p] = await Promise.all([
        bountyApi<{ accounts: BountyAccount[] }>("/bounty/accounts"),
        bountyApi<{ items: ProgramView[] }>("/bounty/programs"),
      ]);
      setAccounts(a.accounts ?? []);
      setPrograms(p.items ?? []);
    } catch (e) {
      toast.error(bountyErr(e));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const addAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy("account");
    try {
      await bountyApi("/bounty/accounts", {
        method: "POST",
        body: JSON.stringify({
          platform: aPlatform,
          region: aPlatform === "bugcrowd" ? aRegion : "",
          label: aLabel,
          username: aUser,
          token: aToken,
        }),
      });
      setAToken("");
      setALabel("");
      toast.success("Account saved");
      await load();
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const addProgram = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy("program");
    try {
      let region = "";
      if (pPlatform === "bugcrowd") {
        region = pRegion;
      } else if (pPlatform === "other") {
        // For "other" platform, use the domain from the URL as region
        try {
          const url = new URL(pHandle);
          region = url.hostname;
        } catch {
          region = pHandle;
        }
      }
      const r = await bountyApi<ProgramView>("/bounty/programs", {
        method: "POST",
        body: JSON.stringify({
          platform: pPlatform,
          region: region,
          handle: pHandle,
          name: pName,
          account_id: pAccount ? Number(pAccount) : null,
          fetch: pFetch,
        }),
      });
      setPHandle("");
      setPName("");
      if (r.sync_error) toast.error(`Program saved, but sync failed: ${r.sync_error}`);
      else toast.success("Program added");
      await load();
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const sync = async (id: number) => {
    setBusy(`sync-${id}`);
    try {
      const r = await bountyApi<{ unchanged?: boolean; version?: { id: number } | null }>(
        `/bounty/programs/${id}/sync`,
        {
          method: "POST",
          body: JSON.stringify({}),
        },
      );
      let message = "Scope unchanged";
      if (!r.unchanged) {
        message = r.version
          ? `Scope fetched (version #${r.version.id}); review the pending diff`
          : "Scope fetched; review the pending diff";
      }
      toast.success(message);
      await load();
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const testAccount = async (id: number) => {
    setBusy(`test-${id}`);
    try {
      const r = await bountyApi<{ count: number }>(`/bounty/accounts/${id}/test`, { method: "POST", body: "{}" });
      toast.success(`Token works: ${r.count} program${r.count === 1 ? "" : "s"} visible`);
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const removeProgram = async (program: BountyProgram) => {
    if (
      !window.confirm(
        `Remove program "${program.name}"? This deletes its hidden project, approved scope, runs, findings and reports. This cannot be undone.`,
      )
    )
      return;
    setBusy(`del-${program.id}`);
    try {
      const r = await bountyApi<{ runs_deleted?: number }>(`/bounty/programs/${program.id}`, { method: "DELETE" });
      toast.success(
        r.runs_deleted
          ? `Program removed with ${r.runs_deleted} run${r.runs_deleted === 1 ? "" : "s"}`
          : "Program removed",
      );
      await load();
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const deleteAccount = async (id: number) => {
    if (!window.confirm("Delete this platform account? Programs using it lose automatic sync.")) return;
    setBusy(`del-${id}`);
    try {
      await bountyApi(`/bounty/accounts/${id}`, { method: "DELETE" });
      toast.success("Account deleted");
      await load();
    } catch (err) {
      toast.error(bountyErr(err));
    } finally {
      setBusy("");
    }
  };

  const accountsFor = (platform: string, region: string) =>
    accounts.filter((a) => a.platform === platform && (platform !== "bugcrowd" || a.region === region));

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-5 p-1">
      <div>
        <h1 className="font-semibold text-2xl tracking-tight">Bounty</h1>
        <p className="mt-1 max-w-3xl text-muted-foreground text-sm">
          Authorized bug bounty programs, their approved scope snapshots and report-ready findings. Scope and policy are
          fetched from HackerOne or Bugcrowd; tasks, evidence and costs use the normal engine but stay out of the
          pentest views.
        </p>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card id="accounts" className="scroll-mt-4">
          <CardHeader className="py-3">
            <CardTitle className="text-sm">Platform accounts</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-3">
            <form className="grid gap-2 sm:grid-cols-2" onSubmit={addAccount}>
              <Field label="Platform">
                <NativeSelect value={aPlatform} onChange={(e) => setAPlatform(e.target.value)}>
                  <NativeSelectOption value="hackerone">HackerOne</NativeSelectOption>
                  <NativeSelectOption value="bugcrowd">Bugcrowd</NativeSelectOption>
                  <NativeSelectOption value="other">Other (manual entry)</NativeSelectOption>
                </NativeSelect>
              </Field>
              {aPlatform === "bugcrowd" ? (
                <Field label="Hacking platform">
                  <NativeSelect value={aRegion} onChange={(e) => setARegion(e.target.value)}>
                    <NativeSelectOption value="us">Bugcrowd US</NativeSelectOption>
                    <NativeSelectOption value="eu">Bugcrowd EU</NativeSelectOption>
                  </NativeSelect>
                </Field>
              ) : aPlatform === "other" ? (
                <Field label="Program URL">
                  <Input value={aLabel} onChange={(e) => setALabel(e.target.value)} placeholder="https://example.com/program" />
                </Field>
              ) : (
                <Field label="Label">
                  <Input value={aLabel} onChange={(e) => setALabel(e.target.value)} placeholder="my-hackerone" />
                </Field>
              )}
              {aPlatform === "hackerone" && (
                <Field label="API token identifier (username)">
                  <Input value={aUser} onChange={(e) => setAUser(e.target.value)} autoComplete="off" />
                </Field>
              )}
              {aPlatform === "bugcrowd" && (
                <Field label="Label">
                  <Input value={aLabel} onChange={(e) => setALabel(e.target.value)} placeholder="bugcrowd-eu" />
                </Field>
              )}
              {aPlatform === "other" ? (
                <Field label="Description">
                  <Input value={aToken} onChange={(e) => setAToken(e.target.value)} placeholder="Optional description" />
                </Field>
              ) : (
                <Field label={aPlatform === "hackerone" ? "API token" : "API token (starts with Token)"}>
                  <Input
                    type="password"
                    value={aToken}
                    onChange={(e) => setAToken(e.target.value)}
                    autoComplete="off"
                    required
                  />
                </Field>
              )}
              <div className="flex items-end">
                <Button type="submit" size="sm" disabled={busy === "account"}>
                  {busy === "account" ? "Saving…" : "Save account"}
                </Button>
              </div>
            </form>
            <div className="flex flex-col gap-1.5">
              {accounts.length === 0 ? (
                <p className="text-muted-foreground text-xs">
                  No account yet. Tokens are sealed server-side and never returned.
                </p>
              ) : (
                accounts.map((a) => (
                  <div
                    key={a.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-md border p-2 text-xs"
                  >
                    <div>
                      <span className="font-medium">{platformLabel(a.platform)}</span>
                      {a.region ? ` · ${a.region.toUpperCase()}` : ""} · {a.label || "account"}
                      {a.username ? ` · ${a.username}` : ""}
                      <span className="ms-2 text-muted-foreground">{a.token_hint}</span>
                    </div>
                    <div className="flex gap-1">
                      <Button size="sm" variant="outline" onClick={() => testAccount(a.id)} disabled={!!busy}>
                        Test
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => deleteAccount(a.id)} disabled={!!busy}>
                        Delete
                      </Button>
                    </div>
                  </div>
                ))
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="py-3">
            <CardTitle className="text-sm">Add a program</CardTitle>
          </CardHeader>
          <CardContent>
            <form className="grid gap-2 sm:grid-cols-2" onSubmit={addProgram}>
              <Field label="Platform">
                <NativeSelect value={pPlatform} onChange={(e) => setPPlatform(e.target.value)}>
                  <NativeSelectOption value="hackerone">HackerOne</NativeSelectOption>
                  <NativeSelectOption value="bugcrowd">Bugcrowd</NativeSelectOption>
                  <NativeSelectOption value="other">Other (manual entry)</NativeSelectOption>
                </NativeSelect>
              </Field>
              {pPlatform === "bugcrowd" && (
                <Field label="Hacking platform">
                  <NativeSelect value={pRegion} onChange={(e) => setPRegion(e.target.value)}>
                    <NativeSelectOption value="us">Bugcrowd US</NativeSelectOption>
                    <NativeSelectOption value="eu">Bugcrowd EU</NativeSelectOption>
                  </NativeSelect>
                </Field>
              )}
              <Field label="Program URL">
                <Input
                  value={pHandle}
                  onChange={(e) => setPHandle(e.target.value)}
                  placeholder={pPlatform === "other" ? "https://example.com/program" : pPlatform === "hackerone" ? "example" : "https://bugcrowd.com/engagements/…"}
                  required
                />
              </Field>
              <Field label="Display name (optional)">
                <Input value={pName} onChange={(e) => setPName(e.target.value)} />
              </Field>
              <Field label="Sync account">
                <NativeSelect value={pAccount} onChange={(e) => setPAccount(e.target.value)}>
                  <NativeSelectOption value="">Manual / no account</NativeSelectOption>
                  {accountsFor(pPlatform, pRegion).map((a) => (
                    <NativeSelectOption key={a.id} value={String(a.id)}>
                      {a.label || `${a.platform} ${a.username}`}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Field>
              <label className="flex items-end gap-2 pb-1 text-xs">
                <input type="checkbox" checked={pFetch} onChange={(e) => setPFetch(e.target.checked)} />
                Fetch scope now
              </label>
              <div className="flex items-end">
                <Button type="submit" size="sm" disabled={busy === "program"}>
                  {busy === "program" ? "Adding…" : "Add program"}
                </Button>
              </div>
            </form>
            <p className="mt-2 text-muted-foreground text-xs">
              A program creates a hidden internal project for its runs. Approve its first scope snapshot before starting
              a hunt.
            </p>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Programs</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          {loading && <p className="text-muted-foreground text-sm">Loading…</p>}
          {!loading && programs.length === 0 && <p className="text-muted-foreground text-sm">No bounty program yet.</p>}
          {!loading &&
            programs.length > 0 &&
            programs.map(({ program, stats }) => (
              <div key={program.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <Link href={`/bounty/program?id=${program.id}`} className="truncate font-medium hover:underline">
                      {program.name}
                    </Link>
                    <Badge variant="secondary">{platformLabel(program.platform)}</Badge>
                    {program.region ? <Badge variant="outline">{program.region.toUpperCase()}</Badge> : null}
                    <Badge variant={program.status === "active" ? "default" : "outline"}>{program.status}</Badge>
                    {stats?.pending_scope ? (
                      <Badge variant="destructive">{stats.pending_scope} scope pending</Badge>
                    ) : null}
                  </div>
                  <div className="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-muted-foreground text-xs">
                    <span>{program.handle}</span>
                    <span>last sync {fmtBountyTime(program.last_synced_at)}</span>
                    <span>
                      {stats?.allow_entries ?? 0} allow / {stats?.deny_entries ?? 0} deny
                    </span>
                    <span>{stats?.reports_open ?? 0} open reports</span>
                    <span>{fmtUSD(stats?.cost_usd)} spend</span>
                    <span>{fmtUSD(stats?.awarded_usd)} paid</span>
                  </div>
                  {program.last_sync_error ? (
                    <p className="mt-1 text-destructive text-xs">last sync: {program.last_sync_error}</p>
                  ) : null}
                </div>
                <div className="flex gap-1.5">
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => sync(program.id)}
                    disabled={!program.sync_enabled || !!busy}
                  >
                    {busy === `sync-${program.id}` ? "Syncing…" : "Sync scope"}
                  </Button>
                  <Button size="sm" asChild>
                    <Link href={`/bounty/program?id=${program.id}`}>Open</Link>
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-destructive hover:text-destructive"
                    onClick={() => removeProgram(program)}
                    disabled={!!busy}
                  >
                    {busy === `del-${program.id}` ? "Removing…" : "Remove"}
                  </Button>
                </div>
              </div>
            ))}
        </CardContent>
      </Card>
    </div>
  );
}
