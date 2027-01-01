// ---- Bounty workspace ----

export interface BountyAccount {
  id: number;
  owner_user_id: number;
  platform: "hackerone" | "bugcrowd" | "other";
  region: "" | "us" | "eu" | string;
  label: string;
  username: string;
  token_hint: string;
  created_at: string;
  updated_at: string;
}

export interface BountyProgramStats {
  allow_entries: number;
  deny_entries: number;
  pending_scope: number;
  reports_open: number;
  reports_total: number;
  awarded_usd: number;
  cost_usd: number;
}

export interface BountyProgram {
  id: number;
  project_id: number;
  project_name: string;
  platform: "hackerone" | "bugcrowd" | "other";
  region: "" | "us" | "eu" | string;
  handle: string;
  name: string;
  url: string;
  policy_url: string;
  status: "active" | "paused" | "archived";
  sync_enabled: boolean;
  account_id?: number | null;
  policy: Record<string, unknown>;
  policy_text: string;
  rewards: Record<string, unknown>;
  last_synced_at?: string | null;
  last_sync_error: string;
  created_by?: number | null;
  created_at: string;
  updated_at: string;
}

export interface BountyProgramView {
  program: BountyProgram;
  stats?: BountyProgramStats | null;
  sync_error?: string;
}

export interface BountyScopeEntry {
  id: number;
  version_id: number;
  kind: "domain" | "url" | "url_prefix" | "ip" | "cidr" | "mobile" | "source" | "hardware" | "other";
  effect: "allow" | "deny";
  asset_type: string;
  value: string;
  normalized: Record<string, unknown>;
  eligible_bounty: boolean;
  eligible_submission: boolean;
  max_severity: string;
  instruction: string;
  reward_group: string;
  target_group: string;
  notes: string;
}

export interface BountyScopeVersion {
  id: number;
  program_id: number;
  source: "api" | "manual";
  status: "pending" | "approved" | "rejected" | "superseded";
  raw_sha256: string;
  policy_text: string;
  policy_hash: string;
  raw: Record<string, unknown>;
  fetched_at: string;
  approved_by?: number | null;
  approved_at?: string | null;
  created_at: string;
  entries?: BountyScopeEntry[];
}

export interface BountyScopeDiff {
  added: BountyScopeEntry[];
  removed: BountyScopeEntry[];
  changed: BountyScopeEntry[];
  policy_changed: boolean;
}

export interface BountyPayout {
  id: number;
  report_id: number;
  amount: number;
  bonus: number;
  currency: string;
  awarded_at?: string | null;
  source: "api" | "manual";
  created_at: string;
}

export interface BountyReport {
  id: number;
  program_id: number;
  finding_id?: number | null;
  task_id?: number | null;
  status:
    | "draft"
    | "ready"
    | "submitted"
    | "triaged"
    | "needs_info"
    | "duplicate"
    | "informative"
    | "resolved"
    | "paid"
    | "closed";
  title: string;
  severity: string;
  cvss_vector: string;
  cvss_score?: number | null;
  cwe: string;
  asset: string;
  body_md: string;
  impact_md: string;
  platform_fields: Record<string, unknown>;
  platform_report_id: string;
  platform_url: string;
  submitted_at?: string | null;
  triaged_at?: string | null;
  resolved_at?: string | null;
  duplicate_of: string;
  notes: string;
  created_by?: number | null;
  created_at: string;
  updated_at: string;
  payouts?: BountyPayout[];
}
