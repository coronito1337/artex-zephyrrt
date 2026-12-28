package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	mailx "github.com/Autumn-27/artex/mail"
)

func mailNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func (s *Server) pgListMailboxes(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if workspace != "" {
		var valid bool
		workspace, valid = mailWorkspaceFromString(workspace)
		if !valid {
			writeErr(w, 400, "workspace must be pentest or bounty")
			return
		}
	}
	list, err := s.m.pg.ListMailboxes(r.Context(), userID, workspace)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"mailboxes": list})
}

func (s *Server) mailboxForRequest(w http.ResponseWriter, r *http.Request) (*db.Mailbox, bool) {
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return nil, false
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid mailbox id")
		return nil, false
	}
	mailbox, err := s.m.pg.MailboxForUser(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "mailbox not found")
		return nil, false
	}
	return mailbox, true
}

func (s *Server) pgPatchMailbox(w http.ResponseWriter, r *http.Request) {
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	label := strings.TrimSpace(req.Label)
	if len(label) > 100 {
		writeErr(w, 400, "label is too long")
		return
	}
	if _, err := s.m.pg.ExecContext(r.Context(), `UPDATE mailboxes SET label=$2, updated_at=now() WHERE id=$1 AND owner_user_id=$3`,
		mailbox.ID, label, mailbox.OwnerUserID); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	mailbox.Label = label
	writeJSON(w, 200, mailbox)
}

func (s *Server) pgDeleteMailbox(w http.ResponseWriter, r *http.Request) {
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	if token, err := s.mailboxAccessToken(r.Context(), mailbox, false); err == nil {
		mailx.RevokeBestEffort(r.Context(), mailbox.Provider, token.AccessToken)
	}
	if err := s.m.pg.DeleteMailbox(r.Context(), mailbox.ID, mailbox.OwnerUserID); err != nil {
		writePGErr(w, err, "mailbox not found")
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": true})
}

func (s *Server) pgTestMailbox(w http.ResponseWriter, r *http.Request) {
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	token, err := s.mailboxAccessToken(r.Context(), mailbox, false)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	client, err := mailx.NewClient(mailbox.Provider, token.AccessToken)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	folders, err := client.Folders(r.Context())
	if err != nil {
		_ = s.m.pg.SetMailboxStatus(r.Context(), mailbox.ID, "needs_reauth", err.Error())
		writeErr(w, 502, err.Error())
		return
	}
	_ = s.m.pg.SetMailboxStatus(r.Context(), mailbox.ID, "connected", "")
	writeJSON(w, 200, map[string]any{"ok": true, "email": mailbox.EmailAddress, "folders": len(folders)})
}

func (s *Server) pgMailFolders(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	client, err := s.mailboxClient(r.Context(), mailbox)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	folders, err := client.Folders(r.Context())
	if err != nil {
		s.writeMailErr(w, mailbox, err)
		return
	}
	writeJSON(w, 200, map[string]any{"folders": folders})
}

func (s *Server) pgMailMessages(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page, err := s.mailboxClientPage(r.Context(), mailbox, q.Get("folder"), q.Get("q"), q.Get("cursor"), atoiDefault(q.Get("limit"), 20))
	if err != nil {
		s.writeMailErr(w, mailbox, err)
		return
	}
	writeJSON(w, 200, page)
}

func (s *Server) mailboxClientPage(ctx context.Context, mailbox *db.Mailbox, folder, query, cursor string, limit int) (*mailx.MessagePage, error) {
	client, err := s.mailboxClient(ctx, mailbox)
	if err != nil {
		return nil, err
	}
	return client.ListMessages(ctx, folder, query, cursor, limit)
}

func (s *Server) pgMailMessage(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	messageID := strings.TrimSpace(r.PathValue("messageID"))
	if messageID == "" {
		writeErr(w, 400, "invalid message id")
		return
	}
	client, err := s.mailboxClient(r.Context(), mailbox)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	message, err := client.GetMessage(r.Context(), messageID)
	if err != nil {
		s.writeMailErr(w, mailbox, err)
		return
	}
	writeJSON(w, 200, message)
}

func (s *Server) pgMailAttachment(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	messageID := strings.TrimSpace(r.PathValue("messageID"))
	attachmentID := strings.TrimSpace(r.PathValue("attachmentID"))
	if messageID == "" || attachmentID == "" {
		writeErr(w, 400, "invalid attachment")
		return
	}
	client, err := s.mailboxClient(r.Context(), mailbox)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	data, err := client.DownloadAttachment(r.Context(), messageID, attachmentID)
	if err != nil {
		s.writeMailErr(w, mailbox, err)
		return
	}
	name := filepath.Base(strings.TrimSpace(data.Filename))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "attachment.bin"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data.Data)))
	_, _ = w.Write(data.Data)
}

