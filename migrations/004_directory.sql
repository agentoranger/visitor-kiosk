-- The names a site's tablet suggests for who a guest is visiting, as the
-- last read of that site's directory group found them: display names and
-- nothing else. Each read replaces the site's rows.
CREATE TABLE directory_person (
  site TEXT NOT NULL,
  name TEXT NOT NULL,
  PRIMARY KEY (site, name)
) STRICT, WITHOUT ROWID;
