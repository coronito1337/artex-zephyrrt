package server

import "github.com/Autumn-27/artex/server/perm"

// registerMailRoutes wires the workspace mailbox feature. The OAuth callback is
// public because the provider redirect carries no bearer token; the one-time
// state selects a login started by an authenticated operator.
func (s *Server) registerMailRoutes(mux *apiMux) {
	s.handle(mux, "GET /api/mail/config", perm.Authenticated, s.pgMailConfig)
	s.handle(mux, "PUT /api/mail/config", perm.Authenticated, s.pgSaveMailConfig)
	s.handle(mux, "POST /api/mail/oauth/start", perm.Authenticated, s.pgStartMailOAuth)
	s.handle(mux, "GET /api/mail/oauth/status/{id}", perm.Authenticated, s.pgPollMailOAuth)
	s.handle(mux, "GET /api/mail/oauth/callback/{provider}", perm.Public, s.pgMailOAuthCallback)

	s.handle(mux, "GET /api/mailboxes", perm.Authenticated, s.pgListMailboxes)
	s.handle(mux, "PATCH /api/mailboxes/{id}", perm.Authenticated, s.pgPatchMailbox)
	s.handle(mux, "DELETE /api/mailboxes/{id}", perm.Authenticated, s.pgDeleteMailbox)
	s.handle(mux, "POST /api/mailboxes/{id}/test", perm.Authenticated, s.pgTestMailbox)
	s.handle(mux, "GET /api/mailboxes/{id}/folders", perm.Authenticated, s.pgMailFolders)
	s.handle(mux, "GET /api/mailboxes/{id}/messages", perm.Authenticated, s.pgMailMessages)
	s.handle(mux, "GET /api/mailboxes/{id}/messages/{messageID}", perm.Authenticated, s.pgMailMessage)
	s.handle(mux, "GET /api/mailboxes/{id}/messages/{messageID}/attachments/{attachmentID}", perm.Authenticated, s.pgMailAttachment)
	s.handle(mux, "POST /api/mailboxes/{id}/send", perm.Authenticated, s.pgSendMail)

	s.handle(mux, "GET /api/mail/outbox", perm.Authenticated, s.pgListMailOutbox)
	s.handle(mux, "POST /api/mail/outbox/{id}/approve", perm.Authenticated, s.pgApproveMailOutbox)
	s.handle(mux, "POST /api/mail/outbox/{id}/deny", perm.Authenticated, s.pgDenyMailOutbox)

	s.handle(mux, "GET /api/projects/{id}/mailboxes", perm.Authenticated, s.pgGetProjectMailboxes)
	s.handle(mux, "PUT /api/projects/{id}/mailboxes", perm.Authenticated, s.pgSetProjectMailboxes)
	s.handle(mux, "GET /api/tasks/{id}/mailboxes", perm.Authenticated, s.pgGetTaskMailboxes)
	s.handle(mux, "PUT /api/tasks/{id}/mailboxes", perm.Authenticated, s.pgSetTaskMailboxes)
	s.handle(mux, "GET /api/conversations/{id}/mailboxes", perm.Authenticated, s.pgGetConversationMailboxes)
	s.handle(mux, "PUT /api/conversations/{id}/mailboxes", perm.Authenticated, s.pgSetConversationMailboxes)
}
