-- Guests a Host entered ahead of their visit. A row is not part of the
-- record and not in the chain: it is a form filled in early. The check-in
-- that uses it removes it, and so does the day after its own.
CREATE TABLE expected_guest (
  id         TEXT PRIMARY KEY,
  site       TEXT NOT NULL,
  -- The day of the visit on the site's own calendar, as YYYY-MM-DD.
  day        TEXT NOT NULL,
  name       TEXT NOT NULL,
  company    TEXT NOT NULL,
  host       TEXT NOT NULL,
  purpose    TEXT NOT NULL,
  entered_by TEXT NOT NULL,
  entered_at TEXT NOT NULL
) STRICT, WITHOUT ROWID;

CREATE INDEX expected_guest_day ON expected_guest (site, day);
