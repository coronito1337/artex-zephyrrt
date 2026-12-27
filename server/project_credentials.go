package server

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/notify"
)

// projectCredentialDTO masks the password server-side. An empty password stays
// empty; the stored value is decrypted only inside the DB layer.
func projectCredentialDTO(c db.ProjectCredential) map[string]any {
	pass := c.Password
	if pass != "" {
		pass = notify.MaskedPrefix
	}
	return map[string]any{
		"id": c.ID, "project_id": c.ProjectID, "domain": c.Domain, "username": c.Username,
		"password": pass, "source": c.Source, "status": c.Status, "note": c.Note,
		"created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
	}
}

func (s *Server) pgListProjectCredentials(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	list, err := pg.ProjectCredentials(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "credentials not found")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, projectCredentialDTO(c))
	}
	writeJSON(w, 200, out)
}

func (s *Server) pgAddProjectCredential(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	if _, err := pg.GetProject(r.Context(), id); err != nil {
		writePGErr(w, err, "project not found")
		return
	}
	var req struct {
		Domain   string `json:"domain"`
		Username string `json:"username"`
		Password string `json:"password"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c, err := pg.UpsertProjectCredential(r.Context(), id, db.ProjectCredentialInput{
		Domain: req.Domain, Username: req.Username, Password: req.Password, Source: "user", Note: req.Note,
	})
	if err != nil {
		if errors.Is(err, db.ErrProjectCredentialInvalid) {
			writeErr(w, 400, err.Error())
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, projectCredentialDTO(c))
}

func (s *Server) pgDeleteProjectCredential(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return
	}
	cid, ok := pathInt(r, "cid")
	if !ok {
		writeErr(w, 400, "invalid credential id")
		return
	}
	if err := pg.DeleteProjectCredential(r.Context(), id, cid); err != nil {
		if errors.Is(err, db.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
			writeErr(w, 404, "credential not found")
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}
