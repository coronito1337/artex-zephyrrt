package server

import (
	"context"
	"log"
	"time"
)

// startBountySync checks every hour for programs whose daily sync is due. It
// only fetches scope/policy; approval is always an operator action.
func (s *Server) startBountySync(ctx context.Context) {
	if s == nil || s.m == nil || s.m.pg == nil || !s.bountyEnabled {
		return
	}
	go func() {
		// Let startup finish before the first fetch.
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.runBountySync(ctx)
				timer.Reset(time.Hour)
			}
		}
	}()
}

func (s *Server) runBountySync(ctx context.Context) {
	programs, err := s.m.pg.BountyProgramsForSync(ctx, time.Now().UTC().Add(-24*time.Hour))
	if err != nil {
		log.Printf("[bounty] sync list: %v", err)
		return
	}
	for _, p := range programs {
		if ctx.Err() != nil {
			return
		}
		if _, _, err := s.syncBountyProgram(ctx, p, 0, "api"); err != nil {
			log.Printf("[bounty] sync %s (%s): %v", p.Name, p.Handle, err)
			_ = s.m.pg.MarkBountySync(ctx, p.ID, err.Error(), time.Now().UTC())
		}
	}
}
