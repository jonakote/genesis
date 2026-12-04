package store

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

// OrgStore owns one org's SQLite database. The org path is derived only
// from a validated identifier under the configured Genesis home.
type OrgStore struct {
	orgDir         string
	db             *sql.DB
	recoveryNotice string
}

// OpenOrg creates the standard per-org directory layout, opens state.db,
// configures SQLite, and applies pending embedded migrations.
func OpenOrg(ctx context.Context, home, orgID string) (*OrgStore, error) {
	if err := validateOrgID(orgID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(home) == "" {
		return nil, errors.New("Genesis home must not be empty")
	}

	absHome, err := filepath.Abs(home)
	if err != nil {
		return nil, fmt.Errorf("resolve Genesis home: %w", err)
	}
	if err := os.MkdirAll(absHome, 0o700); err != nil {
		return nil, fmt.Errorf("create Genesis home: %w", err)
	}
	absHome, err = filepath.EvalSymlinks(absHome)
	if err != nil {
		return nil, fmt.Errorf("resolve Genesis home symlinks: %w", err)
	}
	orgsDir := filepath.Join(absHome, "orgs")
	if err := ensurePrivateDir(orgsDir); err != nil {
		return nil, fmt.Errorf("create orgs directory: %w", err)
	}
	orgDir := filepath.Join(orgsDir, orgID)
	if err := ensurePrivateDir(orgDir); err != nil {
		return nil, fmt.Errorf("create org directory: %w", err)
	}
	for _, name := range []string{"memory", "skills", "specs", "steering", "credentials", "archives"} {
		if err := ensurePrivateDir(filepath.Join(orgDir, name)); err != nil {
			return nil, fmt.Errorf("create org %s directory: %w", name, err)
		}
	}
	if err := ensurePrivateFile(filepath.Join(orgDir, "config.yaml")); err != nil {
		return nil, fmt.Errorf("create org configuration: %w", err)
	}

	dbPath := filepath.Join(orgDir, "state.db")
	if err := ensurePrivateFile(dbPath); err != nil {
		return nil, fmt.Errorf("prepare org database: %w", err)
	}
	if err := ensurePrivateSQLiteSidecars(dbPath); err != nil {
		return nil, fmt.Errorf("prepare org database sidecars: %w", err)
	}

	db, err := openOrgDatabase(ctx, dbPath)
	recoveryNotice := ""
	if err != nil && isSQLiteCorruption(err) {
		quarantinedPath, quarantineErr := quarantineDatabase(orgDir, dbPath)
		if quarantineErr != nil {
			return nil, fmt.Errorf("corrupt database detected (%v); quarantine failed: %w", err, quarantineErr)
		}
		recoveryNotice = fmt.Sprintf("corrupt database quarantined at %s; a fresh database was created", quarantinedPath)
		if err := ensurePrivateFile(dbPath); err != nil {
			return nil, fmt.Errorf("create fresh database after quarantine: %w", err)
		}
		if err := ensurePrivateSQLiteSidecars(dbPath); err != nil {
			return nil, fmt.Errorf("prepare fresh database sidecars: %w", err)
		}
		db, err = openOrgDatabase(ctx, dbPath)
	}
	if err != nil {
		return nil, fmt.Errorf("open org database: %w", err)
	}
	if err := applyMigrations(ctx, db, migrationFS); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate org database: %w", err)
	}

	return &OrgStore{orgDir: orgDir, db: db, recoveryNotice: recoveryNotice}, nil
}

// DB returns the org-scoped database handle. Callers must not retain it
// after Close; the pool is configured for a single SQLite connection.
func (s *OrgStore) DB() *sql.DB { return s.db }

// OrgDir returns this store's private directory path.
func (s *OrgStore) OrgDir() string { return s.orgDir }

// RecoveryNotice is non-empty when a corrupt database was quarantined and
// this store was initialized from a fresh database. Callers should surface it.
func (s *OrgStore) RecoveryNotice() string { return s.recoveryNotice }

// Close releases the SQLite connection pool.
func (s *OrgStore) Close() error { return s.db.Close() }

var errCorruptDatabase = errors.New("SQLite integrity check failed")

