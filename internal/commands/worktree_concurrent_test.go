package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sustinbebustin/mws/internal/project"
)

// runMWSProcess runs `mws <args>` from cwd as a child process. Unlike runMWS
// it does not change this process's working directory, so several can run at
// once.
func runMWSProcess(t *testing.T, cwd string, args ...string) mwsResult {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A run that waits on a lock nobody releases fails the test instead of
	// hanging it until the suite times out.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), cliEnv+"=1")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	res := mwsResult{}
	if err := cmd.Run(); err != nil {
		exit := &exec.ExitError{}
		ok := errors.As(err, &exit)
		if !ok {
			t.Errorf("run mws %v in %s: %v", args, cwd, err)
			return res
		}
		res.code = exit.ExitCode()
	}
	res.stdout, res.stderr = out.String(), errb.String()
	return res
}

// newConcurrently runs one `mws wt new <name> --no-setup` per name, all at
// once from the copy root, and returns the results in the order of names.
func newConcurrently(t *testing.T, f wtFixture, names []string) []mwsResult {
	t.Helper()
	results := make([]mwsResult, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() { results[i] = runMWSProcess(t, f.copy, "wt", "new", name, "--no-setup") })
	}
	wg.Wait()
	return results
}

// registersWorktree reports whether the git repository at repoDir lists path
// as one of its worktrees.
func registersWorktree(t *testing.T, repoDir, path string) bool {
	t.Helper()
	lines := strings.Split(gitT(t, repoDir, "worktree", "list", "--porcelain"), "\n")
	return slices.Contains(lines, "worktree "+path)
}

// assertManagedWorktree checks that name is a complete worktree: marked,
// anchored to the meta repo, and holding a worktree of each native repo.
func assertManagedWorktree(t *testing.T, f wtFixture, name string) {
	t.Helper()
	root := f.wtPath(name)
	if _, err := os.Stat(filepath.Join(root, project.WorktreeMarkerFileName)); err != nil {
		t.Errorf("worktree %s has no marker: %v", name, err)
	}
	if !registersWorktree(t, f.meta, root) {
		t.Errorf("the meta repo does not register worktree %s", name)
	}
	for _, folder := range []string{"backend", "frontend"} {
		if !registersWorktree(t, f.repo(folder), filepath.Join(root, folder)) {
			t.Errorf("%s does not register its checkout in worktree %s", folder, name)
		}
	}
}

func TestWtNewConcurrentCreatesOfOneNameKeepTheWinner(t *testing.T) {
	f := seedWtWorkspace(t)
	results := newConcurrently(t, f, []string{"same", "same", "same", "same"})

	created := 0
	for i, res := range results {
		switch res.code {
		case 0:
			if got := res.lastLine(); got != f.wtPath("same") {
				t.Errorf("run %d printed %q, want %q", i, got, f.wtPath("same"))
			}
			if !strings.Contains(res.stderr, "Reused existing worktree") {
				created++
			}
		case 3:
		default:
			t.Errorf("run %d: exit %d, want 0 (created or reused) or 3 (refused)\nstderr: %s", i, res.code, res.stderr)
		}
	}
	if created != 1 {
		t.Errorf("%d runs created the worktree, want exactly 1", created)
	}
	assertManagedWorktree(t, f, "same")
}

func TestWtNewInACopyHoldingAPortSlot(t *testing.T) {
	f := seedWtWorkspace(t)
	fakeListeners(t)
	f.cfg.Ports = freePortTable(t)
	f.saveConfig(t)
	mustPorts(t, f.meta, "claim", "c")

	res := runMWSProcess(t, f.copy, "wt", "new", "x", "--no-setup")
	if res.code != 0 {
		t.Fatalf("wt new in a copy holding a slot: exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertManagedWorktree(t, f, "x")
}

func TestWtNewLeavesASettledMetaConfigUntouched(t *testing.T) {
	f := seedWtWorkspace(t)
	mustNew(t, f.copy, "first", "--no-setup")
	cfgPath := filepath.Join(f.meta, ".git", "config")
	before, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	content := readFile(t, cfgPath)

	mustNew(t, f.copy, "second", "--no-setup")

	after, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	// git rewrites its config through a lock file and a rename, so a write
	// shows as a new file even when the bytes and the timestamp match.
	if !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("a second create rewrote %s", cfgPath)
	}
	if got := readFile(t, cfgPath); got != content {
		t.Errorf("a second create changed %s:\n%s\nwant:\n%s", cfgPath, got, content)
	}
}

func TestWtNewConcurrentCreatesAllSucceed(t *testing.T) {
	f := seedWtWorkspace(t)
	// The first round also covers the first worktrees a meta workspace ever
	// gets, where git upgrades the meta repo's config format.
	for round := range 3 {
		names := make([]string, 8)
		for i := range names {
			names[i] = fmt.Sprintf("r%dn%d", round, i)
		}
		for i, res := range newConcurrently(t, f, names) {
			if res.code != 0 {
				t.Errorf("wt new %s: exit %d\nstderr: %s", names[i], res.code, res.stderr)
				continue
			}
			if got := res.lastLine(); got != f.wtPath(names[i]) {
				t.Errorf("wt new %s printed %q, want %q", names[i], got, f.wtPath(names[i]))
			}
			assertManagedWorktree(t, f, names[i])
		}
	}
}
