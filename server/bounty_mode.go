package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/agent"
)

// withBountyMode attaches the program policy and approved-scope summary to a
// bounty task's planner/worker context. The program is stored beside the task's
// project; a missing program is not fatal (the task still runs under its
// project scope) but the agent loses the program-specific brief.
func (e *Engine) withBountyMode(ctx context.Context, t *Task) context.Context {
	if t == nil || !t.bounty() || e == nil || e.m == nil || e.m.pg == nil || t.ProjectID <= 0 {
		return ctx
	}
	p, err := e.m.pg.GetBountyProgramByProject(ctx, t.ProjectID)
	if err != nil || p == nil {
		return ctx
	}
	policy := agent.BountyPolicy{
		Program:    p.Name,
		Platform:   p.Platform,
		Handle:     p.Handle,
		PolicyText: p.PolicyText,
		ReportOnly: true,
	}
	if len(p.Policy) > 0 {
		var flags struct {
			AutomatedScanning    bool `json:"automated_scanning"`
			BruteForce           bool `json:"brute_force"`
			MaxRequestsPerSecond int  `json:"max_requests_per_second"`
		}
		if json.Unmarshal(p.Policy, &flags) == nil {
			policy.AutomatedScan = flags.AutomatedScanning
			policy.BruteForce = flags.BruteForce
			policy.MaxPerSecond = flags.MaxRequestsPerSecond
		}
	}
	if scope, err := e.m.pg.LatestApprovedBountyScope(ctx, p.ID); err == nil && scope != nil {
		policy.ScopeVersion = "#" + strconv.FormatInt(scope.ID, 10)
		var allow, deny []string
		for _, entry := range scope.Entries {
			v := entry.Value
			if v == "" {
				continue
			}
			if entry.Effect == "deny" {
				policy.DenyCount++
				if len(deny) < 40 {
					deny = append(deny, string(entry.Kind)+" "+v)
				}
			} else {
				policy.AllowCount++
				if len(allow) < 60 {
					allow = append(allow, string(entry.Kind)+" "+v)
				}
			}
		}
		if len(allow) > 0 {
			policy.ScopeSummary = "In scope: " + strings.Join(allow, "; ")
		}
		if len(deny) > 0 {
			if policy.ScopeSummary != "" {
				policy.ScopeSummary += "\n"
			}
			policy.ScopeSummary += "Out of scope (deny): " + strings.Join(deny, "; ")
		}
	}
	return agent.WithBountyMode(ctx, policy)
}
