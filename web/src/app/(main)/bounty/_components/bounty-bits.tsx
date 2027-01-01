import type { ReactNode } from "react";

import { Badge } from "@/components/ui/badge";

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 text-xs">
      <span className="text-muted-foreground">{label}</span>
      {children}
    </div>
  );
}

export function platformLabel(p: string): string {
  switch (p) {
    case "hackerone":
      return "HackerOne";
    case "bugcrowd":
      return "Bugcrowd";
    case "other":
      return "Other";
    default:
      return p.charAt(0).toUpperCase() + p.slice(1);
  }
}

export function Severity({ value }: { value?: string }) {
  const v = (value ?? "").toLowerCase();
  let variant: "destructive" | "default" | "outline" = "outline";
  if (v === "critical" || v === "high") variant = "destructive";
  else if (v === "medium") variant = "default";
  return <Badge variant={variant}>{value ? value : "—"}</Badge>;
}
