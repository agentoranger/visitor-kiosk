-- Everyone who may sign in to the staff pages: an Administrator or a Host.
-- A person comes from one of three sources. `subject` is that source's own
-- name for them: a local account's sign-in name, the subject of an Entra ID
-- token, a directory entry's objectGUID.
CREATE TABLE user (
  id          INTEGER PRIMARY KEY,
  source      TEXT NOT NULL,
  subject     TEXT NOT NULL,
  name        TEXT NOT NULL,
  role        TEXT NOT NULL,
  disabled    INTEGER NOT NULL DEFAULT 0,
  -- A local account's password, hashed, in a form that names its own
  -- parameters. must_change marks one the account was given and did not
  -- choose.
  password    TEXT,
  must_change INTEGER NOT NULL DEFAULT 0,
  -- The second factor of an account that signs in with a password: its key,
  -- and the last time step a code was accepted for, so that none works twice.
  totp_key    BLOB,
  totp_step   INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL,
  seen_at     TEXT
) STRICT;

CREATE UNIQUE INDEX user_subject ON user (source, subject);

-- The sites of a Host, assigned by an Administrator.
CREATE TABLE user_site (
  user_id INTEGER NOT NULL REFERENCES user (id) ON DELETE CASCADE,
  site    TEXT NOT NULL,
  PRIMARY KEY (user_id, site)
) STRICT, WITHOUT ROWID;

-- A session names its user. One without belongs to a release that had no
-- users, and no longer signs anyone in.
ALTER TABLE admin_session ADD COLUMN user_id INTEGER REFERENCES user (id) ON DELETE CASCADE;
