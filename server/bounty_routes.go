package server

import "github.com/Autumn-27/artex/server/perm"

// registerBountyRoutes wires the Bounty workspace. Programs are personal to the
// user who created them because the sync account is a personal API token.
func (s *Server) registerBountyRoutes(mux *apiMux) {
	s.handle(mux, "GET /api/bounty/accounts", perm.Authenticated, s.bountyListAccounts)
	s.handle(mux, "POST /api/bounty/accounts", perm.Authenticated, s.bountyCreateAccount)
	s.handle(mux, "DELETE /api/bounty/accounts/{id}", perm.Authenticated, s.bountyDeleteAccount)
	s.handle(mux, "POST /api/bounty/accounts/{id}/test", perm.Authenticated, s.bountyTestAccount)

	s.handle(mux, "GET /api/bounty/programs", perm.Authenticated, s.bountyListPrograms)
	s.handle(mux, "GET /api/bounty/tasks", perm.Authenticated, s.bountyListTasks)
	s.handle(mux, "POST /api/bounty/programs", perm.Authenticated, s.bountyCreateProgram)
	s.handle(mux, "GET /api/bounty/programs/{id}", perm.Authenticated, s.bountyGetProgram)
	s.handle(mux, "PATCH /api/bounty/programs/{id}", perm.Authenticated, s.bountyPatchProgram)
	s.handle(mux, "DELETE /api/bounty/programs/{id}", perm.Authenticated, s.bountyDeleteProgram)
	s.handle(mux, "POST /api/bounty/programs/{id}/sync", perm.Authenticated, s.bountySyncProgram)
	s.handle(mux, "GET /api/bounty/programs/{id}/scope", perm.Authenticated, s.bountyGetScope)
	s.handle(mux, "POST /api/bounty/programs/{id}/scope/manual", perm.Authenticated, s.bountyAddManualScope)
	s.handle(mux, "GET /api/bounty/programs/{id}/runs", perm.Authenticated, s.bountyListRuns)
	s.handle(mux, "POST /api/bounty/programs/{id}/runs", perm.Authenticated, s.bountyCreateRun)
	s.handle(mux, "DELETE /api/bounty/programs/{id}/runs/{taskID}", perm.Authenticated, s.bountyDeleteRun)
	s.handle(mux, "GET /api/bounty/programs/{id}/findings", perm.Authenticated, s.bountyListFindings)
	s.handle(mux, "GET /api/bounty/programs/{id}/reports", perm.Authenticated, s.bountyListReports)
	s.handle(mux, "POST /api/bounty/programs/{id}/reports", perm.Authenticated, s.bountyCreateReport)

	s.handle(mux, "POST /api/bounty/versions/{id}/approve", perm.Authenticated, s.bountyApproveVersion)
	s.handle(mux, "POST /api/bounty/versions/{id}/reject", perm.Authenticated, s.bountyRejectVersion)
	s.handle(mux, "GET /api/bounty/versions/{id}/diff", perm.Authenticated, s.bountyVersionDiff)

	s.handle(mux, "GET /api/bounty/reports/{id}", perm.Authenticated, s.bountyGetReport)
	s.handle(mux, "PATCH /api/bounty/reports/{id}", perm.Authenticated, s.bountyPatchReport)
	s.handle(mux, "DELETE /api/bounty/reports/{id}", perm.Authenticated, s.bountyDeleteReport)
	s.handle(mux, "POST /api/bounty/reports/{id}/submit", perm.Authenticated, s.bountySubmitReport)
	s.handle(mux, "POST /api/bounty/reports/{id}/payouts", perm.Authenticated, s.bountyAddPayout)
	s.handle(mux, "DELETE /api/bounty/reports/{id}/payouts/{pid}", perm.Authenticated, s.bountyDeletePayout)
}
