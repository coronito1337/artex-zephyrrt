package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// Reverse shells are owned by the task that sends the stager: a task-scoped
// probe carries the callback token, the node attributes the session back to
// that probe/task, and the task can read its own session metadata. The operator
// still attaches the console (agents never type into a shell).

// taskReverseShellPort is one enabled interactive listener a stager can target.
type taskReverseShellPort struct {
	Port        int    `json:"port"`
	Transport   string `json:"transport"`
	Mode        string `json:"mode"`
	TLS         bool   `json:"tls"`
	Status      string `json:"status"`
	PublicHost  string `json:"public_host,omitempty"`
	PublicPort  int    `json:"public_port,omitempty"`
	Interactive bool   `json:"interactive"`
}

// taskReverseShellInfo is the task-owned reverse-shell endpoint plus its sessions.
type taskReverseShellInfo struct {
	TaskID         int64                  `json:"task_id"`
	ProjectID      int64                  `json:"project_id"`
	Provisioned    bool                   `json:"provisioned"`
	ProbeID        string                 `json:"probe_id,omitempty"`
	Label          string                 `json:"label,omitempty"`
	EndpointDomain string                 `json:"endpoint_domain,omitempty"`
	CallbackDomain string                 `json:"callback_domain,omitempty"`
	Host           string                 `json:"host,omitempty"`
	HostNote       string                 `json:"host_note,omitempty"`
	Token          string                 `json:"token,omitempty"`
	Sentinel       string                 `json:"sentinel,omitempty"`
	Ports          []taskReverseShellPort `json:"ports"`
	Sessions       []*db.OOBShellSession  `json:"sessions"`
	Reason         string                 `json:"reason,omitempty"`
	Hint           string                 `json:"hint,omitempty"`
}

var (
	errTaskNoProject      = errors.New("task is not attached to a project; attach it before using a reverse shell")
	errTaskProjectClosed  = errors.New("project is closed or archived; cannot provision a reverse shell")
	errNoOOBEndpoint      = errors.New("project has no active OOB endpoint; create one first")
	errNoReverseShellPort = errors.New("no enabled interactive TCP/TLS listener on the project's OOB node")
)

// resolveTaskShellTarget finds the project's active OOB endpoint and the
// interactive listeners a reverse shell can call back to.
func (s *Server) resolveTaskShellTarget(ctx context.Context, projectID int64) (*db.OOBEndpoint, *db.OOBNode, []taskReverseShellPort, error) {
	pg := s.m.pg
	eps, err := pg.ListOOBEndpoints(ctx, projectID)
	if err != nil {
		return nil, nil, nil, err
	}
	var ep *db.OOBEndpoint
	for _, e := range eps {
		if e.Status == "active" {
			ep = e
			break
		}
	}
	if ep == nil {
		return nil, nil, nil, errNoOOBEndpoint
	}
	node, err := pg.GetOOBNode(ctx, ep.NodeID)
	if err != nil {
		return nil, nil, nil, err
	}
	var ports []taskReverseShellPort
	if node.Kind == "ngrok" {
		// For ngrok nodes, get TCP endpoint from capabilities
		var caps struct {
			TCPHost string `json:"tcp_host"`
			TCPPort int    `json:"tcp_port"`
		}
		if len(node.Capabilities) > 0 {
			_ = json.Unmarshal(node.Capabilities, &caps)
		}
		if caps.TCPHost == "" || caps.TCPPort == 0 {
			return ep, node, ports, errors.New("reverse shell needs an ngrok login (authtoken) and a TCP tunnel")
		}
		// Build ports from the node's interactive listener but report the PUBLIC port
		// The listener port is local, we need to report the public ngrok port
		listeners, err := pg.ListOOBListeners(ctx, node.ID)
		if err != nil {
			return ep, node, ports, err
		}
		var interactivePort int
		for _, l := range listeners {
			if l.Enabled && l.Interactive && l.Transport == "tcp" {
				interactivePort = l.Port
				break
			}
		}
		if interactivePort == 0 {
			interactivePort = caps.TCPPort // fallback to public port
		}
		ports = []taskReverseShellPort{{
			Port:        caps.TCPPort,
			Transport:   "tcp",
			Mode:        "raw_tcp",
			TLS:         false,
			Status:      "listening",
			PublicHost:  caps.TCPHost,
			PublicPort:  caps.TCPPort,
			Interactive: true,
		}}
	} else if node.Kind == "artex_node" {
		listeners, err := pg.ListOOBListeners(ctx, node.ID)
		if err != nil {
			return ep, node, nil, err
		}
		for _, l := range listeners {
			if !l.Enabled || !l.Interactive || l.Transport != "tcp" {
				continue
			}
			if l.Mode != "raw_tcp" && l.Mode != "tls" {
				continue
			}
			ports = append(ports, taskReverseShellPort{
				Port: l.Port, Transport: l.Transport, Mode: l.Mode, TLS: l.TLS, Status: l.Status,
			})
		}
	} else {
		return ep, node, ports, errNoReverseShellPort
	}
	if len(ports) == 0 {
		return ep, node, ports, errNoReverseShellPort
	}
	return ep, node, ports, nil
}

