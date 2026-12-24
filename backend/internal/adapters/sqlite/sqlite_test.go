package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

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
	d := open(t, folder(t))
	ctx := t.Context()
	_, err := d.Connection(ctx).ExecContext(ctx, "INSERT INTO projects (id, folder, created_at, opened_at) VALUES ('p1', '/work', 0, 0)")
	require.NoError(t, err)
	initial, err := migrations.ReadFile("migrations/0001_initial.sql")
	require.NoError(t, err)
	later := fstest.MapFS{
		"migrations/0001_initial.sql": {Data: initial},
		"migrations/0002_color.sql":   {Data: []byte("ALTER TABLE projects ADD COLUMN color TEXT NOT NULL DEFAULT 'blue'")},
	}

	require.NoError(t, d.migrate(ctx, later))
	require.NoError(t, d.migrate(ctx, later), "each runs once")

	var folder, color string
	require.NoError(t, d.Connection(ctx).QueryRowContext(ctx, "SELECT folder, color FROM projects").Scan(&folder, &color))
	assert.Equal(t, "/work", folder)
	assert.Equal(t, "blue", color)
	require.ErrorContains(t, d.migrate(ctx, migrations), "newer version")
}
