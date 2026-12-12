// Package config holds where the service lives on a kiosk. Nothing else is
// fixed before the service runs: the rest is set on the staff pages, and
// internal/settings keeps most of it in the database. It imports nothing
// else of this module.
package config

import (
	// Alpine installs no time zone database, and a static binary that cannot
	// load a site's zone cannot find its midnight: the binary carries its own.
	_ "time/tzdata"
)

// The paths are not settings: nothing ever sets them to anything else.
const (
	Socket  = "/run/visitor/visitor.sock"
	DataDir = "/var/lib/visitor"
	// UpdateStatus is the file the update run writes its outcome to.
	UpdateStatus = "/var/lib/visitor-update/status"
)
