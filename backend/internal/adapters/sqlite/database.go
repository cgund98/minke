// Package sqlite stores what Minke has to remember, in one file.
package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	_ "modernc.org/sqlite" // The driver.
)

const (
	fileName = "minke.db"
	lockName = "minke.lock"
)

// ErrInUse means that another Minke has the database open.
var ErrInUse = errors.New("another Minke is using these files")

// migrations are run in the order of their names, each once. Nothing is released yet,
// so change the first one. Never change one that has been released; add another.
//
//go:embed migrations/*.sql
var migrations embed.FS

// Database is the open file. Only one process has it open at a time, because the
// agents and sandboxes that it describes belong to one process, too.
type Database struct {
	db    *sql.DB
	lock  *os.File
	owner string
}

// Open opens the database in dir, and creates both if needed.
func Open(ctx context.Context, dir string) (_ *Database, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	d := &Database{lock: lock}
	defer func() {
		if err != nil {
			err = errors.Join(err, d.Close())
		}
	}()
	// The system lets go of it when the process ends, however that happens.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", ErrInUse, dir)
		}
		return nil, err
	}
	path := filepath.Join(dir, fileName)
	// SQLite would create a file that others can read.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	settings := url.Values{"_pragma": {
		"foreign_keys(on)", "journal_mode(wal)", "synchronous(full)", "secure_delete(on)", "busy_timeout(5000)",
	}, "_txlock": {"immediate"}}
	if d.db, err = sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: settings.Encode()}).String()); err != nil {
		return nil, err
	}
	// Every statement is short, and one connection cannot wait for another's lock.
	d.db.SetMaxOpenConns(1)
	if err := d.migrate(ctx, migrations); err != nil {
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}
	if err := d.loadOwner(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

// Close closes the file. Another process can then open it.
func (d *Database) Close() error {
	var err error
	if d.db != nil {
		err = d.db.Close()
	}
	return errors.Join(err, d.lock.Close())
}

// OwnerID marks what this installation makes, so that it never touches another's.
func (d *Database) OwnerID() string { return d.owner }

func (d *Database) migrate(ctx context.Context, scripts fs.FS) error {
	files, err := fs.Glob(scripts, "migrations/*.sql")
	if err != nil {
		return err
	}
	slices.Sort(files)
	var done int
	if err := d.Connection(ctx).QueryRowContext(ctx, "PRAGMA user_version").Scan(&done); err != nil {
		return err
	}
	if done > len(files) {
		return errors.New("a newer version of Minke has written this file")
	}
	for i, file := range files[done:] {
		script, err := fs.ReadFile(scripts, file)
		if err != nil {
			return err
		}
		err = TransactionManager{d}.WithTransaction(ctx, func(ctx context.Context) error {
			if _, err := d.Connection(ctx).ExecContext(ctx, string(script)); err != nil {
				return err
			}
			_, err := d.Connection(ctx).ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", done+i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	return nil
}

func (d *Database) loadOwner(ctx context.Context) error {
	if _, err := d.Connection(ctx).ExecContext(ctx, "INSERT OR IGNORE INTO installation (id, owner) VALUES (1, ?)", rand.Text()); err != nil {
		return err
	}
	return d.Connection(ctx).QueryRowContext(ctx, "SELECT owner FROM installation").Scan(&d.owner)
}
