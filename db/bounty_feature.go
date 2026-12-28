package db

import (
	"os"
	"strings"
)

// BountyEnabled reports whether the Bounty workspace is part of this
// installation. ARTEX_BOUNTY=off (or 0, false, no, disabled) turns it off at
// startup: no Bounty API routes, daily sync, UI entry or built-in agent. The
// Bounty tables and migrations remain so an existing database can be switched
// back on without a schema change.
func BountyEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ARTEX_BOUNTY"))) {
	case "0", "off", "false", "no", "disabled":
		return false
	default:
		return true
	}
}
