package server

import "github.com/Autumn-27/artex/server/perm"

// registerProjectOOBRoutes wires the project/client/engagement/OOB APIs.
// Everything is system-authenticated; there is no project-scoped user role in
// v1 and isolation is enforced in stores, queries, jobs and tools.
func (s *Server) registerProjectOOBRoutes(mux *apiMux) {
	// Clients (metadata-only groups; never share scope/secrets/findings/OOB).
	s.handle(mux, "GET /api/clients", perm.Authenticated, s.pgListClients)
	s.handle(mux, "POST /api/clients", perm.Authenticated, s.pgCreateClient)
	s.handle(mux, "PATCH /api/clients/{id}", perm.Authenticated, s.pgUpdateClient)
	s.handle(mux, "DELETE /api/clients/{id}", perm.Authenticated, s.pgDeleteClient)
	s.handle(mux, "GET /api/clients/{id}/projects", perm.Authenticated, s.pgClientProjects)

	// Projects, engagement stage/window/RoE, scope, discovery, audit, report.
	s.handle(mux, "GET /api/projects", perm.Authenticated, s.pgListProjects)
	s.handle(mux, "POST /api/projects", perm.Authenticated, s.pgCreateProject)
	s.handle(mux, "GET /api/projects/{id}", perm.Authenticated, s.pgGetProject)
	s.handle(mux, "PATCH /api/projects/{id}", perm.Authenticated, s.pgPatchProject)
	s.handle(mux, "DELETE /api/projects/{id}", perm.Authenticated, s.pgDeleteProject)
	s.handle(mux, "GET /api/projects/{id}/engagement", perm.Authenticated, s.pgProjectEngagement)
	s.handle(mux, "PUT /api/projects/{id}/engagement", perm.Authenticated, s.pgProjectEngagement)
	s.handle(mux, "POST /api/projects/{id}/engagement", perm.Authenticated, s.pgProjectEngagement)
	s.handle(mux, "GET /api/projects/{id}/scope", perm.Authenticated, s.pgListProjectScope)
	s.handle(mux, "PUT /api/projects/{id}/scope", perm.Authenticated, s.pgReplaceProjectScope)
	s.handle(mux, "POST /api/projects/{id}/scope", perm.Authenticated, s.pgAddProjectScope)
	s.handle(mux, "DELETE /api/projects/{id}/scope/{rid}", perm.Authenticated, s.pgDeleteProjectScope)
	s.handle(mux, "GET /api/projects/{id}/credentials", perm.Authenticated, s.pgListProjectCredentials)
	s.handle(mux, "POST /api/projects/{id}/credentials", perm.Authenticated, s.pgAddProjectCredential)
	s.handle(mux, "DELETE /api/projects/{id}/credentials/{cid}", perm.Authenticated, s.pgDeleteProjectCredential)
	s.handle(mux, "POST /api/projects/{id}/credentials/{cid}/approve", perm.Authenticated, s.pgApproveProjectCredential)
	s.handle(mux, "POST /api/projects/{id}/intake", perm.Authenticated, s.pgBeginProjectIntake)
	s.handle(mux, "GET /api/projects/{id}/intake", perm.Authenticated, s.pgGetProjectIntake)
	s.handle(mux, "PUT /api/projects/{id}/intake/{run}/files", perm.Authenticated, s.pgProjectIntakeUpload)
	s.handle(mux, "POST /api/projects/{id}/intake/{run}/complete", perm.Authenticated, s.pgCompleteProjectIntake)
	s.handle(mux, "POST /api/projects/{id}/intake/{run}/retry", perm.Authenticated, s.pgRetryProjectIntake)
	s.handle(mux, "POST /api/projects/{id}/intake/{run}/cancel", perm.Authenticated, s.pgCancelProjectIntake)
	s.handle(mux, "GET /api/projects/{id}/candidates", perm.Authenticated, s.pgListCandidates)
	s.handle(mux, "POST /api/projects/{id}/candidates", perm.Authenticated, s.pgAddCandidate)
	s.handle(mux, "POST /api/projects/{id}/candidates/{cid}/approve", perm.Authenticated, s.pgDecideCandidate)
	s.handle(mux, "POST /api/projects/{id}/candidates/{cid}/reject", perm.Authenticated, s.pgDecideCandidate)
	s.handle(mux, "GET /api/projects/{id}/audit", perm.Authenticated, s.pgProjectAudit)
	s.handle(mux, "GET /api/projects/{id}/tasks", perm.Authenticated, s.pgProjectTasks)
	s.handle(mux, "GET /api/projects/{id}/report", perm.Authenticated, s.pgProjectReport)

	// Task-owned reverse shells: the probe is bound to the task, so callbacks
	// attribute without an operator claim.
	s.handle(mux, "GET /api/tasks/{id}/reverse-shell", perm.Authenticated, s.pgTaskReverseShell)
	s.handle(mux, "POST /api/tasks/{id}/reverse-shell", perm.Authenticated, s.pgTaskReverseShell)
	s.handle(mux, "GET /api/tasks/{id}/reverse-shell/sessions", perm.Authenticated, s.pgTaskReverseShellSessions)

	// System OOB nodes, settings, listeners, quarantine.
	s.handle(mux, "GET /api/oob/settings", perm.Authenticated, s.getOOBSettings)
	s.handle(mux, "PUT /api/oob/settings", perm.Authenticated, s.putOOBSettings)
	s.handle(mux, "GET /api/oob/nodes", perm.Authenticated, s.pgListOOBNodes)
	s.handle(mux, "POST /api/oob/nodes", perm.Authenticated, s.pgCreateOOBNode)
	s.handle(mux, "PATCH /api/oob/nodes/{id}", perm.Authenticated, s.pgPatchOOBNode)
	s.handle(mux, "DELETE /api/oob/nodes/{id}", perm.Authenticated, s.pgDeleteOOBNode)
	s.handle(mux, "POST /api/oob/nodes/{id}/test", perm.Authenticated, s.pgTestOOBNode)
	s.handle(mux, "GET /api/oob/nodes/{id}/listeners", perm.Authenticated, s.pgGetNodeListeners)
	s.handle(mux, "PUT /api/oob/nodes/{id}/listeners", perm.Authenticated, s.pgPutNodeListeners)
	s.handle(mux, "POST /api/oob/nodes/{id}/terminate", perm.Authenticated, s.pgTerminateNodeSessions)
	s.handle(mux, "GET /api/oob/quarantine", perm.Authenticated, s.pgListQuarantine)
	s.handle(mux, "POST /api/oob/quarantine/purge", perm.Authenticated, s.pgPurgeQuarantine)
	s.handle(mux, "POST /api/oob/quarantine/{sessionId}/delete", perm.Authenticated, s.pgDeleteQuarantine)
	s.handle(mux, "DELETE /api/oob/quarantine/{sessionId}", perm.Authenticated, s.pgDeleteQuarantine)

	// Project-scoped OOB: endpoints, probes, interactions, finding evidence.
	s.handle(mux, "GET /api/projects/{id}/oob/endpoints", perm.Authenticated, s.pgListEndpoints)
	s.handle(mux, "POST /api/projects/{id}/oob/endpoints", perm.Authenticated, s.pgCreateEndpoint)
	s.handle(mux, "PATCH /api/projects/{id}/oob/endpoints/{eid}", perm.Authenticated, s.pgPatchEndpoint)
	s.handle(mux, "DELETE /api/projects/{id}/oob/endpoints/{eid}", perm.Authenticated, s.pgDeleteEndpoint)
	s.handle(mux, "GET /api/projects/{id}/oob/probes", perm.Authenticated, s.pgListProbes)
	s.handle(mux, "POST /api/projects/{id}/oob/probes", perm.Authenticated, s.pgCreateProbe)
	s.handle(mux, "POST /api/projects/{id}/oob/probes/{pid}/close", perm.Authenticated, s.pgCloseProbe)
	s.handle(mux, "GET /api/projects/{id}/oob/interactions", perm.Authenticated, s.pgListInteractions)
	s.handle(mux, "POST /api/projects/{id}/oob/interactions/purge", perm.Authenticated, s.pgPurgeInteractions)
	s.handle(mux, "GET /api/projects/{id}/oob/interactions/{iid}", perm.Authenticated, s.pgGetInteraction)
	s.handle(mux, "DELETE /api/projects/{id}/oob/interactions/{iid}", perm.Authenticated, s.pgDeleteInteraction)
	s.handle(mux, "POST /api/projects/{id}/findings/{fid}/oob", perm.Authenticated, s.pgBindFindingOOB)
	s.handle(mux, "DELETE /api/projects/{id}/findings/{fid}/oob/{iid}", perm.Authenticated, s.pgUnbindFindingOOB)

	// Reverse shells: sessions, attach tickets, guarded WS, quarantine claim.
	s.handle(mux, "GET /api/projects/{id}/oob/sessions", perm.Authenticated, s.pgListSessions)
	s.handle(mux, "GET /api/projects/{id}/oob/sessions/{sessionId}", perm.Authenticated, s.pgGetSession)
	s.handle(mux, "POST /api/projects/{id}/oob/sessions/{sessionId}/attach", perm.Authenticated, s.pgAttachSession)
	s.handle(mux, "POST /api/projects/{id}/oob/sessions/{sessionId}/terminate", perm.Authenticated, s.pgTerminateSession)
	s.handle(mux, "DELETE /api/projects/{id}/oob/sessions/{sessionId}", perm.Authenticated, s.pgDeleteSession)
	s.handle(mux, "POST /api/projects/{id}/oob/sessions/purge", perm.Authenticated, s.pgPurgeSessions)
	s.handle(mux, "POST /api/projects/{id}/oob/quarantine/{sessionId}/claim", perm.Authenticated, s.pgClaimQuarantine)
	// WebSocket upgrade: Public because browsers cannot attach Authorization,
	// protected by a single-use attach ticket validated in the handler.
	s.handle(mux, "GET /api/projects/{id}/oob/sessions/{sessionId}/ws", perm.Public, s.pgSessionWS)
}
