package project

import (
	"testing"
	"time"
)

func TestLockMetaBlocksASecondHolderUntilUnlock(t *testing.T) {
	meta := t.TempDir()
	unlock, err := LockMeta(meta)
	if err != nil {
		t.Fatal(err)
	}

	type second struct {
		unlock func()
		err    error
	}
	got := make(chan second, 1)
	go func() {
		u, err := LockMeta(meta)
		got <- second{u, err}
	}()

	select {
	case <-got:
		t.Fatal("a second LockMeta returned while the first still held the lock")
	case <-time.After(100 * time.Millisecond):
	}

	unlock()
	select {
	case s := <-got:
		if s.err != nil {
			t.Fatal(s.err)
		}
		s.unlock()
	case <-time.After(10 * time.Second):
		t.Fatal("a second LockMeta did not return after the first unlocked")
	}
}

func TestLockMetaFailsForAMissingMetaRoot(t *testing.T) {
	if _, err := LockMeta(t.TempDir() + "/missing"); err == nil {
		t.Fatal("LockMeta of a missing directory returned no error")
	}
}
