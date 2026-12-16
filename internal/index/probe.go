package index

import (
	"context"
	"database/sql"

	_ "modernc.org/sqlite"
)

func Probe(ctx context.Context, database string) (string, error) {
	db, err := sql.Open("sqlite", database)
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var version string
	for _, query := range []string{
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 3000",
		"CREATE VIRTUAL TABLE temp.atlas_probe USING fts5(body)",
		"INSERT INTO temp.atlas_probe(body) VALUES ('Календарь')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			return "", err
		}
	}
	err = db.QueryRowContext(ctx, "SELECT sqlite_version() FROM temp.atlas_probe WHERE atlas_probe MATCH ?", "календарь").Scan(&version)
	return version, err
}
