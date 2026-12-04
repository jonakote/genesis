//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package store

import "context"

// Other targets use only the process-local memory lock; Genesis v1's
// concurrent engine deployment is supported on the POSIX targets above.
func withFileLock(ctx context.Context, _ string, action func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return action()
}
