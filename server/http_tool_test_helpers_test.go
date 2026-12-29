package server

import (
	"context"
	"testing"

	"github.com/Autumn-27/artex/internal/browserheaders"
)

// The old assessment-label tests used these names. Target requests now use the
// regular browser header set, so the fixture values are the browser User-Agent.
const (
	assessmentTestUA = browserheaders.UserAgent
	goTestUA         = browserheaders.UserAgent
)

func runAssessmentHTTPTool(t *testing.T, s *Server, ctx context.Context, spec httpExec) {
	t.Helper()
	res, err := s.runHTTPTool(ctx, "assessment_label_test", execJSON(t, spec), nil, nil)
	if err != nil || res.IsError {
		t.Fatalf("HTTP custom tool failed: %v %s", err, res.Flatten())
	}
}
