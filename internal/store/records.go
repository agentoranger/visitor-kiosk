package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// hashSecret is how a token, a one-time code or a session id is kept: as its
// SHA-256, so that a copy of the database signs nobody in. The secrets are
// random and long, which is why a plain hash is enough.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// NDA is one published NDA text.
type NDA struct {
	ID          int64
	Body        string
	SHA256      string
	PublishedAt time.Time
	PublishedBy string
}

const ndaColumns = "id, body, body_sha256, published_at, published_by"

func scanNDA(row scanner) (NDA, error) {
	var n NDA
	var at string
	err := row.Scan(&n.ID, &n.Body, &n.SHA256, &at, &n.PublishedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return NDA{}, ErrNotFound
	}
	if err != nil {
		return NDA{}, err
	}
	n.PublishedAt, err = parseTime(at)
	return n, err
}

// PublishNDA stores a new NDA text, which is the current one from then on.
// Earlier visits keep pointing at the text they agreed to.
func (s *Store) PublishNDA(ctx context.Context, body, by string, now time.Time) (NDA, error) {
	n := NDA{Body: body, SHA256: hashSecret(body), PublishedAt: now.UTC().Truncate(time.Second), PublishedBy: by}
	result, err := s.write.ExecContext(ctx, `INSERT INTO nda_version (body, body_sha256, published_at, published_by)
		VALUES (?, ?, ?, ?)`, n.Body, n.SHA256, formatTime(now), by)
	if err != nil {
		return NDA{}, fmt.Errorf("publish NDA: %w", err)
	}
	n.ID, err = result.LastInsertId()
	return n, err
}

// CurrentNDA returns the newest NDA text, or ErrNotFound while none is
// published.
func (s *Store) CurrentNDA(ctx context.Context) (NDA, error) {
	return scanNDA(s.read.QueryRowContext(ctx, `SELECT `+ndaColumns+` FROM nda_version ORDER BY id DESC LIMIT 1`))
}

// CurrentNDAID returns the id of the newest NDA text, or zero while none is
// published. The health route reports it, and the kiosk reloads when it
// changes.
func (s *Store) CurrentNDAID(ctx context.Context) (int64, error) {
	var id sql.NullInt64
	err := s.read.QueryRowContext(ctx, "SELECT MAX(id) FROM nda_version").Scan(&id)
	return id.Int64, err
}

// NDA returns one NDA text by its id.
func (s *Store) NDA(ctx context.Context, id int64) (NDA, error) {
	return scanNDA(s.read.QueryRowContext(ctx, `SELECT `+ndaColumns+` FROM nda_version WHERE id = ?`, id))
}