func openOrgDatabase(ctx context.Context, dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := checkSQLiteIntegrity(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := configureSQLite(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func checkSQLiteIntegrity(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("SQLite integrity check: %w", err)
	}
	defer rows.Close()

	foundResult := false
	for rows.Next() {
		foundResult = true
		var result string
		if err := rows.Scan(&result); err != nil {
			return fmt.Errorf("read SQLite integrity result: %w", err)
		}
		if result != "ok" {
			return fmt.Errorf("%w: %s", errCorruptDatabase, result)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read SQLite integrity results: %w", err)
	}
	if !foundResult {
		return errors.New("SQLite integrity check returned no results")
	}
	return nil
}

func isSQLiteCorruption(err error) bool {
	if errors.Is(err, errCorruptDatabase) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"file is not a database", "database disk image is malformed", "malformed database schema"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func quarantineDatabase(orgDir, dbPath string) (string, error) {
	timestamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	for attempt := 0; attempt < 100; attempt++ {
		suffix := timestamp
		if attempt > 0 {
			suffix = fmt.Sprintf("%s-%d", timestamp, attempt)
		}
		mainTarget := dbPath + ".corrupt-" + suffix
		if _, err := os.Lstat(mainTarget); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		sources := []string{dbPath, dbPath + "-wal", dbPath + "-shm"}
		moved := make([][2]string, 0, len(sources))
		for _, source := range sources {
			if _, err := os.Lstat(source); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return "", err
			}
			target := source + ".corrupt-" + suffix
			if err := os.Rename(source, target); err != nil {
				for i := len(moved) - 1; i >= 0; i-- {
					_ = os.Rename(moved[i][1], moved[i][0])
				}
				return "", err
			}
			moved = append(moved, [2]string{source, target})
		}
		dir, err := os.Open(orgDir)
		if err != nil {
			return "", err
		}
		syncErr := dir.Sync()
		closeErr := dir.Close()
		if syncErr != nil {
			return "", syncErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		return mainTarget, nil
	}
	return "", errors.New("could not allocate a unique quarantine name")
}

func validateOrgID(orgID string) error {
	if orgID == "" || len(orgID) > 64 {
		return errors.New("org ID must contain 1 to 64 ASCII letters, digits, '_' or '-'")
	}
	for _, r := range orgID {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-') {
			return fmt.Errorf("invalid org ID %q: only ASCII letters, digits, '_' and '-' are allowed", orgID)
		}
	}
	return nil
}

func ensurePrivateDir(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("path is not a directory")
	}
	return os.Chmod(path, 0o700)
}

func ensurePrivateFile(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		f, createErr := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if createErr == nil {
			return f.Close()
		}
		if !errors.Is(createErr, os.ErrExist) {
			return createErr
		}
		info, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("database path is not a regular file")
	}
	return os.Chmod(path, 0o600)
}

func ensurePrivateSQLiteSidecars(dbPath string) error {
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

func configureSQLite(ctx context.Context, db *sql.DB) error {
	for _, pragma := range []string{
		`PRAGMA foreign_keys = ON`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			return fmt.Errorf("configure SQLite (%s): %w", pragma, err)
		}
	}
	return db.PingContext(ctx)
}

func applyMigrations(ctx context.Context, db *sql.DB, migrationFiles fs.FS) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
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
	for i := 1; i < len(migrations); i++ {
		if migrations[i].version == migrations[i-1].version {
			return fmt.Errorf("duplicate migration version %d (%q and %q)", migrations[i].version, migrations[i-1].name, migrations[i].name)
		}
	}
	expectedVersion := 1
	for _, m := range migrations {
		if m.version != expectedVersion {
			return fmt.Errorf("migration sequence gap: expected version %d, got %d", expectedVersion, m.version)
		}
		expectedVersion++
	}

	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("read schema migration ledger: %w", err)
	}
	current := 0
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read schema migration version: %w", err)
		}
		if version != current+1 {
			_ = rows.Close()
			return fmt.Errorf("migration ledger gap: expected version %d, got %d", current+1, version)
		}
		current = version
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read schema migration ledger: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close schema migration ledger: %w", err)
	}
	maxAvailable := 0
	if len(migrations) > 0 {
		maxAvailable = migrations[len(migrations)-1].version
	}
	if current > maxAvailable {
		return fmt.Errorf("database schema version %d is newer than this binary's latest migration %d", current, maxAvailable)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if m.version != current+1 {
			return fmt.Errorf("migration sequence gap: expected version %d, got %d", current+1, m.version)
		}
		script, err := fs.ReadFile(migrationFiles, filepath.ToSlash(filepath.Join("migrations", m.name)))
		if err != nil {
			return fmt.Errorf("read migration %q: %w", m.name, err)
		}
		if err := applyMigration(ctx, db, m.version, string(script)); err != nil {
			return fmt.Errorf("apply migration %q: %w", m.name, err)
		}
		current = m.version
	}
	return nil
}

type migration struct {
	version int
	name    string
}

func applyMigration(ctx context.Context, db *sql.DB, version int, script string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, script); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)`,
		version, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}
