package store

import (
	"context"
	"database/sql"
	"testing"
	"testing/fstest"
)

func TestMigrationRunnerRejectsMissingAppliedMigrationFile(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	complete := fstest.MapFS{
		"migrations/0001_first.sql":  &fstest.MapFile{Data: []byte("CREATE TABLE first_table (id TEXT);")},
		"migrations/0002_second.sql": &fstest.MapFile{Data: []byte("CREATE TABLE second_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, complete); err != nil {
		t.Fatalf("apply complete migration set: %v", err)
	}
	missing := fstest.MapFS{
		"migrations/0002_second.sql": &fstest.MapFile{Data: []byte("CREATE TABLE second_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, missing); err == nil {
		t.Fatal("applyMigrations() error = nil, want missing migration rejection")
	}
}

func TestMigrationRunnerRejectsGapsInVersionSequence(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	migrations := fstest.MapFS{
		"migrations/0001_first.sql": &fstest.MapFile{Data: []byte("CREATE TABLE first_table (id TEXT);")},
		"migrations/0003_third.sql": &fstest.MapFile{Data: []byte("CREATE TABLE third_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, migrations); err == nil {
		t.Fatal("applyMigrations() error = nil, want migration sequence gap rejection")
	}
	var tables int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('first_table', 'third_table')`).Scan(&tables); err != nil {
		t.Fatalf("query for partial migration DDL: %v", err)
	}
	if tables != 0 {
		t.Fatalf("migration gap applied %d tables before rejection", tables)
	}
}

func TestMigrationRunnerRejectsDuplicateVersions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	migrations := fstest.MapFS{
		"migrations/0001_first.sql":  &fstest.MapFile{Data: []byte("CREATE TABLE first_table (id TEXT);")},
		"migrations/0001_second.sql": &fstest.MapFile{Data: []byte("CREATE TABLE second_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, migrations); err == nil {
		t.Fatal("applyMigrations() error = nil, want duplicate migration version rejection")
	}
}

func TestMigrationRunnerRejectsGapsInAppliedLedger(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	migrations := fstest.MapFS{
		"migrations/0001_first.sql":  &fstest.MapFile{Data: []byte("CREATE TABLE first_table (id TEXT);")},
		"migrations/0002_second.sql": &fstest.MapFile{Data: []byte("CREATE TABLE second_table (id TEXT);")},
		"migrations/0003_third.sql":  &fstest.MapFile{Data: []byte("CREATE TABLE third_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, migrations); err != nil {
		t.Fatalf("apply initial migrations: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version=2`); err != nil {
		t.Fatalf("remove middle ledger version: %v", err)
	}
	if err := applyMigrations(context.Background(), db, migrations); err == nil {
		t.Fatal("applyMigrations() error = nil, want migration ledger gap rejection")
	}
}

func TestMigrationRunnerRejectsDatabaseNewerThanBinary(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	migrations := fstest.MapFS{
		"migrations/0001_init.sql": &fstest.MapFile{Data: []byte("CREATE TABLE first_table (id TEXT);")},
	}
	if err := applyMigrations(context.Background(), db, migrations); err != nil {
		t.Fatalf("apply initial migration: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (2, 'future')`); err != nil {
		t.Fatalf("record newer schema version: %v", err)
	}
	if err := applyMigrations(context.Background(), db, migrations); err == nil {
		t.Fatal("applyMigrations() error = nil, want newer-schema rejection")
	}
}

func TestMigrationFailureRollsBackDDLAndLedger(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	migrations := fstest.MapFS{
		"migrations/0001_broken.sql": &fstest.MapFile{Data: []byte(
			"CREATE TABLE transient (id INTEGER PRIMARY KEY); INSERT INTO missing_table VALUES (1);",
		)},
	}
	if err := applyMigrations(context.Background(), db, migrations); err == nil {
		t.Fatal("applyMigrations() error = nil, want failing migration error")
	}

	var created int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='transient'`).Scan(&created); err != nil {
		t.Fatalf("query transient table: %v", err)
	}
	if created != 0 {
		t.Fatalf("transient table survived failed migration: count = %d", created)
	}

	var applied int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("query migration ledger: %v", err)
	}
	if applied != 0 {
		t.Fatalf("failed migration recorded in ledger: count = %d", applied)
	}
}

func TestTaskNodeMigrationAddsInstructionFieldsAndBackfillsPositions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory SQLite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	versionOne := fstest.MapFS{
		"migrations/0001_init.sql": &fstest.MapFile{Data: []byte(`CREATE TABLE task_nodes (
			id TEXT PRIMARY KEY,
			graph_id TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`)},
	}
	if err := applyMigrations(context.Background(), db, versionOne); err != nil {
		t.Fatalf("apply version 1 schema: %v", err)
	}
	for _, node := range []struct{ id, created string }{
		{"node-b", "2026-01-02T00:00:00Z"},
		{"node-a", "2026-01-01T00:00:00Z"},
		{"node-c", "2026-01-02T00:00:00Z"},
	} {
		if _, err := db.Exec(`INSERT INTO task_nodes(id,graph_id,created_at) VALUES (?,?,?)`, node.id, "graph-1", node.created); err != nil {
			t.Fatalf("insert legacy node %s: %v", node.id, err)
		}
	}
	if err := applyMigrations(context.Background(), db, migrationFS); err != nil {
		t.Fatalf("apply task-node migration: %v", err)
	}
	rows, err := db.Query(`SELECT id,title,input_text,position FROM task_nodes ORDER BY position`)
	if err != nil {
		t.Fatalf("query migrated task nodes: %v", err)
	}
	defer rows.Close()
	want := []string{"node-a", "node-b", "node-c"}
	for position, expectedID := range want {
		if !rows.Next() {
			t.Fatalf("missing migrated node at position %d", position)
		}
		var id, title, input string
		var gotPosition int
		if err := rows.Scan(&id, &title, &input, &gotPosition); err != nil {
			t.Fatalf("scan migrated task node: %v", err)
		}
		if id != expectedID || title != "Task step" || input != "" || gotPosition != position {
			t.Fatalf("migrated node = (%q, %q, %q, %d), want (%q, Task step, empty, %d)", id, title, input, gotPosition, expectedID, position)
		}
	}
	if rows.Next() {
		t.Fatal("unexpected extra migrated task node")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read migrated task nodes: %v", err)
	}
}
