package store

import (
	"testing"
	"time"
)

// The guide's upgrade test: release N-1 writes records, release N migrates
// the database and writes more, and release N-1, rolled back to, goes on
// writing. The chain verifies each time, against the head of the step
// before.
//
// N-1 is this binary. N is this binary with one more migration, of the only
// kind the guide allows: it adds a column that may be null to a table the
// older release writes, a table and an index, and it renames, drops and
// retypes nothing.
func TestUpgradeAndRollBack(t *testing.T) {
	ctx := t.Context()
	list, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	next := migration{version: len(list) + 1, name: "next.sql", sql: `
		ALTER TABLE visitor_detail ADD COLUMN badge TEXT;
		CREATE TABLE host (id INTEGER PRIMARY KEY, name TEXT NOT NULL) STRICT;
		CREATE INDEX host_name ON host (name);`}
	version := func(s *Store) int {
		t.Helper()
		var v int
		if err := s.read.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	// Release N-1.
	f := setup(t)
	f.checkIn(t, 1, "Ada Lovelace", t0)
	if report := f.verify(t, nil); !report.OK() {
		t.Fatalf("verify on release N-1: %+v", report)
	}
	first := headOf(t, f.Store)

	// Release N: its start migrates, after a copy, and it writes with what
	// the migration brought.
	if err := f.migrate(ctx, append(list, next), true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.write.ExecContext(ctx, "INSERT INTO host (name) VALUES ('Charles Babbage')"); err != nil {
		t.Fatal(err)
	}
	f.checkIn(t, 2, "Grace Hopper", t0.Add(time.Minute))
	if report := f.verify(t, &first); !report.OK() {
		t.Fatalf("verify on release N: %+v", report)
	}
	second := headOf(t, f.Store)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// Release N-1 again, as after a rollback. It opens the newer schema as it
	// is, takes it no further and no way back, and reads and writes the
	// record as before.
	old := fixture{Store: reopen(t, f.path), nda: f.nda, kiosk: f.kiosk, token: f.token}
	if got := version(old.Store); got != next.version {
		t.Errorf("after the rollback the schema is version %d, want %d", got, next.version)
	}
	old.checkIn(t, 3, "Katherine Johnson", t0.Add(2*time.Minute))
	if err := old.CheckOut(ctx, old.kiosk, id(2), midnight, t0.Add(3*time.Minute)); err != nil {
		t.Errorf("checking out, on the older release, a visit the newer one checked in: %v", err)
	}
	if report := old.verify(t, &second); !report.OK() {
		t.Fatalf("verify after the rollback: %+v", report)
	}
	third := headOf(t, old.Store)
	var hosts int
	if err := old.read.QueryRow("SELECT COUNT(*) FROM host").Scan(&hosts); err != nil || hosts != 1 {
		t.Errorf("what release N wrote is gone after the rollback: %d rows, %v", hosts, err)
	}

	// Release N once more, the night its fix arrives: nothing is left to
	// migrate, and the record is the one the older release went on writing.
	if err := old.migrate(ctx, append(list, next), true); err != nil {
		t.Fatal(err)
	}
	if report := old.verify(t, &third); !report.OK() || report.Events != third.Seq {
		t.Fatalf("verify on release N, the second time: %+v", report)
	}
}
