// Package repo implements the repositories of the domain in SQLite. Each
// call joins the transaction that its context holds, if there is one.
package repo

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cgund98/minke/backend/internal/adapters/sqlite"
)

// query returns all rows, so that the connection is free again.
func query[T any](ctx context.Context, database *sqlite.Database, scan func(row *sql.Rows) (T, error), statement string, args ...any) (_ []T, err error) {
	rows, err := database.Connection(ctx).QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var list []T
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, value)
	}
	return list, rows.Err()
}

func scanText(row *sql.Rows) (text string, err error) { return text, row.Scan(&text) }

// queryOne returns the first row, or missing when there is none.
func queryOne[T any](ctx context.Context, database *sqlite.Database, scan func(row *sql.Rows) (T, error), missing error, statement string, args ...any) (T, error) {
	found, err := query(ctx, database, scan, statement, args...)
	if err == nil && len(found) == 0 {
		err = missing
	}
	if err != nil {
		var none T
		return none, err
	}
	return found[0], nil
}
