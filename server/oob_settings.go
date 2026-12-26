package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// OOB/reverse-shell defaults. Interactsh is the default OOB testing provider;
// the reverse shell can either use a project OOB node's interactive listener or
// a custom operator-run endpoint.
const settingOOBConfig = "oob_config"

type oobConfigValue struct {
	// Provider is the default OOB testing path: "interactsh" (default) or "node".
	Provider string `json:"provider"`
	// NodeID is the default registered node for new projects/endpoints.
	NodeID int64 `json:"node_id"`
	// ShellMode is "node" (project OOB node listener) or "custom" (operator endpoint).
	ShellMode string `json:"shell_mode"`
	ShellHost string `json:"shell_host"`
	ShellPort int    `json:"shell_port"`
	ShellTLS  bool   `json:"shell_tls"`
	// ShellDomain is an optional SNI/callback domain for the custom endpoint.
	ShellDomain string `json:"shell_domain"`
}

func defaultOOBConfig() oobConfigValue {
	return oobConfigValue{Provider: "interactsh", ShellMode: "node", ShellPort: 4444}
}

func (c *oobConfigValue) normalize() {
	c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	if c.Provider != "node" && c.Provider != "interactsh" {
		c.Provider = "interactsh"
	}
	c.ShellMode = strings.ToLower(strings.TrimSpace(c.ShellMode))
	if c.ShellMode != "custom" && c.ShellMode != "node" {
		c.ShellMode = "node"
	}
	c.ShellHost = strings.TrimSpace(c.ShellHost)
	c.ShellDomain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.ShellDomain), "."))
	if c.ShellPort <= 0 || c.ShellPort > 65535 {
		c.ShellPort = 4444
	}
}

func (s *Server) oobConfig() (oobConfigValue, error) {
	cfg := defaultOOBConfig()
	raw, ok, err := s.m.pg.GetSetting(settingOOBConfig)
	if err != nil {
		return cfg, err
	}
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return defaultOOBConfig(), err
		}
	}
	cfg.normalize()
	return cfg, nil
}

func (s *Server) getOOBSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.oobConfig()
	if err != nil {
		writeErr(w, 500, "cannot read OOB settings")
		return
	}
	writeJSON(w, 200, cfg)
}

func (s *Server) putOOBSettings(w http.ResponseWriter, r *http.Request) {
	var req oobConfigValue
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	req.normalize()
	if req.ShellMode == "custom" {
		if req.ShellHost == "" {
			writeErr(w, 400, "a custom reverse-shell endpoint needs a host")
			return
		}
		if req.ShellPort < 1 || req.ShellPort > 65535 {
			writeErr(w, 400, "reverse-shell port must be between 1 and 65535")
			return
		}
	}
	if req.NodeID < 0 {
		req.NodeID = 0
	}
	raw, err := json.Marshal(req)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if err := s.m.pg.SetSetting(settingOOBConfig, string(raw)); err != nil {
		writeErr(w, 500, "cannot save OOB settings")
		return
	}
	writeJSON(w, 200, req)
}
