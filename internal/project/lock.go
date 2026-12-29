package project

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// LockMeta takes an exclusive flock on the meta root directory, blocking
// until it is free. Without a lock file, it serialises across mws runs the
// read-decide-write of a Port slot allocation (ADR-0015) and the anchoring of
// a worktree root to the meta workspace repo (ADR-0011); other writes to the
// meta workspace do not take it. unlock releases it; closing the descriptor
// drops the lock, and a read-only directory descriptor has nothing to flush,
// so unlock reports no error. The kernel also drops the lock if the process
// dies while holding it.
//
// The lock belongs to the open descriptor, not the process: a caller that
// holds it must not call LockMeta again, or it waits on itself forever.
func LockMeta(metaRoot string) (unlock func(), err error) {
	dir, err := os.Open(metaRoot)
	if err != nil {
		return nil, fmt.Errorf("lock meta workspace: %w", err)
	}
	for {
		err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		dir.Close()
		return nil, fmt.Errorf("lock meta workspace %s: flock: %w", metaRoot, err)
	}
	return func() { dir.Close() }, nil
}