// NDAs lists every NDA text, the newest first.
func (s *Store) NDAs(ctx context.Context) ([]NDA, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+ndaColumns+` FROM nda_version ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []NDA
	for rows.Next() {
		n, err := scanNDA(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

// Kiosk is one tablet. A kiosk that is neither enrolled nor revoked is
// waiting for its one-time code to be entered.
type Kiosk struct {
	ID         int64
	Site       string
	Label      string
	CreatedAt  time.Time
	EnrolledAt time.Time // zero until the code was entered
	RevokedAt  time.Time // zero unless revoked
	// CodeExpiresAt is when the one-time code stops working; zero once it
	// was used.
	CodeExpiresAt time.Time
}

// CodeLifetime is how long a one-time enrollment code works.
const CodeLifetime = 10 * time.Minute

// codeLength is the length of a one-time code: 8 characters of
// crypto/rand.Text's alphabet are 40 bits, behind a limit of five attempts
// in ten minutes.
const codeLength = 8

const kioskColumns = "id, site, label, created_at, enrolled_at, revoked_at, code_expires_at"

func scanKiosk(row scanner) (Kiosk, error) {
	var k Kiosk
	var created string
	var enrolled, revoked, expires sql.NullString
	err := row.Scan(&k.ID, &k.Site, &k.Label, &created, &enrolled, &revoked, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Kiosk{}, ErrNotFound
	}
	if err != nil {
		return Kiosk{}, err
	}
	if k.CreatedAt, err = parseTime(created); err != nil {
		return Kiosk{}, err
	}
	for _, field := range []struct {
		text sql.NullString
		into *time.Time
	}{{enrolled, &k.EnrolledAt}, {revoked, &k.RevokedAt}, {expires, &k.CodeExpiresAt}} {
		if !field.text.Valid {
			continue
		}
		if *field.into, err = parseTime(field.text.String); err != nil {
			return Kiosk{}, err
		}
	}
	return k, nil
}

// CreateKiosk registers a tablet for a site and returns the one-time code
// that enrolls it. Only the code's hash is stored: the code is shown once.
func (s *Store) CreateKiosk(ctx context.Context, site, label string, now time.Time) (Kiosk, string, error) {
	code := rand.Text()[:codeLength]
	result, err := s.write.ExecContext(ctx, `INSERT INTO kiosk (site, label, code_hash, code_expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`, site, label, hashSecret(code), formatTime(now.Add(CodeLifetime)), formatTime(now))
	if err != nil {
		return Kiosk{}, "", fmt.Errorf("create kiosk: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Kiosk{}, "", err
	}
	k, err := scanKiosk(s.write.QueryRowContext(ctx, `SELECT `+kioskColumns+` FROM kiosk WHERE id = ?`, id))
	return k, code, err
}

// Enroll trades a one-time code for the kiosk's token. The code works once
// and only until it expires; anything else is ErrNotFound. The token is 260
// random bits, returned once: only its hash is stored.
func (s *Store) Enroll(ctx context.Context, code string, now time.Time) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	token := rand.Text() + rand.Text()
	result, err := s.write.ExecContext(ctx, `UPDATE kiosk
		SET token_hash = ?, enrolled_at = ?, code_hash = NULL, code_expires_at = NULL
		WHERE code_hash = ? AND code_expires_at > ? AND revoked_at IS NULL`,
		hashSecret(token), formatTime(now), hashSecret(code), formatTime(now))
	if err != nil {
		return "", fmt.Errorf("enroll kiosk: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return "", errors.Join(ErrNotFound, err)
	}
	return token, nil
}

// KioskByToken returns the enrolled kiosk that holds the token. An unknown
// token and a revoked kiosk are both ErrNotFound.
func (s *Store) KioskByToken(ctx context.Context, token string) (Kiosk, error) {
	if token == "" {
		return Kiosk{}, ErrNotFound
	}
	return scanKiosk(s.read.QueryRowContext(ctx, `SELECT `+kioskColumns+` FROM kiosk
		WHERE token_hash = ? AND revoked_at IS NULL`, hashSecret(token)))
}

// RevokeKiosk ends a tablet's access at once. Its row stays, since events
// name it.
func (s *Store) RevokeKiosk(ctx context.Context, id int64, now time.Time) error {
	result, err := s.write.ExecContext(ctx, `UPDATE kiosk
		SET revoked_at = ?, token_hash = NULL, code_hash = NULL, code_expires_at = NULL
		WHERE id = ? AND revoked_at IS NULL`, formatTime(now), id)
	if err != nil {
		return fmt.Errorf("revoke kiosk: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(ErrNotFound, err)
	}
	return nil
}

// Kiosks lists every tablet, the newest first.
func (s *Store) Kiosks(ctx context.Context) ([]Kiosk, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+kioskColumns+` FROM kiosk ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Kiosk
	for rows.Next() {
		k, err := scanKiosk(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, k)
	}
	return list, rows.Err()
}

// Snapshot writes a consistent copy of the whole database to a new file. It
// never depends on a crash-consistent copy of a live write-ahead log, which
// is why every backup and safety copy is made this way.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	if _, err := s.write.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	return nil
}
