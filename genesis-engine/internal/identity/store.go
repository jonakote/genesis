package identity

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store owns deployment-wide identities and organization membership metadata.
type Store struct {
	db   *sql.DB
	home string
}

// Open opens the deployment identity database and applies its versioned schema.
func Open(ctx context.Context, home string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(home) == "" {
		return nil, errors.New("deployment home is required")
	}
	absHome, err := filepath.Abs(home)
	if err != nil {
		return nil, fmt.Errorf("resolve deployment home: %w", err)
	}
	if err := os.MkdirAll(absHome, 0o700); err != nil {
		return nil, fmt.Errorf("create deployment home: %w", err)
	}
	info, err := os.Lstat(absHome)
	if err != nil {
		return nil, fmt.Errorf("inspect deployment home: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("deployment home must be a real directory")
	}
	if err := os.Chmod(absHome, 0o700); err != nil {
		return nil, fmt.Errorf("protect deployment home: %w", err)
	}

	dbPath := filepath.Join(absHome, "identity.db")
	if err := preparePrivateDatabaseFiles(dbPath); err != nil {
		return nil, fmt.Errorf("prepare identity database: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open identity database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	closeOnError := func(err error) (*Store, error) {
		_ = db.Close()
		return nil, err
	}
	for _, pragma := range []string{`PRAGMA foreign_keys = ON`, `PRAGMA journal_mode = WAL`, `PRAGMA busy_timeout = 5000`} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			return closeOnError(fmt.Errorf("configure identity SQLite (%s): %w", pragma, err))
		}
	}
	if err := applyMigrations(ctx, db, migrationFS); err != nil {
		return closeOnError(fmt.Errorf("migrate identity database: %w", err))
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM oidc_transactions WHERE expires_at <= ? OR consumed_at IS NOT NULL`, formatTime(time.Now().UTC())); err != nil {
		return closeOnError(fmt.Errorf("purge expired OIDC transactions: %w", err))
	}
	if err := preparePrivateDatabaseFiles(dbPath); err != nil {
		return closeOnError(fmt.Errorf("protect identity database files: %w", err))
	}
	return &Store{db: db, home: absHome}, nil
}

// DB returns the identity database. Callers must not retain it after Close.
func (s *Store) DB() *sql.DB { return s.db }

// Home returns the absolute deployment data directory.
func (s *Store) Home() string { return s.home }

// Close releases the SQLite connection pool.
func (s *Store) Close() error { return s.db.Close() }

func preparePrivateDatabaseFiles(dbPath string) error {
	info, err := os.Lstat(dbPath)
	if errors.Is(err, os.ErrNotExist) {
		f, createErr := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if createErr != nil && !errors.Is(createErr, os.ErrExist) {
			return createErr
		}
		if createErr == nil {
			if closeErr := f.Close(); closeErr != nil {
				return closeErr
			}
		}
		info, err = os.Lstat(dbPath)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("identity database path is not a regular file")
	}
	if err := os.Chmod(dbPath, 0o600); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		path := dbPath + suffix
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("SQLite sidecar %q is not a regular file", path)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return err
		}
	}
	return nil
}

type migration struct {
	version int
	name    string
}

func applyMigrations(ctx context.Context, db *sql.DB, migrationFiles fs.FS) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("initialize migration ledger: %w", err)
	}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	var migrations []migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		versionText, _, ok := strings.Cut(entry.Name(), "_")
		if !ok {
			return fmt.Errorf("invalid migration filename %q", entry.Name())
		}
		version, err := strconv.Atoi(versionText)
		if err != nil || version < 1 {
			return fmt.Errorf("invalid migration version in %q", entry.Name())
		}
		migrations = append(migrations, migration{version: version, name: entry.Name()})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	for i, migration := range migrations {
		if migration.version != i+1 {
			return fmt.Errorf("migration sequence gap: expected version %d, got %d", i+1, migration.version)
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("read migration ledger: %w", err)
	}
	applied := 0
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan migration ledger: %w", err)
		}
		applied++
		if version != applied {
			_ = rows.Close()
			return fmt.Errorf("migration ledger sequence gap: expected %d, got %d", applied, version)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate migration ledger: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close migration ledger: %w", err)
	}
	if applied > len(migrations) {
		return fmt.Errorf("database migration version %d is newer than this binary", applied)
	}
	for _, migration := range migrations {
		if migration.version <= applied {
			continue
		}
		contents, err := fs.ReadFile(migrationFiles, filepath.ToSlash(filepath.Join("migrations", migration.name)))
		if err != nil {
			return fmt.Errorf("read migration %q: %w", migration.name, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", migration.version, err)
		}
		if _, err := tx.ExecContext(ctx, string(contents)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("execute migration %d: %w", migration.version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES (?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))`, migration.version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", migration.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", migration.version, err)
		}
	}
	return nil
}
