package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

// ngrokAgentConfig renders the ngrok v3 agent config for one node. Both tunnels
// live in one agent session: the HTTP tunnel fronts the OOB callback listener,
// the TCP tunnel fronts the interactive reverse-shell listener.
func ngrokAgentConfig(tr *ngrokTransport, token string) string {
	var b strings.Builder
	b.WriteString("version: \"3\"\n")
	b.WriteString("agent:\n")
	b.WriteString("  authtoken: " + yamlQuote(token) + "\n")
	b.WriteString(fmt.Sprintf("  web_addr: 127.0.0.1:%d\n", tr.InspectPort))
	b.WriteString("tunnels:\n")
	b.WriteString("  oob-http:\n")
	b.WriteString("    proto: http\n")
	b.WriteString(fmt.Sprintf("    addr: 127.0.0.1:%d\n", tr.HTTPPort))
	if tr.CustomDomain != "" {
		b.WriteString("    domain: " + yamlQuote(tr.CustomDomain) + "\n")
	}
	if tr.Region != "" {
		b.WriteString("    region: " + yamlQuote(tr.Region) + "\n")
	}
	if tr.TCPEnabled {
		b.WriteString("  oob-tcp:\n")
		b.WriteString("    proto: tcp\n")
		b.WriteString(fmt.Sprintf("    addr: 127.0.0.1:%d\n", tr.TCPPort))
	}
	return b.String()
}

func yamlQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// startAgent launches the ngrok agent as a child process of ctx and waits for
// the local inspect API to report the public URLs, which are written back to
// the node's capabilities.
func (sv *ngrokSupervisor) startAgent(ctx context.Context, node *db.OOBNode, tr *ngrokTransport, dataDir, token string, nodeCtx context.Context) error {
	cfgPath := filepath.Join(dataDir, "ngrok.yml")
	if err := os.WriteFile(cfgPath, []byte(ngrokAgentConfig(tr, token)), 0o600); err != nil {
		return err
	}
	bin := ngrokBinary()
	if _, err := os.Stat(bin); err != nil {
		if p, lerr := exec.LookPath("ngrok"); lerr == nil {
			bin = p
		} else {
			return fmt.Errorf("ngrok agent binary not found (set ARTEX_NGROK_BIN or install ngrok): %w", err)
		}
	}
	logPath := filepath.Join(dataDir, "ngrok.log")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(nodeCtx, bin, "start", "--all", "--config", cfgPath, "--log", "stdout", "--log-format", "json")
	cmd.Env = append(os.Environ(), "NGROK_DISABLE_UPDATE=true")
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return fmt.Errorf("start ngrok agent: %w", err)
	}
	go func() {
		_ = cmd.Wait()
		_ = logf.Close()
	}()
	// Wait for the inspect API to report the tunnels.
	caps, err := sv.discoverTunnels(nodeCtx, tr, node.ID)
	if err != nil {
		// The agent may still be reconnecting, so keep it running, but record WHY
		// no tunnel appeared. It goes into capabilities as well as last_error:
		// the 2s node poller treats the loopback artex-oob as healthy and would
		// otherwise overwrite last_error with a clean "online", hiding a rejected
		// authtoken behind a node that looks fine.
		msg := err.Error()
		if reason := ngrokLogReason(dataDir); reason != "" {
			msg = reason
		}
		bad := ngrokCapabilities{AuthRequired: true, Error: msg}
		if raw, merr := json.Marshal(bad); merr == nil {
			_ = sv.m.pg.SetOOBNodeCapabilities(ctx, node.ID, raw)
		}
		_ = sv.m.pg.SetOOBNodeHealth(ctx, node.ID, "degraded", "", "", msg)
		return nil
	}
	raw, _ := json.Marshal(caps)
	_ = sv.m.pg.SetOOBNodeCapabilities(ctx, node.ID, raw)
	_ = sv.m.pg.SetOOBNodeHealth(ctx, node.ID, "online", "", "", "")
	return nil
}

