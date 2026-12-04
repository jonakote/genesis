package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUnencryptedOrgFileTypesRoundTripAtomically(t *testing.T) {
	org, err := OpenOrg(context.Background(), t.TempDir(), "org_files")
	if err != nil {
		t.Fatalf("OpenOrg() error = %v", err)
	}
	defer org.Close()

	files := map[string]string{
		"memory/org.md":                               "org memory entry",
		"memory/project-demo.md":                      "project memory entry",
		"memory/worker-agent.md":                      "worker memory entry",
		"skills/demo/SKILL.md":                        "---\nname: demo\ndescription: demo skill\n---\nbody",
		"skills/demo/scripts/run.sh":                  "#!/bin/sh\nprintf test",
		"skills/demo/references/reference.md":         "reference content",
		"skills/demo/templates/template.md":           "template content",
		"specs/node-1/requirements.md":                "requirements",
		"specs/node-1/design.md":                      "design",
		"specs/node-1/tasks.md":                       "tasks",
		"steering/project-demo.md":                    "project steering",
		"config.yaml":                                 "org:\n  name: demo\n",
		"archives/org_files-manual_test-20260101.gnx": "test archive bytes",
	}
	for relativePath, expected := range files {
		t.Run(relativePath, func(t *testing.T) {
			path := filepath.Join(org.OrgDir(), filepath.FromSlash(relativePath))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatalf("create parent: %v", err)
			}
			if err := AtomicWriteText(path, expected, AtomicWriteOptions{}); err != nil {
				t.Fatalf("AtomicWriteText() error = %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read round-trip file: %v", err)
			}
			if string(got) != expected {
				t.Fatalf("round-trip content = %q, want %q", got, expected)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatalf("stat round-trip file: %v", err)
			}
			if got := info.Mode().Perm(); got != 0o600 {
				t.Fatalf("new file permissions = %04o, want 0600", got)
			}
		})
	}
}
