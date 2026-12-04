package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// AtomicWriteOptions controls protection applied to an atomically replaced
// text file. Secret files are always written with owner-only permissions.
type AtomicWriteOptions struct {
	Secret bool
}

// AtomicWriteText replaces path without exposing a partially written file.
// Existing non-secret files retain their permission bits; new files and
// secret files are created with mode 0600.
func AtomicWriteText(path, content string, options AtomicWriteOptions) error {
	return atomicWriteText(path, content, options, nil)
}

func atomicWriteText(path, content string, options AtomicWriteOptions, beforeRename func() error) error {
	dir := filepath.Dir(path)
	mode := os.FileMode(0o600)
	if !options.Secret {
		info, err := os.Lstat(path)
		switch {
		case err == nil:
			if !info.Mode().IsRegular() {
				return fmt.Errorf("atomic write target %q is not a regular file", path)
			}
			mode = info.Mode().Perm()
		case errors.Is(err, os.ErrNotExist):
			// Keep new files private by default.
		case err != nil:
			return fmt.Errorf("inspect atomic write target: %w", err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".genesis-write-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set temporary file permissions: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			return fmt.Errorf("before atomic rename: %w", err)
		}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("atomically replace file: %w", err)
	}
	renamed = true

	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open parent directory for sync: %w", err)
	}
	if err := dirFile.Sync(); err != nil {
		_ = dirFile.Close()
		return fmt.Errorf("sync parent directory: %w", err)
	}
	if err := dirFile.Close(); err != nil {
		return fmt.Errorf("close parent directory: %w", err)
	}
	return nil
}
