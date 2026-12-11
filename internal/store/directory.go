package store

import (
	"context"
	"database/sql"
)

// MaxSuggested is how many names a tablet suggests at one site.
const MaxSuggested = 1000

// SetDirectoryPeople replaces the names read from the directory for one
// site. No names leaves the site with none.
func (s *Store) SetDirectoryPeople(ctx context.Context, site string, names []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM directory_person WHERE site = ?", site); err != nil {
			return err
		}
		for _, name := range names {
			if name == "" {
				continue
			}
			// Two people of one name are one suggestion.
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO directory_person (site, name) VALUES (?, ?)", site, name); err != nil {
				return err
			}
		}
		return nil
	})
}

// Suggestions lists the names a site's tablet suggests for who a guest is
// visiting: the people read from the site's directory group and the enabled
// Hosts assigned to the site, by display name, each once, MaxSuggested at
// most.
func (s *Store) Suggestions(ctx context.Context, site string) ([]string, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT name FROM directory_person WHERE site = ?1
		UNION
		SELECT u.name FROM user u JOIN user_site a ON a.user_id = u.id
		WHERE a.site = ?1 AND u.role = ?2 AND u.disabled = 0
		ORDER BY 1 COLLATE NOCASE LIMIT ?3`, site, RoleHost, MaxSuggested)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
