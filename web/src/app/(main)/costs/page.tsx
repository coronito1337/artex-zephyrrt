"use client";

import * as React from "react";

import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { type ChartConfig, ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import { api } from "@/lib/api";
import { formatTokens } from "@/lib/format";
import type {
  CostActivityItem,
  CostActivityRow,
  CostCompanyRow,
  CostModelRow,
  CostProjectRow,
  CostSummary,
} from "@/lib/types";

import { usdToCopilotCredits } from "../system/llm/_state/copilot-pricing";

const RANGES = [
  { days: 7, label: "7 days" },
  { days: 30, label: "30 days" },
  { days: 90, label: "90 days" },
  { days: 0, label: "All time" },
] as const;

const usd = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 4,
});

function fmtUSD(n: number): string {
  if (n > 0 && n < 0.01) return "<$0.01";
  return usd.format(n);
}

// GitHub Copilot bills in AI credits at 1 credit = $0.01, so the ledger's USD
// figure converts exactly. Shown only for spend recorded by a copilot profile.
function fmtCredits(usdAmount: number): string {
  const credits = usdToCopilotCredits(usdAmount);
  if (!Number.isFinite(credits) || credits <= 0) return "0";
  return credits.toLocaleString(undefined, { maximumFractionDigits: credits < 100 ? 2 : 0 });
}

function fmtTime(value: string): string {
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  return d.toLocaleString(undefined, { dateStyle: "short", timeStyle: "medium" });
}

function fmtDay(value: string): string {
  if (value.length >= 10) return value.slice(5);
  return value;
}

const costChartConfig = {
  cost: { label: "Cost (USD)", color: "hsl(160 60% 45%)" },
} satisfies ChartConfig;

function ShareBar({ value, max }: { value: number; max: number }) {
  const pct = max > 0 ? Math.max(1, Math.round((value / max) * 100)) : 0;
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
      <div className="h-full rounded-full bg-emerald-500" style={{ width: `${pct}%` }} />
    </div>
  );
}

function EmptyRow({ children }: { children: React.ReactNode }) {
  return <p className="py-3 text-xs text-muted-foreground">{children}</p>;
}

function BreakdownCard({
  title,
  description,
  children,
  right,
}: {
  title: string;
  description?: string;
  children: React.ReactNode;
  right?: React.ReactNode;
}) {
  return (
    <Card>
      <CardHeader className="flex flex-row items-start justify-between gap-2 py-3">
        <div>
          <CardTitle className="text-sm">{title}</CardTitle>
          {description && <CardDescription>{description}</CardDescription>}
        </div>
        {right}
      </CardHeader>
      <CardContent className="text-sm">{children}</CardContent>
    </Card>
  );
}

