package db

import (
	"context"
	"database/sql"
	"fmt"
)

// CostSummary is the project/client/company-facing view of the llm_usage
// ledger. Prices live on llm_profiles and are per 1M tokens in USD. A usage
// row is attributed to a project/client/company only while its task row still
// exists; rows from chat or from tasks whose rows were hard-deleted remain in
// the totals as unattributed spend.
type CostSummary struct {
	Days       int                `json:"days"`
	Currency   string             `json:"currency"`
	Total      CostTotal          `json:"total"`
	ByModel    []CostModelRow     `json:"by_model"`
	ByProject  []CostProjectRow   `json:"by_project"`
	ByClient   []CostClientRow    `json:"by_client"`
	ByCompany  []CostCompanyRow   `json:"by_company"`
	ByActivity []CostActivityRow  `json:"by_activity"`
	Daily      []CostDayRow       `json:"daily"`
	Recent     []CostActivityItem `json:"recent"`
}

type CostTotal struct {
	CostUSD float64 `json:"cost_usd"`
	// CopilotCostUSD is the share of CostUSD recorded by format=copilot
	// profiles. Copilot bills in AI credits at 1 credit = $0.01, so the UI
	// derives a credit figure from this; the ledger itself stays in USD.
	CopilotCostUSD   float64 `json:"copilot_cost_usd"`
	Calls            int64   `json:"calls"`
	Tasks            int64   `json:"tasks"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
}

type CostModelRow struct {
	Model            string  `json:"model"`
	Calls            int64   `json:"calls"`
	Tasks            int64   `json:"tasks"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	// Copilot marks a model whose spend came from a format=copilot profile;
	// CopilotCostUSD is that share of CostUSD.
	Copilot        bool    `json:"copilot"`
	CopilotCostUSD float64 `json:"copilot_cost_usd"`
}

