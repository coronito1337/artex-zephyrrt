package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// OOB/reverse-shell defaults. There is a single callback path: the project's
// OOB node. The old `oob_config` blob carried a `provider` field (never read),
// a `node_id` (never read), and a `shell_mode: "custom"` endpoint path that
// bypassed probe minting and produced unattributable, unreachable callbacks.
// Unknown fields in an existing settings row are ignored by json.Unmarshal,
// so legacy rows parse cleanly.
const settingOOBConfig = "oob_config"

type oobConfigValue struct {
	// ShellPort is retained for UI compatibility only; the actual interactive
	// ports come from the OOB node's listeners.
	ShellPort int `json:"shell_port"`
}

func defaultOOBConfig() oobConfigValue {
	return oobConfigValue{ShellPort: 4444}
}

func (c *oobConfigValue) normalize() {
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