func (s *Server) pgSendMail(w http.ResponseWriter, r *http.Request) {
	mailbox, ok := s.mailboxForRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		To      []string `json:"to"`
		CC      []string `json:"cc"`
		BCC     []string `json:"bcc"`
		Subject string   `json:"subject"`
		Body    string   `json:"body"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(req.Body) > 2<<20 {
		writeErr(w, 400, "message body is too large")
		return
	}
	if !mailx.HasSend(mailbox.Capabilities) {
		writeErr(w, 400, "this mailbox is connected read-only; reconnect with send permission")
		return
	}
	client, err := s.mailboxClient(r.Context(), mailbox)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	id, err := client.Send(r.Context(), mailx.SendInput{
		To: req.To, CC: req.CC, BCC: req.BCC, Subject: req.Subject, Body: req.Body,
	})
	if err != nil {
		s.writeMailErr(w, mailbox, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message_id": id})
}

func (s *Server) writeMailErr(w http.ResponseWriter, mailbox *db.Mailbox, err error) {
	if errors.Is(err, mailx.ErrUnauthorized) {
		_ = s.m.pg.SetMailboxStatus(context.Background(), mailbox.ID, "needs_reauth", err.Error())
		writeErr(w, 401, "mailbox authorization expired; reconnect it")
		return
	}
	if errors.Is(err, mailx.ErrNotFound) {
		writeErr(w, 404, "mail item not found")
		return
	}
	if errors.Is(err, mailx.ErrAttachmentTooLarge) {
		writeErr(w, 413, err.Error())
		return
	}
	writeErr(w, 502, err.Error())
}

// --- outbox ---

func (s *Server) pgListMailOutbox(w http.ResponseWriter, r *http.Request) {
	mailNoStore(w)
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
	if workspace != "" {
		var valid bool
		workspace, valid = mailWorkspaceFromString(workspace)
		if !valid {
			writeErr(w, 400, "workspace must be pentest or bounty")
			return
		}
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", "pending", "approved", "denied", "sent", "failed":
	default:
		writeErr(w, 400, "invalid outbox status")
		return
	}
	list, err := s.m.pg.ListMailOutbox(r.Context(), userID, workspace, status)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"outbox": list})
}

func (s *Server) pgApproveMailOutbox(w http.ResponseWriter, r *http.Request) {
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid outbox id")
		return
	}
	item, err := s.m.pg.ClaimMailOutbox(r.Context(), id, userID)
	if err != nil {
		writePGErr(w, err, "pending mail request not found")
		return
	}
	mailbox, err := s.m.pg.GetMailbox(r.Context(), item.MailboxID)
	if err != nil || mailbox.OwnerUserID != userID {
		_ = s.m.pg.CompleteMailOutbox(r.Context(), item.ID, "", errors.New("mailbox no longer belongs to this user"))
		writeErr(w, 404, "mailbox not found")
		return
	}
	if !mailx.HasSend(mailbox.Capabilities) {
		sendErr := errors.New("mailbox is read-only; reconnect it with send permission")
		_ = s.m.pg.CompleteMailOutbox(r.Context(), item.ID, "", sendErr)
		writeErr(w, 400, sendErr.Error())
		return
	}
	client, err := s.mailboxClient(r.Context(), mailbox)
	if err != nil {
		_ = s.m.pg.CompleteMailOutbox(r.Context(), item.ID, "", err)
		writeErr(w, 502, err.Error())
		return
	}
	messageID, sendErr := client.Send(r.Context(), mailx.SendInput{
		To: item.To, CC: item.CC, BCC: item.BCC, Subject: item.Subject, Body: item.Body,
	})
	_ = s.m.pg.CompleteMailOutbox(r.Context(), item.ID, messageID, sendErr)
	if sendErr != nil {
		writeErr(w, 502, sendErr.Error())
		return
	}
	updated, _ := s.m.pg.GetMailOutbox(r.Context(), item.ID, userID)
	writeJSON(w, 200, map[string]any{"ok": true, "outbox": updated})
}

func (s *Server) pgDenyMailOutbox(w http.ResponseWriter, r *http.Request) {
	userID, ok := mailUserID(r)
	if !ok {
		writeErr(w, 401, "not signed in")
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid outbox id")
		return
	}
	if err := s.m.pg.DenyMailOutbox(r.Context(), id, userID); err != nil {
		writePGErr(w, err, "pending mail request not found")
		return
	}
	updated, _ := s.m.pg.GetMailOutbox(r.Context(), id, userID)
	writeJSON(w, 200, map[string]any{"ok": true, "outbox": updated})
}

// --- grants ---

func (s *Server) pgGetProjectMailboxes(w http.ResponseWriter, r *http.Request) {
	project, ok := s.projectForMailboxes(w, r)
	if !ok {
		return
	}
	list, err := s.m.pg.ListProjectMailboxes(r.Context(), project.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"mailboxes": list, "workspace": project.Kind})
}

func (s *Server) pgSetProjectMailboxes(w http.ResponseWriter, r *http.Request) {
	project, ok := s.projectForMailboxes(w, r)
	if !ok {
		return
	}
	userID, _ := mailUserID(r)
	grants, ok := s.mailboxGrantsFromRequest(w, r, userID, project.Kind)
	if !ok {
		return
	}
	if err := s.m.pg.SetProjectMailboxes(r.Context(), project.ID, userID, grants); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	list, _ := s.m.pg.ListProjectMailboxes(r.Context(), project.ID)
	writeJSON(w, 200, map[string]any{"mailboxes": list})
}

func (s *Server) pgGetTaskMailboxes(w http.ResponseWriter, r *http.Request) {
	task, project, ok := s.taskForMailboxes(w, r)
	if !ok {
		return
	}
	list, err := s.m.pg.ListTaskMailboxes(r.Context(), task.ID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	effective, _ := s.m.pg.EffectiveTaskMailboxes(r.Context(), task.ID)
	writeJSON(w, 200, map[string]any{"mailboxes": list, "effective": effective, "workspace": project.Kind, "explicit": len(list) > 0})
}

func (s *Server) pgSetTaskMailboxes(w http.ResponseWriter, r *http.Request) {
	task, project, ok := s.taskForMailboxes(w, r)
	if !ok {
		return
	}
	userID, _ := mailUserID(r)
	grants, ok := s.mailboxGrantsFromRequest(w, r, userID, project.Kind)
	if !ok {
		return
	}
	if err := s.m.pg.SetTaskMailboxes(r.Context(), task.ID, userID, grants); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	effective, _ := s.m.pg.EffectiveTaskMailboxes(r.Context(), task.ID)
	writeJSON(w, 200, map[string]any{"effective": effective})
}

func (s *Server) pgGetConversationMailboxes(w http.ResponseWriter, r *http.Request) {
	convID, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid conversation id")
		return
	}
	conv, err := s.m.pg.GetConversation(convID)
	if err != nil || conv == nil {
		writeErr(w, 404, "conversation not found")
		return
	}
	list, err := s.m.pg.ListConversationMailboxes(r.Context(), convID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"mailboxes": list})
}

func (s *Server) pgSetConversationMailboxes(w http.ResponseWriter, r *http.Request) {
	convID, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid conversation id")
		return
	}
	conv, err := s.m.pg.GetConversation(convID)
	if err != nil || conv == nil {
		writeErr(w, 404, "conversation not found")
		return
	}
	userID, _ := mailUserID(r)
	workspace := ""
	if conv.ProjectID != nil {
		if p, err := s.m.pg.GetProject(r.Context(), *conv.ProjectID); err == nil {
			workspace = p.Kind
		}
	}
	grants, ok := s.mailboxGrantsFromRequest(w, r, userID, workspace)
	if !ok {
		return
	}
	if err := s.m.pg.SetConversationMailboxes(r.Context(), convID, userID, grants); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	list, _ := s.m.pg.ListConversationMailboxes(r.Context(), convID)
	writeJSON(w, 200, map[string]any{"mailboxes": list})
}

func (s *Server) projectForMailboxes(w http.ResponseWriter, r *http.Request) (*db.Project, bool) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid project id")
		return nil, false
	}
	project, err := s.m.pg.GetProject(r.Context(), id)
	if err != nil {
		writePGErr(w, err, "project not found")
		return nil, false
	}
	if project.Kind != "pentest" && project.Kind != "bounty" {
		writeErr(w, 400, "project kind is not supported")
		return nil, false
	}
	return project, true
}

func (s *Server) taskForMailboxes(w http.ResponseWriter, r *http.Request) (*db.Task, *db.Project, bool) {
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, 400, "invalid task id")
		return nil, nil, false
	}
	task, err := s.m.pg.GetTask(id)
	if err != nil {
		writePGErr(w, err, "task not found")
		return nil, nil, false
	}
	project, err := s.m.pg.GetProject(r.Context(), task.ProjectID)
	if err != nil {
		writePGErr(w, err, "project not found")
		return nil, nil, false
	}
	return task, project, true
}

func (s *Server) mailboxGrantsFromRequest(w http.ResponseWriter, r *http.Request, userID int64, workspace string) ([]db.MailboxGrant, bool) {
	var req struct {
		Mailboxes []db.MailboxGrant `json:"mailboxes"`
	}
	if err := decode(w, r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return nil, false
	}
	seen := map[int64]bool{}
	out := make([]db.MailboxGrant, 0, len(req.Mailboxes))
	for _, grant := range req.Mailboxes {
		if grant.MailboxID <= 0 || seen[grant.MailboxID] {
			continue
		}
		seen[grant.MailboxID] = true
		mailbox, err := s.m.pg.MailboxForUser(r.Context(), grant.MailboxID, userID)
		if err != nil {
			writeErr(w, 400, "mailbox is not available to this user")
			return nil, false
		}
		if workspace != "" && mailbox.Workspace != workspace {
			writeErr(w, 400, "mailbox belongs to the other workspace")
			return nil, false
		}
		if grant.AllowSend && !mailx.HasSend(mailbox.Capabilities) {
			writeErr(w, 400, "mailbox is read-only; reconnect it with send permission before allowing agent send")
			return nil, false
		}
		out = append(out, grant)
	}
	return out, true
}

// mailboxAccessToken returns a usable token bundle, refreshing it when needed.
func (s *Server) mailboxAccessToken(ctx context.Context, mailbox *db.Mailbox, force bool) (*mailx.Token, error) {
	read := func() (*mailx.Token, error) {
		raw, err := s.m.pg.GetBlob(ctx, mailbox.TokenRef)
		if err != nil {
			return nil, err
		}
		var token mailx.Token
		if err := json.Unmarshal(raw, &token); err != nil {
			return nil, fmt.Errorf("decode mailbox token: %w", err)
		}
		return &token, nil
	}
	token, err := read()
	if err != nil {
		return nil, err
	}
	cfg, _, configured := mailProviderConfig(ctx, s.m.pg, mailbox.Provider)
	if !configured {
		return nil, errors.New("OAuth client is no longer configured for " + mailbox.Provider)
	}
	if !force && !token.Expired(time.Now()) {
		return token, nil
	}
	s.mailTokenMu.Lock()
	defer s.mailTokenMu.Unlock()
	// Another request may have refreshed while this one waited.
	token, err = read()
	if err != nil {
		return nil, err
	}
	if !force && !token.Expired(time.Now()) {
		return token, nil
	}
	refreshed, err := mailx.Refresh(ctx, mailbox.Provider, cfg, token.RefreshToken)
	if err != nil {
		_ = s.m.pg.SetMailboxStatus(context.Background(), mailbox.ID, "needs_reauth", err.Error())
		return nil, fmt.Errorf("mailbox needs reauthorization: %w", err)
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = token.RefreshToken
	}
	bundle, err := json.Marshal(refreshed)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.m.pg.PutBlob(ctx, mailbox.TokenRef, "mail_token", bundle); err != nil {
		return nil, err
	}
	scopes := mailbox.Scopes
	if strings.TrimSpace(refreshed.Scope) != "" {
		scopes = strings.Fields(refreshed.Scope)
	}
	caps := mailx.Capabilities(mailbox.Provider, scopes)
	if len(caps) == 0 {
		caps = mailbox.Capabilities
	}
	if err := s.m.pg.UpdateMailboxTokens(ctx, mailbox.ID, "", scopes, caps, "connected", ""); err != nil {
		return nil, err
	}
	mailbox.Scopes = scopes
	mailbox.Capabilities = caps
	mailbox.Status = "connected"
	mailbox.LastError = ""
	return refreshed, nil
}

func (s *Server) mailboxClient(ctx context.Context, mailbox *db.Mailbox) (mailx.Client, error) {
	token, err := s.mailboxAccessToken(ctx, mailbox, false)
	if err != nil {
		return nil, err
	}
	return mailx.NewClient(mailbox.Provider, token.AccessToken)
}