type CostProjectRow struct {
	ProjectID   int64   `json:"project_id"`
	ProjectName string  `json:"project_name"`
	ClientID    int64   `json:"client_id"`
	ClientName  string  `json:"client_name"`
	Calls       int64   `json:"calls"`
	Tasks       int64   `json:"tasks"`
	Tokens      int64   `json:"tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type CostClientRow struct {
	ClientID   int64   `json:"client_id"`
	ClientName string  `json:"client_name"`
	Projects   int64   `json:"projects"`
	Calls      int64   `json:"calls"`
	Tasks      int64   `json:"tasks"`
	Tokens     int64   `json:"tokens"`
	CostUSD    float64 `json:"cost_usd"`
}

type CostCompanyRow struct {
	CompanyID   int64   `json:"company_id"`
	CompanyName string  `json:"company_name"`
	Calls       int64   `json:"calls"`
	Tasks       int64   `json:"tasks"`
	Tokens      int64   `json:"tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type CostActivityRow struct {
	Worker  string  `json:"worker"`
	Calls   int64   `json:"calls"`
	Tasks   int64   `json:"tasks"`
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"cost_usd"`
}

type CostDayRow struct {
	Date    string  `json:"date"`
	Calls   int64   `json:"calls"`
	Tokens  int64   `json:"tokens"`
	CostUSD float64 `json:"cost_usd"`
}

type CostActivityItem struct {
	TS               string  `json:"ts"`
	TaskID           string  `json:"task_id"`
	ProjectID        int64   `json:"project_id"`
	ProjectName      string  `json:"project_name"`
	ClientID         int64   `json:"client_id"`
	ClientName       string  `json:"client_name"`
	CompanyID        int64   `json:"company_id"`
	CompanyName      string  `json:"company_name"`
	Model            string  `json:"model"`
	ProfileName      string  `json:"profile_name"`
	Worker           string  `json:"worker"`
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

// costedUsageCTE is shared by every aggregate below so model, project, client,
// company and activity views observe the same rows, price join and cost math.
// The $1 parameter is the rolling window in days; 0 means all time.
const costedUsageCTE = `
WITH priced AS (
    SELECT DISTINCT ON (name)
           name,
           format,
           COALESCE(price_input_per_m, 0)      AS price_input_per_m,
           COALESCE(price_output_per_m, 0)     AS price_output_per_m,
           COALESCE(price_cache_read_per_m, 0) AS price_cache_read_per_m,
           COALESCE(price_cache_write_per_m, 0) AS price_cache_write_per_m
    FROM llm_profiles
    ORDER BY name, id
), copilot_tiers AS (
    -- GitHub Copilot's long-context rows. Joined only when a copilot profile
    -- still bills at the published base rate for a tiered model and the call's
    -- input tokens reached the threshold, so a custom price keeps its own rate.
    SELECT * FROM (VALUES` + copilotTierValues + `) AS t(model_key, threshold, base_input, base_cached, base_cache_write, base_output, long_input, long_cached, long_cache_write, long_output)
), costed AS (
    SELECT u.id,
           u.ts,
           COALESCE(u.task_id, '') AS task_id,
           COALESCE(NULLIF(u.worker, ''), 'unknown') AS worker,
           COALESCE(NULLIF(u.model, ''), 'unknown') AS model,
           COALESCE(u.profile_name, '') AS profile_name,
           -- Copilot rows are billed in AI credits (1 credit = $0.01); the flag
           -- lets the Costs view report credits only for that profile's usage
           -- instead of implying every dollar is a Copilot charge.
           (pr.format = 'copilot') AS copilot,
           GREATEST(u.input_tokens, 0)::bigint AS input_tokens,
           GREATEST(u.output_tokens, 0)::bigint AS output_tokens,
           GREATEST(u.cache_read, 0)::bigint AS cache_read,
           GREATEST(u.cache_write, 0)::bigint AS cache_write,
           COALESCE(t.project_id, 0) AS project_id,
           COALESCE(p.name, '') AS project_name,
           COALESCE(p.kind, '') AS project_kind,
           COALESCE(p.client_id, 0) AS client_id,
           COALESCE(c.name, '') AS client_name,
           COALESCE(p.company_id, 0) AS company_id,
           COALESCE(co.name, '') AS company_name,
           (
               GREATEST(u.input_tokens - GREATEST(u.cache_read, 0) - GREATEST(u.cache_write, 0), 0)::numeric
                 * CASE WHEN ct.threshold IS NOT NULL THEN ct.long_input ELSE COALESCE(pr.price_input_per_m, 0) END
             + GREATEST(u.output_tokens, 0)::numeric
                 * CASE WHEN ct.threshold IS NOT NULL THEN ct.long_output ELSE COALESCE(pr.price_output_per_m, 0) END
             + GREATEST(u.cache_read, 0)::numeric
                 * CASE WHEN ct.threshold IS NOT NULL THEN ct.long_cached ELSE COALESCE(pr.price_cache_read_per_m, 0) END
             + GREATEST(u.cache_write, 0)::numeric
                 * CASE WHEN ct.threshold IS NOT NULL THEN ct.long_cache_write ELSE COALESCE(pr.price_cache_write_per_m, 0) END
           ) / 1000000.0 AS cost_usd
    FROM llm_usage u
    LEFT JOIN tasks t ON t.id::text = u.task_id
    LEFT JOIN projects p ON p.id = t.project_id
    LEFT JOIN clients c ON c.id = p.client_id
    LEFT JOIN companies co ON co.id = p.company_id
    LEFT JOIN priced pr ON pr.name = u.profile_name
    LEFT JOIN copilot_tiers ct
           ON pr.format = 'copilot'
          AND ct.model_key = regexp_replace(lower(COALESCE(u.model, '')), '[^a-z0-9]', '', 'g')
          AND COALESCE(pr.price_input_per_m, 0) = ct.base_input
          AND COALESCE(pr.price_output_per_m, 0) = ct.base_output
          AND COALESCE(pr.price_cache_read_per_m, 0) = ct.base_cached
          AND COALESCE(pr.price_cache_write_per_m, 0) = ct.base_cache_write
          AND GREATEST(u.input_tokens, 0) >= ct.threshold
    WHERE $1::int = 0 OR u.ts >= now() - ($1::int * interval '1 day')
)
`

// CostSummary aggregates the live llm_usage ledger. It intentionally does not
// read project/client names from anything except the tasks row, so a task that
// was hard-deleted remains visible only as unattributed spend. Bounty-workspace
// projects are included while the Bounty feature is enabled; when it is off they
// stay out of the main Costs view (the program page can still show old spend).
func (d *DB) CostSummary(ctx context.Context, days int) (*CostSummary, error) {
	if days < 0 || days > 3650 {
		days = 0
	}
	tx, err := d.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	out := &CostSummary{Days: days, Currency: "USD"}
	costKindFilter := "TRUE"
	if !BountyEnabled() {
		costKindFilter = "project_kind <> 'bounty'"
	}
	if err := tx.QueryRowContext(ctx, costedUsageCTE+`
SELECT COALESCE(SUM(cost_usd), 0)::float8,
       COUNT(*),
       COUNT(DISTINCT NULLIF(task_id, '')),
       COALESCE(SUM(input_tokens), 0),
       COALESCE(SUM(output_tokens), 0),
       COALESCE(SUM(cache_read), 0),
       COALESCE(SUM(cache_write), 0),
       COALESCE(SUM(cost_usd) FILTER (WHERE copilot), 0)::float8
FROM costed WHERE `+costKindFilter, days).Scan(&out.Total.CostUSD, &out.Total.Calls, &out.Total.Tasks,
		&out.Total.InputTokens, &out.Total.OutputTokens, &out.Total.CacheReadTokens, &out.Total.CacheWriteTokens,
		&out.Total.CopilotCostUSD); err != nil {
		return nil, fmt.Errorf("cost total: %w", err)
	}

	if out.ByModel, err = queryCostRows[CostModelRow](ctx, tx, days, `
SELECT model,
       COUNT(*) AS calls,
       COUNT(DISTINCT NULLIF(task_id, '')) AS tasks,
       COALESCE(SUM(input_tokens), 0)::bigint,
       COALESCE(SUM(output_tokens), 0)::bigint,
       COALESCE(SUM(cache_read), 0)::bigint,
       COALESCE(SUM(cache_write), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8,
       COALESCE(bool_or(copilot), false),
       COALESCE(SUM(cost_usd) FILTER (WHERE copilot), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY model
ORDER BY SUM(cost_usd) DESC, model`, func(row *CostModelRow, scan func(...any) error) error {
		return scan(&row.Model, &row.Calls, &row.Tasks, &row.InputTokens, &row.OutputTokens,
			&row.CacheReadTokens, &row.CacheWriteTokens, &row.CostUSD, &row.Copilot, &row.CopilotCostUSD)
	}); err != nil {
		return nil, err
	}

	if out.ByProject, err = queryCostRows[CostProjectRow](ctx, tx, days, `
SELECT project_id,
       CASE WHEN project_name = '' THEN 'Unassigned project' ELSE project_name END,
       client_id,
       CASE WHEN client_name = '' THEN 'No client' ELSE client_name END,
       COUNT(*) AS calls,
       COUNT(DISTINCT NULLIF(task_id, '')) AS tasks,
       COALESCE(SUM(input_tokens + output_tokens), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY project_id, project_name, client_id, client_name
ORDER BY SUM(cost_usd) DESC, project_name`, func(row *CostProjectRow, scan func(...any) error) error {
		return scan(&row.ProjectID, &row.ProjectName, &row.ClientID, &row.ClientName,
			&row.Calls, &row.Tasks, &row.Tokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if out.ByClient, err = queryCostRows[CostClientRow](ctx, tx, days, `
SELECT client_id,
       CASE WHEN client_name = '' THEN 'No client' ELSE client_name END,
       COUNT(DISTINCT NULLIF(project_id, 0)) AS projects,
       COUNT(*) AS calls,
       COUNT(DISTINCT NULLIF(task_id, '')) AS tasks,
       COALESCE(SUM(input_tokens + output_tokens), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY client_id, client_name
ORDER BY SUM(cost_usd) DESC, client_name`, func(row *CostClientRow, scan func(...any) error) error {
		return scan(&row.ClientID, &row.ClientName, &row.Projects, &row.Calls, &row.Tasks, &row.Tokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if out.ByCompany, err = queryCostRows[CostCompanyRow](ctx, tx, days, `
SELECT company_id,
       CASE WHEN company_name = '' THEN 'No company' ELSE company_name END,
       COUNT(*) AS calls,
       COUNT(DISTINCT NULLIF(task_id, '')) AS tasks,
       COALESCE(SUM(input_tokens + output_tokens), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY company_id, company_name
ORDER BY SUM(cost_usd) DESC, company_name`, func(row *CostCompanyRow, scan func(...any) error) error {
		return scan(&row.CompanyID, &row.CompanyName, &row.Calls, &row.Tasks, &row.Tokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if out.ByActivity, err = queryCostRows[CostActivityRow](ctx, tx, days, `
SELECT worker,
       COUNT(*) AS calls,
       COUNT(DISTINCT NULLIF(task_id, '')) AS tasks,
       COALESCE(SUM(input_tokens + output_tokens), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY worker
ORDER BY SUM(cost_usd) DESC, worker`, func(row *CostActivityRow, scan func(...any) error) error {
		return scan(&row.Worker, &row.Calls, &row.Tasks, &row.Tokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if out.Daily, err = queryCostRows[CostDayRow](ctx, tx, days, `
SELECT to_char(ts AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day,
       COUNT(*) AS calls,
       COALESCE(SUM(input_tokens + output_tokens), 0)::bigint,
       COALESCE(SUM(cost_usd), 0)::float8
FROM costed WHERE `+costKindFilter+`
GROUP BY day
ORDER BY day`, func(row *CostDayRow, scan func(...any) error) error {
		return scan(&row.Date, &row.Calls, &row.Tokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if out.Recent, err = queryCostRows[CostActivityItem](ctx, tx, days, `
SELECT to_char(ts AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
       task_id,
       project_id,
       CASE WHEN project_name = '' THEN 'Unassigned project' ELSE project_name END,
       client_id,
       CASE WHEN client_name = '' THEN 'No client' ELSE client_name END,
       company_id,
       CASE WHEN company_name = '' THEN 'No company' ELSE company_name END,
       model,
       profile_name,
       worker,
       input_tokens,
       output_tokens,
       cache_read,
       cache_write,
       COALESCE(cost_usd, 0)::float8
FROM costed WHERE `+costKindFilter+`
ORDER BY ts DESC
LIMIT 100`, func(row *CostActivityItem, scan func(...any) error) error {
		return scan(&row.TS, &row.TaskID, &row.ProjectID, &row.ProjectName, &row.ClientID, &row.ClientName,
			&row.CompanyID, &row.CompanyName, &row.Model, &row.ProfileName, &row.Worker,
			&row.InputTokens, &row.OutputTokens, &row.CacheReadTokens, &row.CacheWriteTokens, &row.CostUSD)
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func queryCostRows[T any](ctx context.Context, tx *sql.Tx, days int, query string, scanRow func(*T, func(...any) error) error) ([]T, error) {
	rows, err := tx.QueryContext(ctx, costedUsageCTE+query, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		var item T
		if err := scanRow(&item, rows.Scan); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// TaskCostsAll returns the priced llm_usage spend of every task, keyed by the
// task id (llm_usage.task_id is the task's text id). It uses the same
// costedUsageCTE as CostSummary, so per-model rates and cache pricing match.
func (d *DB) TaskCostsAll(ctx context.Context) (map[string]float64, error) {
	rows, err := d.QueryContext(ctx, costedUsageCTE+`
SELECT task_id, COALESCE(SUM(cost_usd), 0)::float8 FROM costed
WHERE task_id <> '' GROUP BY task_id`, 0)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var id string
		var c float64
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}