function ModelTable({ rows }: { rows: CostModelRow[] }) {
  const max = Math.max(...rows.map((r) => r.cost_usd), 0);
  if (rows.length === 0) return <EmptyRow>No model spend in this range.</EmptyRow>;
  return (
    <div className="overflow-auto">
      <table className="w-full text-start text-xs">
        <thead>
          <tr className="border-b text-muted-foreground">
            <th className="p-1.5">Model</th>
            <th className="p-1.5 text-end">Calls</th>
            <th className="p-1.5 text-end">Tokens</th>
            <th className="p-1.5 text-end">Cost</th>
            <th className="w-24 p-1.5">Share</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.model} className="border-b align-middle">
              <td className="p-1.5 font-mono">{r.model}</td>
              <td className="p-1.5 text-end tabular-nums">{r.calls.toLocaleString()}</td>
              <td className="p-1.5 text-end tabular-nums">{formatTokens(r.input_tokens + r.output_tokens)}</td>
              <td className="p-1.5 text-end font-mono tabular-nums">
                {fmtUSD(r.cost_usd)}
                {r.copilot && (
                  <span className="ms-1 text-[10px] text-muted-foreground">
                    {fmtCredits(r.copilot_cost_usd ?? r.cost_usd)} cr
                  </span>
                )}
              </td>
              <td className="p-1.5">
                <ShareBar value={r.cost_usd} max={max} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ProjectTable({ rows }: { rows: CostProjectRow[] }) {
  const max = Math.max(...rows.map((r) => r.cost_usd), 0);
  if (rows.length === 0) return <EmptyRow>No project spend in this range.</EmptyRow>;
  return (
    <div className="overflow-auto">
      <table className="w-full text-start text-xs">
        <thead>
          <tr className="border-b text-muted-foreground">
            <th className="p-1.5">Project</th>
            <th className="p-1.5 text-end">Tasks</th>
            <th className="p-1.5 text-end">Cost</th>
            <th className="w-20 p-1.5">Share</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.project_id}-${r.project_name}`} className="border-b align-middle">
              <td className="max-w-[13rem] break-words p-1.5">
                {r.project_id === 0 ? <Badge variant="outline">{r.project_name}</Badge> : r.project_name}
              </td>
              <td className="p-1.5 text-end tabular-nums">{r.tasks}</td>
              <td className="p-1.5 text-end font-mono tabular-nums">{fmtUSD(r.cost_usd)}</td>
              <td className="p-1.5">
                <ShareBar value={r.cost_usd} max={max} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function CompanyTable({ rows }: { rows: CostCompanyRow[] }) {
  const max = Math.max(...rows.map((r) => r.cost_usd), 0);
  if (rows.length === 0) return <EmptyRow>No company spend in this range.</EmptyRow>;
  return (
    <div className="overflow-auto">
      <table className="w-full text-start text-xs">
        <thead>
          <tr className="border-b text-muted-foreground">
            <th className="p-1.5">Company</th>
            <th className="p-1.5 text-end">Tasks</th>
            <th className="p-1.5 text-end">Cost</th>
            <th className="w-20 p-1.5">Share</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.company_id}-${r.company_name}`} className="border-b align-middle">
              <td className="max-w-[13rem] break-words p-1.5">
                {r.company_id === 0 ? <Badge variant="outline">{r.company_name}</Badge> : r.company_name}
              </td>
              <td className="p-1.5 text-end tabular-nums">{r.tasks}</td>
              <td className="p-1.5 text-end font-mono tabular-nums">{fmtUSD(r.cost_usd)}</td>
              <td className="p-1.5">
                <ShareBar value={r.cost_usd} max={max} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ActivityTable({ rows }: { rows: CostActivityRow[] }) {
  const max = Math.max(...rows.map((r) => r.cost_usd), 0);
  if (rows.length === 0) return <EmptyRow>No activity spend in this range.</EmptyRow>;
  return (
    <div className="overflow-auto">
      <table className="w-full text-start text-xs">
        <thead>
          <tr className="border-b text-muted-foreground">
            <th className="p-1.5">Activity</th>
            <th className="p-1.5 text-end">Calls</th>
            <th className="p-1.5 text-end">Tokens</th>
            <th className="p-1.5 text-end">Cost</th>
            <th className="w-20 p-1.5">Share</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.worker} className="border-b align-middle">
              <td className="p-1.5">
                <Badge variant="outline">{r.worker}</Badge>
              </td>
              <td className="p-1.5 text-end tabular-nums">{r.calls}</td>
              <td className="p-1.5 text-end tabular-nums">{formatTokens(r.tokens)}</td>
              <td className="p-1.5 text-end font-mono tabular-nums">{fmtUSD(r.cost_usd)}</td>
              <td className="p-1.5">
                <ShareBar value={r.cost_usd} max={max} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function RecentTable({ rows }: { rows: CostActivityItem[] }) {
  if (rows.length === 0) return <EmptyRow>No LLM calls recorded in this range.</EmptyRow>;
  return (
    <div className="max-h-[32rem] overflow-auto">
      <table className="w-full text-start text-xs">
        <thead className="sticky top-0 bg-card">
          <tr className="border-b text-muted-foreground">
            <th className="p-1.5">Time</th>
            <th className="p-1.5">Activity</th>
            <th className="p-1.5">Model</th>
            <th className="p-1.5">Project / company</th>
            <th className="p-1.5 text-end">Tokens</th>
            <th className="p-1.5 text-end">Cost</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={`${r.ts}-${r.task_id}-${i}`} className="border-b align-top">
              <td className="whitespace-nowrap p-1.5 text-muted-foreground">{fmtTime(r.ts)}</td>
              <td className="p-1.5">
                <Badge variant="outline">{r.worker}</Badge>
              </td>
              <td className="p-1.5 font-mono">{r.model}</td>
              <td className="max-w-[22rem] break-words p-1.5">
                <span>{r.project_name}</span>
                {r.company_name && r.company_name !== "No company" && (
                  <span className="text-muted-foreground"> · {r.company_name}</span>
                )}
              </td>
              <td className="p-1.5 text-end tabular-nums">{formatTokens(r.input_tokens + r.output_tokens)}</td>
              <td className="p-1.5 text-end font-mono tabular-nums">{fmtUSD(r.cost_usd)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function CostsPage() {
  const [days, setDays] = React.useState(30);
  const [summary, setSummary] = React.useState<CostSummary | null>(null);
  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState("");

  React.useEffect(() => {
    let alive = true;
    const load = async (initial: boolean) => {
      if (initial) {
        setLoading(true);
        setError("");
      }
      try {
        const data = await api.costSummary(days);
        if (!alive) return;
        setSummary(data);
        setLoading(false);
      } catch (err) {
        if (!alive) return;
        setError((err as Error)?.message ?? String(err));
        setLoading(false);
        toast.error("Could not load costs");
      }
    };
    void load(true);
    const timer = setInterval(() => void load(false), 15000);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [days]);

  const chartData = React.useMemo(
    () =>
      (summary?.daily ?? []).map((d) => ({
        date: fmtDay(d.date),
        cost: d.cost_usd,
      })),
    [summary],
  );
  // Copilot spend is billed in AI credits; only surface the credit figure when
  // a copilot profile actually recorded usage in this range.
  const copilotCost = summary?.total.copilot_cost_usd ?? 0;
  const hasCopilot = copilotCost > 0;

  return (
    <div className="flex flex-1 flex-col gap-4 pb-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-base font-semibold tracking-tight">Costs</h1>
          <p className="max-w-3xl text-sm text-muted-foreground">
            LLM spend in USD from the live usage ledger, split by model, project, department and activity.
            Bounty program spend is included while the Bounty workspace is enabled.
          </p>
        </div>
        <div className="flex flex-wrap gap-1">
          {RANGES.map((range) => (
            <Button
              key={range.days}
              size="sm"
              variant={days === range.days ? "default" : "outline"}
              onClick={() => setDays(range.days)}
            >
              {range.label}
            </Button>
          ))}
        </div>
      </div>

      {error && (
        <Card>
          <CardContent className="py-4 text-sm text-destructive">{error}</CardContent>
        </Card>
      )}

      <div
        className={`grid grid-cols-2 gap-px overflow-hidden rounded-[10px] border border-border bg-border lg:grid-cols-4 ${
          hasCopilot ? "lg:grid-cols-5" : ""
        }`}
      >
        <div className="bg-card p-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">Total spend</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">
            {summary ? fmtUSD(summary.total.cost_usd) : "—"}
          </div>
          <div className="mt-0.5 text-[10px] text-muted-foreground">
            {loading ? "Loading…" : `${summary?.total.calls.toLocaleString() ?? 0} LLM calls`}
          </div>
        </div>
        <div className="bg-card p-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">Tokens</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">
            {summary ? formatTokens(summary.total.input_tokens + summary.total.output_tokens) : "—"}
          </div>
          <div className="mt-0.5 text-[10px] text-muted-foreground">
            {summary ? `${formatTokens(summary.total.cache_read_tokens)} cache read` : ""}
          </div>
        </div>
        <div className="bg-card p-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">Tasks with spend</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">
            {summary ? summary.total.tasks.toLocaleString() : "—"}
          </div>
          <div className="mt-0.5 text-[10px] text-muted-foreground">
            {summary ? `${summary.by_project.length} project bucket(s)` : ""}
          </div>
        </div>
        <div className="bg-card p-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">Average / call</div>
          <div className="mt-1 text-xl font-semibold tabular-nums">
            {summary && summary.total.calls > 0 ? fmtUSD(summary.total.cost_usd / summary.total.calls) : "—"}
          </div>
          <div className="mt-0.5 text-[10px] text-muted-foreground">USD · all priced profiles</div>
        </div>
        {hasCopilot && (
          <div className="bg-card p-3">
            <div className="font-mono text-[10px] uppercase tracking-wider text-muted-foreground">Copilot credits</div>
            <div className="mt-1 text-xl font-semibold tabular-nums">{fmtCredits(copilotCost)}</div>
            <div className="mt-0.5 text-[10px] text-muted-foreground">
              1 credit = $0.01 · {fmtUSD(copilotCost)} of the total
            </div>
          </div>
        )}
      </div>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Daily spend</CardTitle>
          <CardDescription>
            {days === 0 ? "All recorded usage" : `Last ${days} days`} · {summary?.currency ?? "USD"}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {chartData.length === 0 ? (
            <div className="flex h-[180px] items-center justify-center rounded-lg border bg-muted/10 text-xs text-muted-foreground">
              No cost data in this range.
            </div>
          ) : (
            <ChartContainer config={costChartConfig} className="h-[220px] w-full">
              <BarChart data={chartData} margin={{ top: 4, right: 4, bottom: 0, left: 0 }} maxBarSize={42}>
                <CartesianGrid vertical={false} />
                <XAxis
                  dataKey="date"
                  tickLine={false}
                  axisLine={false}
                  tick={{ fontSize: 10 }}
                  tickMargin={6}
                  interval="preserveStartEnd"
                />
                <YAxis
                  tickFormatter={(v) => `$${Number(v).toFixed(Number(v) < 1 ? 2 : 0)}`}
                  tickLine={false}
                  axisLine={false}
                  tick={{ fontSize: 10 }}
                  width={52}
                />
                <ChartTooltip
                  cursor={false}
                  content={
                    <ChartTooltipContent
                      formatter={(value) => (
                        <span className="font-mono font-semibold tabular-nums">{fmtUSD(Number(value))}</span>
                      )}
                    />
                  }
                />
                <Bar dataKey="cost" fill="var(--color-cost)" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ChartContainer>
          )}
        </CardContent>
      </Card>

      <BreakdownCard
        title="Spend by model"
        description="Every model that produced a metered call; cost uses the profile prices active for that call."
      >
        <ModelTable rows={summary?.by_model ?? []} />
      </BreakdownCard>

      <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
        <BreakdownCard title="Spend by project" description="Project = engagement boundary.">
          <ProjectTable rows={summary?.by_project ?? []} />
        </BreakdownCard>
        <BreakdownCard
          title="Spend by company"
          description="Company = department; attribution comes from the task's company link."
        >
          <CompanyTable rows={summary?.by_company ?? []} />
        </BreakdownCard>
        <BreakdownCard title="Spend by activity" description="Planner, worker, judge, compactor and other agent lanes.">
          <ActivityTable rows={summary?.by_activity ?? []} />
        </BreakdownCard>
      </div>

      <BreakdownCard
        title="Recent cost activities"
        description="The latest metered LLM calls, including chat and unattributed work."
      >
        <RecentTable rows={summary?.recent ?? []} />
      </BreakdownCard>

      <p className="text-xs text-muted-foreground">
        Costs are calculated from the live <code className="font-mono">llm_usage</code> ledger and the prices stored on
        each LLM profile (USD per 1M tokens). Chat calls and tasks whose database rows no longer exist appear as
        unattributed spend; cold task archives are not expanded into project/client rows.
      </p>
    </div>
  );
}
