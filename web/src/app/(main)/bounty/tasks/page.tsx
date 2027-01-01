"use client";

import * as React from "react";

import Link from "next/link";

import { toast } from "sonner";

import { DeleteBountyRunDialog } from "@/components/delete-bounty-run-dialog";
import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatTokens } from "@/lib/format";
import type { Task } from "@/lib/types";

import { bountyApi, bountyErr, fmtBountyTime } from "../_components/bounty-api";

const POLL_MS = 10_000;

function findingCount(task: BountyRunTask) {
  const f = task.findings;
  return (f?.critical ?? 0) + (f?.high ?? 0) + (f?.medium ?? 0) + (f?.low ?? 0);
}

function highCount(task: BountyRunTask) {
  return (task.findings?.critical ?? 0) + (task.findings?.high ?? 0);
}

type BountyRunTask = Task & { cost_usd?: number };

function taskCost(task: BountyRunTask): number {
  return task.cost_usd ?? 0;
}

function tokenCount(task: BountyRunTask) {
  const t = task.tokens;
  return (t?.input_tokens ?? 0) + (t?.output_tokens ?? 0);
}

export default function BountyTasksPage() {
  const [tasks, setTasks] = React.useState<BountyRunTask[]>([]);
  const [programs, setPrograms] = React.useState<Array<{ id: number; project_id: number }>>([]);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  const load = React.useCallback(async (quiet = false) => {
    if (!quiet) setLoading(true);
    try {
      const r = await bountyApi<{
        tasks?: BountyRunTask[];
        programs?: Array<{ id: number; project_id: number }>;
      }>("/bounty/tasks");
      setTasks(r.tasks ?? []);
      setPrograms(r.programs ?? []);
      setError("");
    } catch (e) {
      const msg = bountyErr(e);
      setError(msg);
      if (!quiet) toast.error(msg);
    } finally {
      if (!quiet) setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
    const timer = setInterval(() => void load(true), POLL_MS);
    return () => clearInterval(timer);
  }, [load]);

  const running = tasks.filter((t) => t.status === "running").length;
  const findings = tasks.reduce((sum, task) => sum + findingCount(task), 0);

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-base font-semibold tracking-tight">Bounty tasks</h1>
          <p className="max-w-3xl text-sm text-muted-foreground">
            Every run across your bug bounty programs, with status, findings and token spend. Open a task for its
            findings, evidence and approvals.
          </p>
        </div>
        <Button asChild variant="outline" size="sm">
          <Link prefetch={false} href="/bounty">
            All programs
          </Link>
        </Button>
      </div>

      <div className="grid gap-3 sm:grid-cols-3">
        <Card>
          <CardContent className="p-3">
            <p className="text-muted-foreground text-xs">Runs</p>
            <p className="mt-1 font-semibold text-xl">{tasks.length}</p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-3">
            <p className="text-muted-foreground text-xs">Running</p>
            <p className="mt-1 font-semibold text-xl">{running}</p>
          </CardContent>
        </Card>
        <Card>
          <CardContent className="p-3">
            <p className="text-muted-foreground text-xs">Findings</p>
            <p className="mt-1 font-semibold text-xl">{findings}</p>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Runs</CardTitle>
        </CardHeader>
        <CardContent>
          {error && <p className="py-3 text-destructive text-sm">{error}</p>}
          {loading && tasks.length === 0 ? (
            <p className="py-3 text-muted-foreground text-sm">Loading bounty tasks…</p>
          ) : tasks.length === 0 ? (
            <div className="py-8 text-center">
              <p className="text-sm font-medium">No bounty runs yet.</p>
              <p className="mt-1 text-muted-foreground text-sm">Start one from a program page; it will appear here.</p>
              <Button asChild size="sm" className="mt-3">
                <Link prefetch={false} href="/bounty">
                  Open Bounty
                </Link>
              </Button>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Task</TableHead>
                  <TableHead>Program</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead className="text-end">Findings</TableHead>
                  <TableHead className="text-end">Tokens</TableHead>
                  <TableHead className="text-end">Cost</TableHead>
                  <TableHead>Created</TableHead>
                  <TableHead className="w-20" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {tasks.map((task) => {
                  const count = findingCount(task);
                  const high = highCount(task);
                  const program = programs.find((p) => p.project_id === task.project_id);
                  const runLabel = task.name ? task.name : task.id;
                  return (
                    <TableRow key={task.id}>
                      <TableCell className="max-w-md">
                        <Link
                          prefetch={false}
                          href={`/function/tasks/detail?id=${encodeURIComponent(task.id)}&from=${encodeURIComponent(
                            "/bounty/tasks",
                          )}`}
                          className="font-medium hover:underline"
                        >
                          {task.id}
                        </Link>
                        <p className="mt-1 line-clamp-1 text-muted-foreground text-xs">{task.goal}</p>
                      </TableCell>
                      <TableCell>{task.project_name || "—"}</TableCell>
                      <TableCell>
                        <StatusBadge domain="task" value={task.status} dot />
                      </TableCell>
                      <TableCell className="text-end">
                        <span className="tabular-nums">{count}</span>
                        {high > 0 && (
                          <Badge variant="destructive" className="ms-2">
                            {high} high/critical
                          </Badge>
                        )}
                      </TableCell>
                      <TableCell className="text-end tabular-nums">{formatTokens(tokenCount(task))}</TableCell>
                      <TableCell className="text-end tabular-nums">
                        {taskCost(task) > 0 ? `$${taskCost(task).toFixed(2)}` : "—"}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-muted-foreground text-xs">
                        {fmtBountyTime(task.created_at)}
                      </TableCell>
                      <TableCell className="text-end">
                        {program ? (
                          <DeleteBountyRunDialog
                            runLabel={runLabel}
                            onDelete={(options) =>
                              bountyApi(`/bounty/programs/${program.id}/runs/${encodeURIComponent(task.id)}`, {
                                method: "DELETE",
                                body: JSON.stringify(options),
                              })
                            }
                            onDeleted={() => void load(true)}
                          />
                        ) : null}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
