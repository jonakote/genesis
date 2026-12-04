package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ErrMemoryConflict means memory changed outside the snapshot used for a write.
var ErrMemoryConflict = errors.New("memory file changed since it was read")

// MemorySnapshot binds the file contents to a version for a later write.
type MemorySnapshot struct {
	Content string
	Version string
}

type memoryLockEntry struct {
	mu   sync.Mutex
	refs int
}

var memoryLockTable = struct {
	sync.Mutex
	entries map[string]*memoryLockEntry
}{entries: make(map[string]*memoryLockEntry)}

func lockMemoryFile(path string) func() {
	memoryLockTable.Lock()
	entry := memoryLockTable.entries[path]
	if entry == nil {
		entry = &memoryLockEntry{}
		memoryLockTable.entries[path] = entry
	}
	entry.refs++
	memoryLockTable.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		memoryLockTable.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(memoryLockTable.entries, path)
		}
		memoryLockTable.Unlock()
	}
}

// ReadMemory returns strict UTF-8 contents and a content hash for a later write.
// A missing file is represented by an empty snapshot.
func (s *OrgStore) ReadMemory(ctx context.Context, name string) (MemorySnapshot, error) {
	path, err := s.memoryPath(name)
	if err != nil {
		return MemorySnapshot{}, err
	}
	var snapshot MemorySnapshot
	err = withFileLock(ctx, path, func() error {
		if err := rejectNonRegularFile(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read memory file: %w", err)
		}
		if !utf8.Valid(data) {
			return errors.New("memory file is not valid UTF-8")
		}
		snapshot = MemorySnapshot{Content: string(data), Version: memoryVersion(data)}
		return nil
	})
	return snapshot, err
}

// WriteMemory refuses stale or malformed on-disk contents, first preserving
// them in a timestamped recovery backup. maxChars counts Unicode code points.
func (s *OrgStore) WriteMemory(ctx context.Context, name, content, expectedVersion string, maxChars int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if maxChars < 1 {
		return errors.New("memory character budget must be positive")
	}
	if err := validateMemoryContent(content, maxChars); err != nil {
		return fmt.Errorf("invalid memory content: %w", err)
	}
	path, err := s.memoryPath(name)
	if err != nil {
		return err
	}
	unlock := lockMemoryFile(path)
	defer unlock()

	return withFileLock(ctx, path, func() error {
		currentInfoErr := rejectNonRegularFile(path)
		if errors.Is(currentInfoErr, os.ErrNotExist) {
			if expectedVersion != "" {
				return fmt.Errorf("%w: %s was removed; no current contents to back up", ErrMemoryConflict, name)
			}
		} else if currentInfoErr != nil {
			return fmt.Errorf("inspect memory file before write: %w", currentInfoErr)
		} else {
			current, readErr := os.ReadFile(path)
			if readErr != nil {
				return fmt.Errorf("read memory file before write: %w", readErr)
			}
			currentValid := utf8.Valid(current)
			if currentValid {
				currentValid = validateMemoryContent(string(current), maxChars) == nil
			}
			if !currentValid || memoryVersion(current) != expectedVersion {
				backupPath, backupErr := preserveMemoryBackup(path, current)
				if backupErr != nil {
					return fmt.Errorf("%w: could not preserve recovery backup: %v", ErrMemoryConflict, backupErr)
				}
				return fmt.Errorf("%w: %s; current contents saved to %s", ErrMemoryConflict, name, backupPath)
			}
		}

		if err := atomicWriteText(path, content, AtomicWriteOptions{}, nil); err != nil {
			return err
		}
		return nil
	})
}

func (s *OrgStore) memoryPath(name string) (string, error) {
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) ||
		!strings.HasSuffix(name, ".md") || name == ".md" || strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid memory filename %q", name)
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.') {
			return "", fmt.Errorf("invalid memory filename %q", name)
		}
	}
	if err := protectPrivateDir(s.orgDir); err != nil {
		return "", fmt.Errorf("protect org directory: %w", err)
	}
	memoryDir := filepath.Join(s.orgDir, "memory")
	if err := protectPrivateDir(memoryDir); err != nil {
		return "", fmt.Errorf("protect memory directory: %w", err)
	}
	return filepath.Join(memoryDir, name), nil
}

func protectPrivateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", path)
	}
	return os.Chmod(path, 0o700)
}

func rejectNonRegularFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a regular file", path)
	}
	return nil
}

func validateMemoryContent(content string, maxChars int) error {
	if !utf8.ValidString(content) {
		return errors.New("content is not valid UTF-8")
	}
	if utf8.RuneCountInString(content) > maxChars {
		return fmt.Errorf("content exceeds %d-character budget", maxChars)
	}
	if content == "" {
		return nil
	}
	for _, entry := range strings.Split(content, "\n§\n") {
		if strings.TrimSpace(entry) == "" {
			return errors.New("memory entries must not be empty")
		}
	}
	return nil
}

func memoryVersion(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func preserveMemoryBackup(path string, data []byte) (string, error) {
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	for attempt := 0; attempt < 100; attempt++ {
		suffix := stamp
		if attempt > 0 {
			suffix = fmt.Sprintf("%s-%d", stamp, attempt)
		}
		backupPath := path + ".bak-" + suffix
		if _, err := os.Lstat(backupPath); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err := AtomicWriteText(backupPath, string(data), AtomicWriteOptions{}); err != nil {
			return "", err
		}
		return backupPath, nil
	}
	return "", errors.New("could not allocate a unique backup name")
}