// ngrokLogReason reads the agent's own log for a terminal startup error and
// returns ngrok's human-readable explanation (for example ERR_NGROK_107,
// "the authtoken you specified is properly formed, but it is invalid").
// "inspect API returned 404" says nothing to an operator; this does.
func ngrokLogReason(dataDir string) string {
	b, err := os.ReadFile(filepath.Join(dataDir, "ngrok.log"))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(b), "\n")
	var code, detail string
	for _, ln := range lines {
		var rec struct {
			Msg string `json:"msg"`
			Err string `json:"err"`
		}
		if json.Unmarshal([]byte(ln), &rec) != nil {
			continue
		}
		blob := rec.Err
		if blob == "" {
			blob = rec.Msg
		}
		if blob == "" {
			continue
		}
		if c := ngrokErrCode.FindString(blob); c != "" {
			code = c
		}
		if strings.Contains(blob, "authentication failed") {
			// First sentence is the meaningful part.
			s := strings.TrimSpace(strings.SplitN(blob, "\n", 2)[0])
			s = strings.TrimPrefix(s, "authentication failed: ")
			if s != "" {
				detail = s
			}
		}
	}
	switch {
	case detail != "" && code != "":
		return fmt.Sprintf("ngrok rejected the authtoken (%s): %s", code, detail)
	case detail != "":
		return "ngrok rejected the authtoken: " + detail
	case code != "":
		return "ngrok agent failed with " + code
	}
	return ""
}

var ngrokErrCode = regexp.MustCompile(`ERR_NGROK_[0-9]+`)

// ngrokTunnelsResp is the inspect API response at /api/tunnels.
type ngrokTunnelsResp struct {
	Tunnels []struct {
		Name      string `json:"name"`
		PublicURL string `json:"public_url"`
		Proto     string `json:"proto"`
		Config    struct {
			Addr string `json:"addr"`
		} `json:"config"`
	} `json:"tunnels"`
}

// discoverTunnels polls the agent's inspect API until both tunnels report a
// public URL (or the timeout elapses) and returns the derived capabilities.
func (sv *ngrokSupervisor) discoverTunnels(ctx context.Context, tr *ngrokTransport, nodeID int64) (ngrokCapabilities, error) {
	inspect := fmt.Sprintf("http://127.0.0.1:%d/api/tunnels", tr.InspectPort)
	deadline := time.Now().Add(15 * time.Second)
	var lastErr error
	for {
		if ctx.Err() != nil {
			return ngrokCapabilities{}, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, inspect, nil)
		if err != nil {
			return ngrokCapabilities{}, err
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if rerr != nil {
				lastErr = fmt.Errorf("read inspect API: %w", rerr)
			} else if resp.StatusCode == 200 {
				var out ngrokTunnelsResp
				if jerr := json.Unmarshal(body, &out); jerr != nil {
					lastErr = fmt.Errorf("decode inspect API: %w", jerr)
				} else if len(out.Tunnels) > 0 {
					caps := ngrokCapabilities{AuthRequired: true}
					for _, t := range out.Tunnels {
						switch t.Proto {
						case "https", "http":
							if caps.PublicURL == "" {
								caps.PublicURL = t.PublicURL
								if h := hostOfURL(t.PublicURL); h != "" {
									caps.PublicHost = h
								}
							}
						case "tcp":
							if caps.TCPHost == "" {
								h, p, _ := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(t.PublicURL, "tcp://"), "tls://"))
								caps.TCPHost = h
								if n, perr := strconv.Atoi(p); perr == nil && n > 0 {
									caps.TCPPort = n
								}
							}
						}
					}
					if caps.PublicURL != "" || caps.TCPHost != "" {
						caps.InspectURL = fmt.Sprintf("http://127.0.0.1:%d", tr.InspectPort)
						return caps, nil
					}
				}
			}
			lastErr = fmt.Errorf("inspect API returned %d", resp.StatusCode)
		}
		if time.Now().After(deadline) {
			if lastErr == nil {
				lastErr = fmt.Errorf("no ngrok tunnel reported")
			}
			return ngrokCapabilities{}, lastErr
		}
		select {
		case <-ctx.Done():
			return ngrokCapabilities{}, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func hostOfURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if i := strings.IndexByte(raw, '/'); i >= 0 {
		raw = raw[:i]
	}
	if h, _, err := net.SplitHostPort(raw); err == nil {
		return h
	}
	return raw
}
