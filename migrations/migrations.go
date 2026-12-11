// Package migrations holds the database's schema as numbered SQL files,
// embedded in the binary and applied at startup in the order of their
// numbers.
//
// Migrations only add: a new table, a new index, a new column that is
// nullable or has a default. Nothing is renamed, dropped or changed in type.
// An older binary therefore runs against any newer schema, which is what
// makes a rollback safe however many releases apart two builds are.
package migrations

import "embed"

// Files holds every NNN_name.sql of this directory.
//
//go:embed *.sql
var Files embed.FS
