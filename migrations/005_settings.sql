-- The sites, which an Administrator keeps on the Sites page. A site is a
-- building: its code, which visits, tablets and a Host's sites name, the
-- name people know it by, and the time zone its day is counted in. The
-- first site by position is the one whose clock a backup schedule is read on.
CREATE TABLE site (
  code     TEXT PRIMARY KEY,
  name     TEXT NOT NULL,
  zone     TEXT NOT NULL,
  position INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

-- What else an Administrator sets on a page of the staff side: the
-- organization's name, the public address, the retention period, the look.
-- A key that has no row is a setting nobody decided yet.
CREATE TABLE setting (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT, WITHOUT ROWID;
