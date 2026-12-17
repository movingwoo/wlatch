// Package store owns the SQLite file and its transactional schema.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

// Querier is satisfied by both a database and a transaction.
type Querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type DB struct {
	*sql.DB
	path string
	file os.FileInfo
}

// Pooled SQLite handles can still read an unlinked file. Check the live identity
// before authorizing requests so offline restores and lost access fail closed.
func (db *DB) CheckFile() error {
	info, err := os.Stat(db.path)
	if err != nil {
		return err
	}
	if !os.SameFile(db.file, info) || info.Mode().Perm()&0600 != 0600 {
		return errors.New("database file changed or inaccessible")
	}
	return unix.Access(db.path, unix.R_OK|unix.W_OK)
}

func Open(ctx context.Context, path string) (*DB, error) {
	return open(ctx, path, true)
}

// OpenExisting opens an initialized W-Latch database without creating a file.
func OpenExisting(ctx context.Context, path string) (*DB, error) {
	return open(ctx, path, false)
}

func open(ctx context.Context, path string, create bool) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if create {
		f, err := os.OpenFile(abs, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			if err = f.Close(); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	file, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !file.Mode().IsRegular() {
		return nil, errors.New("database must be a regular file")
	}
	if file.Mode().Perm() != 0600 {
		if err = os.Chmod(abs, 0600); err != nil {
			return nil, err
		}
	}

	params := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(ON)"}, "_txlock": {"immediate"}, "mode": {"rw"}}
	u := url.URL{Scheme: "file", Path: abs, RawQuery: params.Encode()}
	conn, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db := &DB{DB: conn, path: abs, file: file}
	db.SetMaxOpenConns(8)
	var mode string
	err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode)
	if err == nil && mode != "wal" {
		err = errors.New("SQLite WAL unavailable")
	}
	if err == nil {
		err = Write(ctx, db, func(tx *sql.Tx) error {
			var version int
			if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
				return err
			}
			switch version {
			case 0:
				if !create {
					return errors.New("database has no W-Latch schema")
				}
				if _, err := tx.ExecContext(ctx, schema); err != nil {
					return err
				}
				_, err := tx.ExecContext(ctx, "PRAGMA user_version=1")
				return err
			case 1:
				return nil
			default:
				return fmt.Errorf("unsupported database version %d", version)
			}
		})
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// BEGIN IMMEDIATE serializes decisions with other writers, including independent CLI processes.
func Write(ctx context.Context, db *DB, fn func(*sql.Tx) error) error {
	if err := db.CheckFile(); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func RandomBytes() []byte {
	b := make([]byte, 32)
	rand.Read(b)
	return b
}

func Token() string { return base64.RawURLEncoding.EncodeToString(RandomBytes()) }

func Hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func Cleanup(ctx context.Context, db *DB, now time.Time, idle time.Duration) error {
	return Write(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ? OR last_seen_at <= ?", now.UnixMilli(), now.Add(-idle).UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM invites WHERE expires_at <= ?", now.UnixMilli())
		return err
	})
}
