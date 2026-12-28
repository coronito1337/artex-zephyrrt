package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Autumn-27/artex/bounty"
	"github.com/Autumn-27/artex/db"
)

func bountyUserID(r *http.Request) (int64, bool) {
	p, ok := requestPrincipal(r)
	if !ok || p.UserID <= 0 {
		return 0, false
	}
	return p.UserID, true
}

func (s *Server) bountyAccountForUser(ctx context.Context, id, userID int64) (*db.BountyAccount, error) {
	a, err := s.m.pg.GetBountyAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.OwnerUserID != userID {
		return nil, db.ErrNotFound
	}
	return a, nil
}

func (s *Server) bountyProgramForUser(ctx context.Context, id, userID int64) (*db.BountyProgram, error) {
	p, err := s.m.pg.GetBountyProgram(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.CreatedBy != nil && *p.CreatedBy != userID {
		return nil, db.ErrNotFound
	}
	return p, nil
}

func bountyClient(p *db.BountyProgram, a *db.BountyAccount, token string) bounty.Client {
	acc := bounty.Account{Platform: p.Platform, Region: p.Region, Username: a.Username, Token: token}
	if p.Platform == bounty.PlatformHackerOne {
		return &bounty.HackerOne{Account: acc}
	}
	return &bounty.Bugcrowd{Account: acc}
}

func normalizeBountyHandle(platform, raw string) string {
	raw = strings.TrimSpace(raw)
	if platform == bounty.PlatformHackerOne {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) > 0 && parts[0] != "" {
				return parts[0]
			}
		}
		return strings.TrimPrefix(raw, "@")
	}
	// Bugcrowd engagement URLs end in a UUID; accept either the id or the URL.
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if looksLikeUUID(parts[i]) {
				return parts[i]
			}
		}
	}
	return raw
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

func bountyToken(ctx context.Context, pg *db.DB, a *db.BountyAccount) (string, error) {
	if a == nil {
		return "", errors.New("no platform account is linked")
	}
	return pg.BountyAccountToken(ctx, a.ID)
}

func (s *Server) bountyProgramView(ctx context.Context, p *db.BountyProgram) map[string]any {
	stats, _ := s.m.pg.BountyProgramStats(ctx, p.ID)
	return map[string]any{"program": p, "stats": stats}
}

func mustStats(s *Server, r *http.Request, programID int64) *db.BountyProgramStats {
	st, _ := s.m.pg.BountyProgramStats(r.Context(), programID)
	return st
}

func bountyHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
