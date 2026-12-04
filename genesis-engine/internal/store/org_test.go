package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMemoryWriteCreatesPrivateSidecarLock(t *testing.T) {
	org, err := OpenOrg(context.Background(), t.TempDir(), "org_memory_lock")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()
	snapshot, err := org.ReadMemory(context.Background(), "org.md")
	if err != nil {
		t.Fatalf("ReadMemory() error = %v", err)
	}
	if err := org.WriteMemory(context.Background(), "org.md", "entry", snapshot.Version, 100); err != nil {
		t.Fatalf("WriteMemory() error = %v", err)
	}
	lockPath := filepath.Join(org.OrgDir(), "memory", "org.md.lock")
	info, err := os.Stat(lockPath)
	if err != nil {
		t.Fatalf("sidecar lock file was not created: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("sidecar lock is not a regular file: %v", info.Mode())
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("sidecar lock permissions = %04o, want 0600", got)
	}
}

func TestMemoryWriteEnforcesBudgetUTF8AndEntryBoundaries(t *testing.T) {
	org, err := OpenOrg(context.Background(), t.TempDir(), "org_memory_validation")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()

	cases := []struct {
		name    string
		content string
		budget  int
	}{
		{name: "unicode rune budget", content: "🙂x", budget: 1},
		{name: "empty delimiter entry", content: "entry\n§\n", budget: 100},
		{name: "invalid UTF-8", content: string([]byte{0xff}), budget: 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := org.WriteMemory(context.Background(), "org.md", tc.content, "", tc.budget); err == nil {
				t.Fatal("WriteMemory() error = nil, want validation error")
			}
		})
	}
	if _, err := os.Stat(filepath.Join(org.OrgDir(), "memory", "org.md")); !os.IsNotExist(err) {
		t.Fatalf("invalid memory write created a file: stat error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(org.OrgDir(), "memory", "org.md"), []byte{0xff}, 0o600); err != nil {
		t.Fatalf("write malformed UTF-8 fixture: %v", err)
	}
	if _, err := org.ReadMemory(context.Background(), "org.md"); err == nil {
		t.Fatal("ReadMemory() accepted malformed UTF-8")
	}
}

func TestMemoryAccessRejectsTraversalAndSymlinkedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	org, err := OpenOrg(context.Background(), t.TempDir(), "org_memory_paths")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()
	if _, err := org.ReadMemory(context.Background(), "../outside.md"); err == nil {
		t.Fatal("ReadMemory() accepted path traversal")
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "org.md"), []byte("outside"), 0o600); err != nil {
		t.Fatalf("write outside fixture: %v", err)
	}
	outLock := filepath.Join(outside, "outside.lock")
	if err := os.WriteFile(outLock, []byte("protected lock target"), 0o600); err != nil {
		t.Fatalf("write outside lock fixture: %v", err)
	}
	memoryDir := filepath.Join(org.OrgDir(), "memory")
	lockPath := filepath.Join(memoryDir, "org.md.lock")
	if err := os.Symlink(outLock, lockPath); err != nil {
		t.Fatalf("create lock symlink: %v", err)
	}
	if _, err := org.ReadMemory(context.Background(), "org.md"); err == nil {
		t.Fatal("ReadMemory() accepted a symlinked lock file")
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatalf("remove lock symlink: %v", err)
	}

	backupDir := filepath.Join(org.OrgDir(), "memory-original")
	if err := os.Rename(memoryDir, backupDir); err != nil {
		t.Fatalf("move original memory directory: %v", err)
	}
	if err := os.Symlink(outside, memoryDir); err != nil {
		t.Fatalf("create symlinked memory directory: %v", err)
	}
	if _, err := org.ReadMemory(context.Background(), "org.md"); err == nil {
		t.Fatal("ReadMemory() followed symlinked memory directory")
	}
	if err := org.WriteMemory(context.Background(), "org.md", "replacement", "", 100); err == nil {
		t.Fatal("WriteMemory() followed symlinked memory directory")
	}
	got, err := os.ReadFile(filepath.Join(outside, "org.md"))
	if err != nil {
		t.Fatalf("read outside fixture: %v", err)
	}
	if string(got) != "outside" {
		t.Fatalf("outside file was modified: %q", got)
	}
}

