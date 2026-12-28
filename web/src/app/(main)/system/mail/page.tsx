"use client";

import * as React from "react";

import { ExternalLinkIcon, RefreshCwIcon, SaveIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { type MailConfig, type MailProviderConfig, mailApi, mailErr } from "@/lib/mail-api";

function ProviderCard({ config, onSaved }: { config: MailProviderConfig; onSaved: () => void }) {
  const [clientID, setClientID] = React.useState(config.client_id);
  const [tenant, setTenant] = React.useState(config.tenant ?? "common");
  const [secret, setSecret] = React.useState("");
  const [clearSecret, setClearSecret] = React.useState(false);
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    setClientID(config.client_id);
    setTenant(config.tenant ?? "common");
  }, [config.client_id, config.tenant]);

  const save = async () => {
    setBusy(true);
    try {
      const body: Record<string, unknown> = {};
      if (config.provider === "gmail") {
        body.gmail = {
          client_id: clientID,
          ...(secret.trim() ? { client_secret: secret } : {}),
          ...(clearSecret ? { client_secret: "" } : {}),
        };
      } else {
        body.outlook = {
          client_id: clientID,
          tenant,
          ...(secret.trim() ? { client_secret: secret } : {}),
          ...(clearSecret ? { client_secret: "" } : {}),
        };
      }
      await mailApi("/mail/config", { method: "PUT", body: JSON.stringify(body) });
      setSecret("");
      setClearSecret(false);
      toast.success(`${config.provider === "gmail" ? "Gmail" : "Outlook"} OAuth settings saved`);
      onSaved();
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setBusy(false);
    }
  };

  const label = config.provider === "gmail" ? "Gmail" : "Microsoft Outlook";
  const docs =
    config.provider === "gmail"
      ? "https://console.cloud.google.com/apis/credentials"
      : "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade";

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              {label}
              <Badge variant={config.configured ? "secondary" : "outline"}>
                {config.configured ? "Configured" : "Not configured"}
              </Badge>
            </CardTitle>
          </div>
          <p className="text-muted-foreground text-xs">OAuth application used by both Pentest and Bounty mailboxes.</p>
        </div>
        <CardDescription>
          Register an OAuth client in {label} and paste its client ID here. The redirect URI below must be registered
          exactly.{" "}
          {config.provider === "gmail"
            ? "Enable the Gmail API for the same Google Cloud project before connecting."
            : "Some Microsoft tenants require an administrator to grant consent for the application."}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <div className="grid gap-2">
          <Label htmlFor={`${config.provider}-redirect`}>Redirect URI</Label>
          <Input
            id={`${config.provider}-redirect`}
            readOnly
            value={config.redirect_uri}
            className="font-mono text-xs"
          />
        </div>
        <div className="grid gap-2 sm:grid-cols-2">
          <div className="grid gap-2">
            <Label htmlFor={`${config.provider}-client-id`}>Client ID</Label>
            <Input
              id={`${config.provider}-client-id`}
              value={clientID}
              onChange={(e) => setClientID(e.target.value)}
              placeholder="OAuth client ID"
              autoComplete="off"
            />
          </div>
          {config.provider === "outlook" ? (
            <div className="grid gap-2">
              <Label htmlFor="outlook-tenant">Tenant</Label>
              <Input
                id="outlook-tenant"
                value={tenant}
                onChange={(e) => setTenant(e.target.value)}
                placeholder="common"
                autoComplete="off"
              />
            </div>
          ) : null}
        </div>
        <div className="grid gap-2">
          <Label htmlFor={`${config.provider}-secret`}>Client secret</Label>
          <Input
            id={`${config.provider}-secret`}
            type="password"
            value={secret}
            onChange={(e) => {
              setSecret(e.target.value);
              setClearSecret(false);
            }}
            placeholder={config.secret_set ? "Saved — leave blank to keep it" : "Optional for public/loopback clients"}
            autoComplete="new-password"
          />
          <p className="text-muted-foreground text-xs">
            The secret is sealed in the database. For localhost/loopback PKCE clients it can usually be left empty; an
            HTTPS web redirect normally needs one.
          </p>
        </div>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={clearSecret}
            onChange={(e) => {
              setClearSecret(e.target.checked);
              if (e.target.checked) setSecret("");
            }}
          />
          Clear the saved secret
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Button onClick={() => void save()} disabled={busy || Boolean(config.env_client_id ?? config.env_secret)}>
            <SaveIcon className="size-4" />
            Save
          </Button>
          <Button asChild variant="outline" size="sm">
            <a href={docs} target="_blank" rel="noreferrer">
              <ExternalLinkIcon className="size-4" />
              Open provider console
            </a>
          </Button>
          {config.source === "environment" ? (
            <Badge variant="outline">Overridden by environment variables</Badge>
          ) : null}
        </div>
      </CardContent>
    </Card>
  );
}

export default function MailSettingsPage() {
  const [config, setConfig] = React.useState<MailConfig | null>(null);
  const [publicBaseURL, setPublicBaseURL] = React.useState("");
  const [loading, setLoading] = React.useState(true);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const r = await mailApi<MailConfig>("/mail/config");
      setConfig(r);
      setPublicBaseURL(r.public_base_url);
    } catch (e) {
      toast.error(mailErr(e));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  const saveBaseURL = async () => {
    try {
      await mailApi("/mail/config", { method: "PUT", body: JSON.stringify({ public_base_url: publicBaseURL }) });
      toast.success("Public base URL saved");
      await load();
    } catch (e) {
      toast.error(mailErr(e));
    }
  };

  if (loading && !config) {
    return <p className="p-1 text-muted-foreground text-sm">Loading mail settings…</p>;
  }

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 p-1">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-2xl tracking-tight">Mail</h1>
          <p className="mt-1 max-w-3xl text-muted-foreground text-sm">
            Register the deployment&apos;s Gmail and Outlook OAuth applications here. Operators connect their own
            mailboxes from <strong>Pentest → Mailboxes</strong> or <strong>Bounty → Mailboxes</strong>; tokens stay
            sealed on the server.
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={() => void load()}>
          <RefreshCwIcon className="size-4" />
          Refresh
        </Button>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="text-base">Public callback address</CardTitle>
          <CardDescription>
            The browser must be able to reach Zephyr at this address for the provider redirect. Leave it blank to use
            the address you are viewing the console on.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          <div className="flex flex-wrap gap-2">
            <Input
              value={publicBaseURL}
              onChange={(e) => setPublicBaseURL(e.target.value)}
              placeholder="https://zephyr.example.com"
              className="max-w-xl"
              disabled={config?.public_base_url_env}
            />
            <Button onClick={() => void saveBaseURL()} disabled={config?.public_base_url_env}>
              Save
            </Button>
          </div>
          {config?.public_base_url_env ? (
            <p className="text-muted-foreground text-xs">
              Set by ARTEX_MAIL_PUBLIC_URL; remove it from the environment to edit here.
            </p>
          ) : null}
        </CardContent>
      </Card>

      {config?.providers.map((provider) => (
        <ProviderCard key={provider.provider} config={provider} onSaved={() => void load()} />
      ))}
    </div>
  );
}
