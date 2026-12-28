package server

import (
	"context"
	"encoding/json"
	"fmt"
	neturl "net/url"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/sandbox"
	actool "github.com/Autumn-27/norma/tool"
)

// projectBrowserCheck enforces a chat project's approved browser scope on every
// browser tool call. Navigation targets must be covered by an approved project
// allow rule (domain, IP/CIDR or exact URL), and a project deny always wins.
// Live reads mean an operator approval or revocation applies to the next call.
func projectBrowserPolicy(pg *db.DB, projectID int64) (*sandbox.EgressPolicy, error) {
	if projectID <= 0 {
		return nil, fmt.Errorf("browser use requires a project")
	}
	grants, err := pg.ProjectEgressGrants(projectID)
	if err != nil {
		return nil, fmt.Errorf("project scope unavailable: %w", err)
	}
	var domains, cidrs []string
	for _, g := range grants {
		switch g.Kind {
		case "domain":
			domains = append(domains, g.Value)
		case "cidr":
			cidrs = append(cidrs, g.Value)
		}
	}
	allow, deny, err := pg.ProjectURLRules(projectID)
	if err != nil {
		return nil, fmt.Errorf("project URL scope unavailable: %w", err)
	}
	allowPrefix, denyPrefix, err := pg.ProjectURLPrefixRules(projectID)
	if err != nil {
		return nil, fmt.Errorf("project URL prefix scope unavailable: %w", err)
	}
	// An exact or prefix URL allow also authorizes its host at the network
	// layer, so the browser can load that page; the path is still checked per
	// navigation.
	for _, raw := range append(append([]string(nil), allow...), allowPrefix...) {
		if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
			domains = append(domains, u.Hostname())
		}
	}
	policy, err := sandbox.NewEgressPolicy(fmt.Sprintf("project-%d", projectID), domains, cidrs, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid project egress policy: %w", err)
	}
	policy.SetURLScope(allow, deny)
	policy.SetURLPrefixScope(allowPrefix, denyPrefix)
	return policy, nil
}

func projectBrowserCheck(pg *db.DB, projectID int64) func(context.Context, string, json.RawMessage) error {
	return func(ctx context.Context, toolName string, raw json.RawMessage) error {
		policy, err := projectBrowserPolicy(pg, projectID)
		if err != nil {
			return err
		}
		for _, u := range extractBrowserInputURLs(toolName, raw) {
			if err := policy.CheckURL(ctx, u); err != nil {
				return fmt.Errorf("outside this project's approved browser scope: %w", err)
			}
		}
		return nil
	}
}

// projectBrowserTool wraps a browser MCP tool (shared or private) with the
// project scope check of a project-bound chat conversation.
type projectBrowserTool struct {
	actool.CoreTool
	check func(context.Context, string, json.RawMessage) error
}

func (t *projectBrowserTool) Call(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	if t.check != nil {
		if err := t.check(ctx, t.Name(), in); err != nil {
			return actool.Errorf(err.Error()), nil
		}
	}
	return t.CoreTool.Call(ctx, in, tc)
}
