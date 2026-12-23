package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func open(t *testing.T, dir string) *Database {
	t.Helper()
	d, err := Open(t.Context(), dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// The folder's name has what a URL would trip over.
func folder(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "Application Support", "a?b#c%20")
}

func TestOpen(t *testing.T) {
	dir := folder(t)
	d := open(t, dir)
	info, err := os.Stat(filepath.Join(dir, fileName))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.NotEmpty(t, d.OwnerID())

	_, err = Open(t.Context(), dir)
	require.ErrorIs(t, err, ErrInUse)

	require.NoError(t, d.Close())
	again := open(t, dir)
	assert.Equal(t, d.OwnerID(), again.OwnerID())

	_, err = again.db.ExecContext(t.Context(), "PRAGMA user_version = 99")
	require.NoError(t, err)
	require.NoError(t, again.Close())
	_, err = Open(t.Context(), dir)
	require.ErrorContains(t, err, "newer version")
}

func TestTransactions(t *testing.T) {
	d := open(t, folder(t))
	ctx, transactions := t.Context(), TransactionManager{d}
	add := func(ctx context.Context, id string) error {
		_, err := d.Connection(ctx).ExecContext(ctx, "INSERT INTO projects (id, folder, created_at, opened_at) VALUES (?1, ?1, 0, 0)", id)
		return err
	}
	exists := func(id string) bool {
		var count int
		require.NoError(t, d.Connection(ctx).QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE id = ?", id).Scan(&count))
		return count == 1
	}

	require.NoError(t, transactions.WithTransaction(ctx, func(ctx context.Context) error {
		require.NoError(t, add(ctx, "a"))
		// Inside another one, it would wait forever for a second connection.
		return transactions.WithTransaction(ctx, func(ctx context.Context) error { return add(ctx, "b") })
	}))
	assert.True(t, exists("a") && exists("b"))

	require.ErrorIs(t, transactions.WithTransaction(ctx, func(ctx context.Context) error {
		require.NoError(t, add(ctx, "failed"))
		return assert.AnError
	}), assert.AnError)
	assert.False(t, exists("failed"))

	assert.Panics(t, func() {
		_ = transactions.WithTransaction(ctx, func(ctx context.Context) error {
			require.NoError(t, add(ctx, "panicked"))
			panic("oops")
		})
	})
	assert.False(t, exists("panicked"), "and the connection is free")

	canceled, cancel := context.WithCancel(ctx)
	require.ErrorIs(t, transactions.WithTransaction(canceled, func(ctx context.Context) error {
		require.NoError(t, add(ctx, "canceled"))
		cancel()
		return ctx.Err()
	}), context.Canceled)
	assert.False(t, exists("canceled"))
}

func TestMigratesAnEarlierVersion(t *testing.T) {
	dir := t.TempDir()
	first, err := migrations.ReadFile("migrations/0001_projects_and_sessions.sql")
	require.NoError(t, err)
	old, err := sql.Open("sqlite", filepath.Join(dir, fileName))
	require.NoError(t, err)
	_, err = old.ExecContext(t.Context(), string(first)+`
		INSERT INTO projects VALUES ('p1', '/work', 0, 0);
		INSERT INTO sessions VALUES ('s1', 'p1', 'one', 0, 0);
		PRAGMA user_version = 1`)
	require.NoError(t, err)
	require.NoError(t, old.Close())

	var name string
	var deleting bool
	d := open(t, dir)
	require.NoError(t, d.Connection(t.Context()).QueryRowContext(t.Context(), "SELECT name, deleting FROM sessions").Scan(&name, &deleting))
	assert.Equal(t, "one", name)
	assert.False(t, deleting)
}
