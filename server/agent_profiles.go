package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/db"
)

// agentProfileModules is the set of features that can remember a default
// Agent Profile. A module is just a key + label: adopting profiles in a new
// module means adding an entry here and passing its key at task creation.
var agentProfileModules = []struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}{
	{Key: "bounty", Label: "Bug bounty"},
	{Key: "pentest", Label: "Pentest / tasks"},
}

func agentProfileModuleValid(module string) bool {
	for _, m := range agentProfileModules {
		if m.Key == module {
			return true
		}
	}
	return false
}

func writeAgentProfileErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrAgentProfileNotFound):
		writeErr(w, 404, err.Error())
	case errors.Is(err, db.ErrAgentProfileNameConflict):
		writeErr(w, 409, err.Error())
	case errors.Is(err, db.ErrAgentProfileInvalid):
		writeErr(w, 400, err.Error())
	default:
		writeErr(w, 500, err.Error())
	}
}

type agentProfileReq struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Bindings    map[string]*int64 `json:"bindings"`
}

func (s *Server) pgListAgentProfiles(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	profiles, err := pg.ListAgentProfiles()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if profiles == nil {
		profiles = []*db.AgentProfile{}
	}
	writeJSON(w, 200, map[string]any{"profiles": profiles, "modules": agentProfileModules})
}

func (s *Server) pgCreateAgentProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req agentProfileReq
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	profile, err := pg.SaveAgentProfile(r.Context(), 0, db.AgentProfileInput{
		Name: req.Name, Description: req.Description, Bindings: normalBindings(req.Bindings),
	})
	if err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	writeJSON(w, 201, profile)
}

func (s *Server) pgSaveAgentProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "invalid profile id")
		return
	}
	var req agentProfileReq
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	profile, err := pg.SaveAgentProfile(r.Context(), id, db.AgentProfileInput{
		Name: req.Name, Description: req.Description, Bindings: normalBindings(req.Bindings),
	})
	if err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	writeJSON(w, 200, profile)
}

func (s *Server) pgDeleteAgentProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "invalid profile id")
		return
	}
	if err := pg.DeleteAgentProfile(r.Context(), id); err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": id})
}

// pgCaptureAgentProfile stores the current global agent bindings as a new
// profile — the "save current setup" action on the Agent list.
func (s *Server) pgCaptureAgentProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	profile, err := pg.CaptureAgentProfile(r.Context(), req.Name, req.Description)
	if err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	writeJSON(w, 201, profile)
}

// pgApplyAgentProfile writes a profile's bindings to the global agents table.
func (s *Server) pgApplyAgentProfile(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "invalid profile id")
		return
	}
	agents, err := pg.ApplyAgentProfile(r.Context(), id)
	if err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"agents": agentDTOs(agents)})
}

func (s *Server) pgListAgentProfileDefaults(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	defaults, err := pg.AgentProfileDefaults(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"defaults": defaults, "modules": agentProfileModules})
}

func (s *Server) pgSetAgentProfileDefault(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Module    string `json:"module"`
		ProfileID *int64 `json:"profile_id"` // null clears the default
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	module := strings.TrimSpace(req.Module)
	if !agentProfileModuleValid(module) {
		writeErr(w, 400, "unknown module")
		return
	}
	if err := pg.SetAgentProfileDefault(r.Context(), module, req.ProfileID); err != nil {
		writeAgentProfileErr(w, err)
		return
	}
	defaults, err := pg.AgentProfileDefaults(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"defaults": defaults})
}

// resolveAgentProfileForRun validates an optional run-level profile selection.
// apply without a profile is rejected: "make this global" needs a profile.
func (s *Server) resolveAgentProfileForRun(ctx context.Context, id int64, apply bool) error {
	if id <= 0 {
		if apply {
			return errors.New("apply_agent_profile requires agent_profile_id")
		}
		return nil
	}
	if _, err := s.m.pg.GetAgentProfile(id); err != nil {
		return err
	}
	return nil
}

// normalBindings turns a decoded JSON object into the map the DB layer expects,
// dropping nil-map entries that a hand-written client might send as empty keys.
func normalBindings(in map[string]*int64) map[string]*int64 {
	if in == nil {
		return map[string]*int64{}
	}
	out := make(map[string]*int64, len(in))
	for key, id := range in {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[key] = id
	}
	return out
}