// buildTaskReverseShellInfo assembles the task-owned endpoint. When create is
// true and no active reverse-shell probe exists, it provisions one bound to the
// task so the node can attribute the callback without an operator claim.
func (s *Server) buildTaskReverseShellInfo(ctx context.Context, taskID int64, create bool) (*taskReverseShellInfo, error) {
	pg := s.m.pg
	if pg == nil {
		return nil, errors.New("database unavailable")
	}
	pid, err := pg.TaskProjectID(ctx, taskID)
	if err != nil {
		if strings.Contains(err.Error(), "not attached to a project") {
			return &taskReverseShellInfo{
				TaskID: taskID, Ports: []taskReverseShellPort{}, Sessions: []*db.OOBShellSession{},
				Reason: errTaskNoProject.Error(),
			}, nil
		}
		return nil, err
	}
	proj, err := pg.GetProject(ctx, pid)
	if err != nil {
		return nil, err
	}
	info := &taskReverseShellInfo{
		TaskID: taskID, ProjectID: pid,
		Ports: []taskReverseShellPort{}, Sessions: []*db.OOBShellSession{},
	}
	if proj.Status == "archived" || proj.EngagementStage == "closed" {
		info.Reason = errTaskProjectClosed.Error()
		return info, nil
	}


	probe, perr := pg.GetActiveTaskProbe(ctx, pid, taskID, "reverse_shell")
	if perr != nil && !errors.Is(perr, db.ErrNotFound) {
		return nil, perr
	}

	ep, node, ports, terr := s.resolveTaskShellTarget(ctx, pid)
	if terr != nil && probe == nil {
		info.Reason = terr.Error()
		if ep != nil {
			info.EndpointDomain = ep.Domain
		}
		if node != nil {
			info.Host = nodePublicHost(node)
		}
		return info, nil
	}
	info.Ports = ports
	if ep != nil {
		info.EndpointDomain = ep.Domain
	}
	if node != nil && node.Kind == "ngrok" {
		var caps ngrokCapabilities
		_ = json.Unmarshal(node.Capabilities, &caps)
		info.Host = caps.TCPHost
	} else if node != nil && nodePublicHost(node) != "" {
		info.Host = nodePublicHost(node)
	} else if ep != nil {
		info.Host = ep.Domain
	}

	if probe == nil && create {
		token, err := mintOOBToken()
		if err != nil {
			return nil, err
		}
		services := make([]map[string]any, 0, len(ports))
		for _, p := range ports {
			services = append(services, map[string]any{
				"port": p.Port, "transport": p.Transport, "mode": p.Mode,
				"tls": p.TLS, "interactive": true, "status": p.Status,
			})
		}
		svcRaw, _ := json.Marshal(services)
		expires := time.Now().UTC().Add(7 * 24 * time.Hour)
		probe, err = pg.CreateProbe(ctx, &db.OOBProbe{
			ID: strUUID(), ProjectID: pid, EndpointID: ep.ID, TaskID: &taskID,
			Label:            fmt.Sprintf("task-%d reverse shell", taskID),
			PayloadClass:     "reverse_shell",
			CallbackDomain:   token + "." + ep.Domain,
			CallbackServices: svcRaw,
			ExpiresAt:        &expires,
		}, token)
		if err != nil {
			return nil, err
		}
		s.m.registerProbeToken(token, taskID, 0, probe.Label)
	}

	if probe != nil {
		info.Provisioned = true
		info.ProbeID = probe.ID
		info.Label = probe.Label
		info.CallbackDomain = probe.CallbackDomain
		tok := probe.CallbackDomain
		if i := strings.IndexByte(tok, '.'); i > 0 {
			tok = tok[:i]
		}
		info.Token = tok
		info.Sentinel = "OOB1:" + tok
		if i := strings.IndexByte(probe.CallbackDomain, '.'); i >= 0 {
			info.EndpointDomain = probe.CallbackDomain[i+1:]
		}
		if info.Host == "" {
			info.Host = info.EndpointDomain
		}
		if len(info.Ports) == 0 {
			info.Ports = portsFromServices(probe.CallbackServices)
		}
	}

	info.Sessions, _ = pg.ListShellSessionsByTask(ctx, pid, taskID, 100)
	if info.Provisioned {
		info.HostNote = reverseShellHostNote(info.Host)
		info.Hint = reverseShellHint(info)
	}
	return info, nil
}

