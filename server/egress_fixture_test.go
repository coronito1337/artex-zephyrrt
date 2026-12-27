package server

import (
	"testing"

	"github.com/Autumn-27/artex/db"
)

// companyEgressFixture is the shared server fixture for scope/egress tests.
// Projects now own scope; the name is kept so the existing test files keep
// compiling while they exercise project-scoped egress.
type companyEgressFixture struct {
	t  *testing.T
	m  *Manager
	s  *Server
	pg *db.DB
	as *db.AssetStore
}

func newCompanyEgressFixture(t *testing.T) *companyEgressFixture {
	t.Helper()
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return &companyEgressFixture{t: t, m: m, s: &Server{m: m}, pg: m.pg, as: m.pg.Assets()}
}

func scopeHas(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
