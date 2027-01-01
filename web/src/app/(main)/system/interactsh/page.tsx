"use client";

import * as React from "react";

import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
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

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-xs">
      <span className="text-muted-foreground">{label}</span>
      {children}
    </label>
  );
}

// Interactsh is an external DNS/HTTP callback service, configured independently
// of the self-hosted OOB node (System → OOB).
export default function InteractshPage() {
  const [dnslog, setDnslog] = React.useState<Json>({ enabled: false, server: "", domain: "", token_set: false });
  const [dnslogToken, setDnslogToken] = React.useState<string | undefined>(undefined);

  React.useEffect(() => {
    api<Json>("/settings/dnslog")
      .then((d) =>
        setDnslog({ enabled: !!d.enabled, server: d.server ?? "", domain: d.domain ?? "", token_set: !!d.token_set }),
      )
      .catch((e) => toast.error(errText(e)));
  }, []);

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

  return (
    <div className="flex flex-col gap-3 p-4">
      <div>
        <h1 className="text-lg font-semibold">Interactsh (DNS/HTTP OOB)</h1>
        <p className="text-muted-foreground text-xs">
          External callback service for blind DNS/HTTP probes. Raw TCP/TLS reverse shells use the OOB node in System → OOB.
        </p>
      </div>

      <Card>
        <CardHeader className="py-3">
          <CardTitle className="text-sm">Interactsh</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2 text-sm">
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
        </CardContent>
      </Card>
    </div>
  );
}