// reverseShellHostNote explains when the callback host is not generally
// reachable from a remote target. It is advisory only; the operator owns the
// node's public host configuration.
func reverseShellHostNote(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	switch {
	case h == "":
		return "no callback host is configured; set the OOB node's public host"
	case h == "127.0.0.1" || h == "::1" || h == "localhost":
		return "loopback address; only reachable when the target runs on the same host as the OOB node"
	case strings.HasSuffix(h, ".local") || !strings.Contains(h, "."):
		return "internal name; targets may not resolve it — set the node's public host to a reachable address"
	}
	return ""
}

func portsFromServices(raw json.RawMessage) []taskReverseShellPort {
	out := []taskReverseShellPort{}
	var rows []struct {
		Port        int    `json:"port"`
		Transport   string `json:"transport"`
		Mode        string `json:"mode"`
		TLS         bool   `json:"tls"`
		Interactive bool   `json:"interactive"`
		Status      string `json:"status"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return out
	}
	for _, r := range rows {
		if !r.Interactive || r.Transport != "tcp" {
			continue
		}
		out = append(out, taskReverseShellPort{
			Port: r.Port, Transport: r.Transport, Mode: r.Mode, TLS: r.TLS, Status: r.Status,
		})
	}
	return out
}

func reverseShellHint(info *taskReverseShellInfo) string {
	if info == nil || !info.Provisioned {
		return ""
	}
	var b strings.Builder
	if len(info.Ports) > 0 {
		b.WriteString("Interactive listeners: ")
		for i, p := range info.Ports {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s:%d (%s", info.Host, p.Port, p.Mode)
			if p.TLS {
				b.WriteString(", tls")
			}
			b.WriteString(")")
		}
		b.WriteString(". ")
	}
	b.WriteString("Attribute the session by sending the sentinel ")
	b.WriteString(info.Sentinel)
	b.WriteString(" as the first line on a raw TCP stager; for a TLS stager use SNI ")
	b.WriteString(info.CallbackDomain)
	b.WriteString(". The node binds the session to this task automatically; the operator attaches the console.")
	if info.HostNote != "" {
		b.WriteString(" Note: ")
		b.WriteString(info.HostNote)
		b.WriteString(".")
	}
	return b.String()
}

// pgTaskReverseShell exposes the task-owned endpoint to the UI. GET is
// read-only; POST provisions the probe if needed.
func (s *Server) pgTaskReverseShell(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	info, err := s.buildTaskReverseShellInfo(r.Context(), id, r.Method == http.MethodPost)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeErr(w, 404, "task not found")
		case errors.Is(err, errTaskNoProject), errors.Is(err, errTaskProjectClosed):
			writeErr(w, 409, err.Error())
		default:
			writeErr(w, 500, err.Error())
		}
		return
	}
	if r.Method == http.MethodPost && info.Provisioned {
		pid := info.ProjectID
		actor, _ := requestActor(r)
		_ = s.m.pg.AddProjectAudit(r.Context(), &pid, actor, "reverse_shell.ensure", "probe:"+info.ProbeID, map[string]any{"task_id": info.TaskID})
	}
	writeJSON(w, 200, info)
}

// pgTaskReverseShellSessions lists only the sessions attributed to this task.
func (s *Server) pgTaskReverseShellSessions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return
	}
	pid, err := s.m.pg.TaskProjectID(r.Context(), id)
	if err != nil {
		if strings.Contains(err.Error(), "not attached to a project") {
			writeErr(w, 409, err.Error())
			return
		}
		writeErr(w, 404, "task not found")
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 100)
	out, err := s.m.pg.ListShellSessionsByTask(r.Context(), pid, id, limit)
	if err != nil {
		writePGErr(w, err, "sessions not found")
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": out})
}

// reverseShellTool lets the task that runs the exploit obtain its own callback
// endpoint and read its session metadata. It never accepts shell input.
func (s *Server) reverseShellTool() actool.CoreTool {
	return wrTool("reverse_shell",
		"Get the reverse-shell callback endpoint owned by the current task, or read the metadata of its sessions. get provisions a task-scoped probe when needed and returns host, ports, sentinel token and TLS SNI; sessions lists session state/attribution/bytes without transcript content. Callbacks that use the sentinel or SNI bind to this task automatically. Shell input is operator-only.",
		objSchema(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"get", "sessions"}},
		}, "action"), func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var req struct {
				Action string `json:"action"`
			}
			if len(in) > 0 && json.Unmarshal(in, &req) != nil {
				return actool.Errorf("invalid reverse_shell arguments"), nil
			}
			ri := agent.RunInfoFrom(ctx)
			if ri.TaskID <= 0 {
				return actool.Errorf("reverse_shell requires task context"), nil
			}
			switch strings.ToLower(strings.TrimSpace(req.Action)) {
			case "sessions":
				pid, err := s.m.pg.TaskProjectID(ctx, ri.TaskID)
				if err != nil {
					return actool.Errorf(fmt.Sprintf("reverse_shell: %v", err)), nil
				}
				rows, err := s.m.pg.ListShellSessionsByTask(ctx, pid, ri.TaskID, 100)
				if err != nil {
					return actool.Errorf(fmt.Sprintf("reverse_shell sessions: %v", err)), nil
				}
				return jsonResult(map[string]any{"sessions": rows})
			default:
				info, err := s.buildTaskReverseShellInfo(ctx, ri.TaskID, true)
				if err != nil {
					return actool.Errorf(fmt.Sprintf("reverse_shell: %v", err)), nil
				}
				if !info.Provisioned {
					return actool.Errorf(fmt.Sprintf("reverse_shell unavailable: %s", info.Reason)), nil
				}
				return jsonResult(map[string]any{
					"probe_id": info.ProbeID, "host": info.Host, "host_note": info.HostNote,
					"ports": info.Ports, "callback_domain": info.CallbackDomain,
					"sentinel": info.Sentinel, "hint": info.Hint,
				})
			}
		})
}

func (s *Server) seedReverseShellTool() error {
	t := s.reverseShellTool()
	schema, _ := json.Marshal(t.InputSchema())
	return s.m.pg.SeedTool(t.Name(), t.Description(), schema, json.RawMessage(`["worker","planner","pentest"]`))
}