func TestMemoryConcurrentWritersDoNotClobberEachOther(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	first, err := OpenOrg(ctx, home, "org_memory_concurrent")
	if err != nil {
		t.Fatalf("open first store: %v", err)
	}
	defer first.Close()
	second, err := OpenOrg(ctx, home, "org_memory_concurrent")
	if err != nil {
		t.Fatalf("open second store: %v", err)
	}
	defer second.Close()
	firstSnapshot, err := first.ReadMemory(ctx, "org.md")
	if err != nil {
		t.Fatalf("read first snapshot: %v", err)
	}
	secondSnapshot, err := second.ReadMemory(ctx, "org.md")
	if err != nil {
		t.Fatalf("read second snapshot: %v", err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		results <- first.WriteMemory(ctx, "org.md", "writer one", firstSnapshot.Version, 100)
	}()
	go func() {
		<-start
		results <- second.WriteMemory(ctx, "org.md", "writer two", secondSnapshot.Version, 100)
	}()
	close(start)
	firstErr, secondErr := <-results, <-results
	if (firstErr == nil) == (secondErr == nil) {
		t.Fatalf("want one successful write and one conflict; results = %v, %v", firstErr, secondErr)
	}
	conflict := firstErr
	if conflict == nil {
		conflict = secondErr
	}
	if !errors.Is(conflict, ErrMemoryConflict) {
		t.Fatalf("losing writer error = %v, want ErrMemoryConflict", conflict)
	}
	final, err := first.ReadMemory(ctx, "org.md")
	if err != nil {
		t.Fatalf("read final memory: %v", err)
	}
	if final.Content != "writer one" && final.Content != "writer two" {
		t.Fatalf("final memory content = %q, want one complete writer value", final.Content)
	}
	backups, err := filepath.Glob(filepath.Join(first.OrgDir(), "memory", "org.md.bak-*"))
	if err != nil {
		t.Fatalf("find backup: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("recovery backup count = %d, want 1", len(backups))
	}
}

func TestMemoryWriteDetectsExternalDriftAndPreservesBackup(t *testing.T) {
	ctx := context.Background()
	store, err := OpenOrg(ctx, t.TempDir(), "org_memory_drift")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer store.Close()

	snapshot, err := store.ReadMemory(ctx, "org.md")
	if err != nil {
		t.Fatalf("ReadMemory() error = %v", err)
	}
	if err := store.WriteMemory(ctx, "org.md", "first entry", snapshot.Version, 200); err != nil {
		t.Fatalf("initial WriteMemory() error = %v", err)
	}
	snapshot, err = store.ReadMemory(ctx, "org.md")
	if err != nil {
		t.Fatalf("ReadMemory() after initial write: %v", err)
	}

	path := filepath.Join(store.OrgDir(), "memory", "org.md")
	external := "edited outside Genesis"
	if err := os.WriteFile(path, []byte(external), 0o600); err != nil {
		t.Fatalf("simulate external edit: %v", err)
	}
	err = store.WriteMemory(ctx, "org.md", "stale replacement", snapshot.Version, 200)
	if !errors.Is(err, ErrMemoryConflict) {
		t.Fatalf("WriteMemory() error = %v, want ErrMemoryConflict", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read externally edited file: %v", err)
	}
	if string(current) != external {
		t.Fatalf("external file content = %q, want preserved %q", current, external)
	}
	backups, err := filepath.Glob(path + ".bak-*")
	if err != nil {
		t.Fatalf("find recovery backup: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("recovery backup count = %d, want 1", len(backups))
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatalf("read recovery backup: %v", err)
	}
	if string(backup) != external {
		t.Fatalf("backup content = %q, want %q", backup, external)
	}
}

func TestOpenOrgQuarantinesCorruptDatabaseAndCreatesFreshStore(t *testing.T) {
	home := t.TempDir()
	healthy, err := OpenOrg(context.Background(), home, "org_healthy")
	if err != nil {
		t.Fatalf("open healthy org: %v", err)
	}
	if _, err := healthy.DB().Exec(`INSERT INTO workers (id, name, kind, adapter_type, created_at, updated_at) VALUES ('keep', 'healthy', 'adapter', 'cli', 'now', 'now')`); err != nil {
		t.Fatalf("seed healthy org: %v", err)
	}
	if err := healthy.Close(); err != nil {
		t.Fatalf("close healthy org: %v", err)
	}

	orgDir := filepath.Join(home, "orgs", "org_corrupt")
	if err := os.MkdirAll(orgDir, 0o700); err != nil {
		t.Fatalf("create org directory: %v", err)
	}
	dbPath := filepath.Join(orgDir, "state.db")
	if err := os.WriteFile(dbPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt database fixture: %v", err)
	}

	store, err := OpenOrg(context.Background(), home, "org_corrupt")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v, want recovery with fresh database", err)
	}
	defer store.Close()
	if store.RecoveryNotice() == "" {
		t.Fatal("RecoveryNotice() is empty, want corruption warning")
	}
	if _, err := store.DB().Query(`SELECT version FROM schema_migrations`); err != nil {
		t.Fatalf("fresh database was not migrated: %v", err)
	}
	quarantined, err := filepath.Glob(filepath.Join(orgDir, "state.db.corrupt-*"))
	if err != nil {
		t.Fatalf("find quarantined database: %v", err)
	}
	if len(quarantined) != 1 {
		t.Fatalf("quarantined database count = %d, want 1", len(quarantined))
	}
	if filepath.Dir(quarantined[0]) != orgDir {
		t.Fatalf("quarantined database escaped org directory: %q", quarantined[0])
	}
	preserved, err := os.ReadFile(quarantined[0])
	if err != nil {
		t.Fatalf("read quarantined database: %v", err)
	}
	if string(preserved) != "not a sqlite database" {
		t.Fatalf("quarantined database content = %q, want original corrupt bytes", preserved)
	}
	healthy, err = OpenOrg(context.Background(), home, "org_healthy")
	if err != nil {
		t.Fatalf("reopen healthy org: %v", err)
	}
	defer healthy.Close()
	var name string
	if err := healthy.DB().QueryRow(`SELECT name FROM workers WHERE id='keep'`).Scan(&name); err != nil {
		t.Fatalf("read healthy org after quarantine: %v", err)
	}
	if name != "healthy" {
		t.Fatalf("healthy org row changed during quarantine: %q", name)
	}
}

func TestOpenOrgKeepsExistingHomeModeAndProtectsOrgRoot(t *testing.T) {
	home := filepath.Join(t.TempDir(), "genesis-home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatalf("create home fixture: %v", err)
	}
	store, err := OpenOrg(context.Background(), home, "org_private_home")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer store.Close()
	info, err := os.Stat(home)
	if err != nil {
		t.Fatalf("stat home: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Fatalf("existing home permissions changed to %04o, want preserved 0755", got)
	}
	info, err = os.Stat(filepath.Join(home, "orgs"))
	if err != nil {
		t.Fatalf("stat orgs directory: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("orgs directory permissions = %04o, want 0700", got)
	}
}

func TestOpenOrgCreatesMigratedDatabase(t *testing.T) {
	home := t.TempDir()
	orgID := "org_alpha"

	s, err := OpenOrg(context.Background(), home, orgID)
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer s.Close()

	orgDir := filepath.Join(home, "orgs", orgID)
	for _, dir := range []string{"memory", "skills", "specs", "steering", "credentials", "archives"} {
		info, err := os.Stat(filepath.Join(orgDir, dir))
		if err != nil {
			t.Fatalf("expected org directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Errorf("%q is not a directory", dir)
		}
		if got := info.Mode().Perm(); got != 0o700 {
			t.Errorf("directory %q permissions = %04o, want 0700", dir, got)
		}
	}

	configInfo, err := os.Stat(filepath.Join(orgDir, "config.yaml"))
	if err != nil {
		t.Fatalf("config.yaml was not created: %v", err)
	}
	if got := configInfo.Mode().Perm(); got != 0o600 {
		t.Errorf("config.yaml permissions = %04o, want 0600", got)
	}

	dbInfo, err := os.Stat(filepath.Join(orgDir, "state.db"))
	if err != nil {
		t.Fatalf("state.db was not created: %v", err)
	}
	if got := dbInfo.Mode().Perm(); got != 0o600 {
		t.Errorf("state.db permissions = %04o, want 0600", got)
	}

	var workerTableCount int
	if err := s.DB().QueryRowContext(context.Background(), `
		SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'workers'
	`).Scan(&workerTableCount); err != nil {
		t.Fatalf("query worker table: %v", err)
	}
	if workerTableCount != 1 {
		t.Fatalf("workers table count = %d, want 1", workerTableCount)
	}

	var migrationCount int
	if err := s.DB().QueryRowContext(context.Background(), `SELECT count(*) FROM schema_migrations`).Scan(&migrationCount); err != nil {
		t.Fatalf("query migration ledger: %v", err)
	}
	if migrationCount != 3 {
		t.Fatalf("migration count = %d, want 3", migrationCount)
	}
}

func TestOpenOrgMigrationsAreIdempotent(t *testing.T) {
	home := t.TempDir()
	first, err := OpenOrg(context.Background(), home, "org_repeat")
	if err != nil {
		t.Fatalf("first OpenOrg() error = %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	second, err := OpenOrg(context.Background(), home, "org_repeat")
	if err != nil {
		t.Fatalf("second OpenOrg() error = %v", err)
	}
	defer second.Close()
	var count int
	if err := second.DB().QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("query migration ledger: %v", err)
	}
	if count != 3 {
		t.Fatalf("migration count after reopen = %d, want 3", count)
	}
}

func TestOrgDatabasesAreIsolatedForReusedRecordIDs(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()

	first, err := OpenOrg(ctx, home, "org_first")
	if err != nil {
		t.Fatalf("open first org: %v", err)
	}
	if _, err := first.DB().ExecContext(ctx, `
		INSERT INTO workers (id, name, kind, adapter_type, created_at, updated_at)
		VALUES ('same-id', 'First org worker', 'adapter', 'cli', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert first org worker: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first org: %v", err)
	}

	second, err := OpenOrg(ctx, home, "org_second")
	if err != nil {
		t.Fatalf("open second org: %v", err)
	}
	defer second.Close()
	if _, err := second.DB().ExecContext(ctx, `
		INSERT INTO workers (id, name, kind, adapter_type, created_at, updated_at)
		VALUES ('same-id', 'Second org worker', 'adapter', 'cli', 'now', 'now')
	`); err != nil {
		t.Fatalf("same record ID should be valid in a separate org: %v", err)
	}
	var name string
	if err := second.DB().QueryRowContext(ctx, `SELECT name FROM workers WHERE id='same-id'`).Scan(&name); err != nil {
		t.Fatalf("read second org worker: %v", err)
	}
	if name != "Second org worker" {
		t.Fatalf("second org worker name = %q, want isolated value", name)
	}
}

func TestOpenOrgRejectsSymlinkedSQLiteSidecar(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	home := t.TempDir()
	orgDir := filepath.Join(home, "orgs", "org_sidecar")
	if err := os.MkdirAll(orgDir, 0o700); err != nil {
		t.Fatalf("create org directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(orgDir, "state.db"), nil, 0o600); err != nil {
		t.Fatalf("create database fixture: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside-wal")
	if err := os.WriteFile(outside, []byte("protected"), 0o600); err != nil {
		t.Fatalf("create outside fixture: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(orgDir, "state.db-wal")); err != nil {
		t.Fatalf("create WAL symlink: %v", err)
	}
	if _, err := OpenOrg(context.Background(), home, "org_sidecar"); err == nil {
		t.Fatal("OpenOrg() error = nil, want symlinked SQLite sidecar rejection")
	}
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("read outside file: %v", err)
	}
	if string(got) != "protected" {
		t.Fatalf("outside sidecar target changed: %q", got)
	}
}

func TestOpenOrgRejectsSymlinkedOrgDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	home := t.TempDir()
	outside := t.TempDir()
	orgsDir := filepath.Join(home, "orgs")
	if err := os.Mkdir(orgsDir, 0o700); err != nil {
		t.Fatalf("create orgs directory: %v", err)
	}
	link := filepath.Join(orgsDir, "org_link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("create symlink fixture: %v", err)
	}

	_, err := OpenOrg(context.Background(), home, "org_link")
	if err == nil {
		t.Fatal("OpenOrg() error = nil, want symlinked org directory rejection")
	}
	if _, err := os.Stat(filepath.Join(outside, "state.db")); !os.IsNotExist(err) {
		t.Fatalf("symlink target was modified: state.db stat error = %v", err)
	}
}

func TestOpenOrgRejectsPathTraversal(t *testing.T) {
	home := t.TempDir()
	_, err := OpenOrg(context.Background(), home, "../outside")
	if err == nil {
		t.Fatal("OpenOrg() error = nil, want invalid-org-ID error")
	}
	if _, err := os.Stat(filepath.Join(home, "outside")); !os.IsNotExist(err) {
		t.Fatalf("path traversal created an entry outside orgs/: stat error = %v", err)
	}
}

func TestOpenOrgEnforcesForeignKeys(t *testing.T) {
	s, err := OpenOrg(context.Background(), t.TempDir(), "org_fk")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer s.Close()

	_, err = s.DB().ExecContext(context.Background(), `
		INSERT INTO sessions (id, worker_id, created_at, updated_at)
		VALUES ('orphan-session', 'missing-worker', 'now', 'now')
	`)
	if err == nil {
		t.Fatal("insert with missing worker succeeded; foreign keys are not enforced")
	}
}

func TestAuditFTSIndexTracksUpdatesAndDeletes(t *testing.T) {
	store, err := OpenOrg(context.Background(), t.TempDir(), "org_audit_fts_updates")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer store.Close()
	ctx := context.Background()
	if _, err := store.DB().ExecContext(ctx, `INSERT INTO audit_log(id, actor, action, details_json, created_at) VALUES (?, ?, ?, ?, ?)`, "audit-1", "user:test", "auditbeforetoken", `{"note":"first"}`, "now"); err != nil {
		t.Fatalf("insert audit row: %v", err)
	}
	if _, err := store.DB().ExecContext(ctx, `UPDATE audit_log SET action = ?, details_json = ? WHERE id = ?`, "auditaftertoken", `{"note":"second"}`, "audit-1"); err != nil {
		t.Fatalf("update audit row: %v", err)
	}
	for _, test := range []struct {
		term string
		want int
	}{{"auditbeforetoken", 0}, {"auditaftertoken", 1}, {"second", 1}} {
		var count int
		if err := store.DB().QueryRowContext(ctx, `SELECT count(*) FROM audit_log_fts WHERE audit_log_fts MATCH ?`, test.term).Scan(&count); err != nil {
			t.Fatalf("search audit term %q: %v", test.term, err)
		}
		if count != test.want {
			t.Errorf("audit search %q count = %d, want %d", test.term, count, test.want)
		}
	}
	if _, err := store.DB().ExecContext(ctx, `DELETE FROM audit_log WHERE id = ?`, "audit-1"); err != nil {
		t.Fatalf("delete audit row: %v", err)
	}
	var afterDelete int
	if err := store.DB().QueryRowContext(ctx, `SELECT count(*) FROM audit_log_fts WHERE audit_log_fts MATCH 'auditaftertoken'`).Scan(&afterDelete); err != nil {
		t.Fatalf("search audit after delete: %v", err)
	}
	if afterDelete != 0 {
		t.Fatalf("audit FTS matches after delete = %d, want 0", afterDelete)
	}
}

func TestAuditLogIsIndexedForFTSSearch(t *testing.T) {
	s, err := OpenOrg(context.Background(), t.TempDir(), "org_audit_search")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer s.Close()

	if _, err := s.DB().ExecContext(context.Background(), `
		INSERT INTO audit_log (id, actor, action, details_json, created_at)
		VALUES ('audit-1', 'user:alpha', 'approval_granted', '{"note":"ironmeteor"}', 'now')
	`); err != nil {
		t.Fatalf("insert audit event: %v", err)
	}
	var matches int
	if err := s.DB().QueryRowContext(context.Background(),
		`SELECT count(*) FROM audit_log_fts WHERE audit_log_fts MATCH 'ironmeteor'`).Scan(&matches); err != nil {
		t.Fatalf("search audit FTS index: %v", err)
	}
	if matches != 1 {
		t.Fatalf("audit FTS matches = %d, want 1", matches)
	}
}

func TestMessageFTSIndexTracksContentChanges(t *testing.T) {
	s, err := OpenOrg(context.Background(), t.TempDir(), "org_search_update")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	_, err = s.DB().ExecContext(ctx, `
		INSERT INTO workers (id, name, kind, adapter_type, created_at, updated_at)
		VALUES ('worker-1', 'Agent', 'adapter', 'cli', 'now', 'now');
		INSERT INTO sessions (id, worker_id, created_at, updated_at)
		VALUES ('session-1', 'worker-1', 'now', 'now');
		INSERT INTO messages (id, session_id, role, content, created_at)
		VALUES ('message-1', 'session-1', 'user', 'oldsearchtoken', 'now');
	`)
	if err != nil {
		t.Fatalf("seed message: %v", err)
	}

	if _, err := s.DB().ExecContext(ctx, `UPDATE messages SET content='newsearchtoken' WHERE id='message-1'`); err != nil {
		t.Fatalf("update message: %v", err)
	}
	var oldMatches, newMatches int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'oldsearchtoken'`).Scan(&oldMatches); err != nil {
		t.Fatalf("search old message content: %v", err)
	}
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'newsearchtoken'`).Scan(&newMatches); err != nil {
		t.Fatalf("search new message content: %v", err)
	}
	if oldMatches != 0 || newMatches != 1 {
		t.Fatalf("FTS after update: old=%d new=%d, want old=0 new=1", oldMatches, newMatches)
	}

	if _, err := s.DB().ExecContext(ctx, `DELETE FROM messages WHERE id='message-1'`); err != nil {
		t.Fatalf("delete message: %v", err)
	}
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'newsearchtoken'`).Scan(&newMatches); err != nil {
		t.Fatalf("search after delete: %v", err)
	}
	if newMatches != 0 {
		t.Fatalf("FTS after delete = %d, want 0", newMatches)
	}
}

func TestMessagesAreIndexedForFTSSearch(t *testing.T) {
	s, err := OpenOrg(context.Background(), t.TempDir(), "org_search")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer s.Close()

	ctx := context.Background()
	if _, err := s.DB().ExecContext(ctx, `
		INSERT INTO workers (id, name, kind, adapter_type, created_at, updated_at)
		VALUES ('worker-1', 'Agent', 'adapter', 'cli', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert worker: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx, `
		INSERT INTO sessions (id, worker_id, created_at, updated_at)
		VALUES ('session-1', 'worker-1', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx, `
		INSERT INTO messages (id, session_id, role, content, created_at)
		VALUES ('message-1', 'session-1', 'user', 'quartzneedle searchable content', 'now')
	`); err != nil {
		t.Fatalf("insert message: %v", err)
	}

	var matches int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'quartzneedle'`).Scan(&matches); err != nil {
		t.Fatalf("search message FTS index: %v", err)
	}
	if matches != 1 {
		t.Fatalf("FTS matches = %d, want 1", matches)
	}
}
