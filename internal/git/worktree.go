package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Worktree is one entry of `git worktree list --porcelain`.
type Worktree struct {
	Path string
	// Branch is the short name of the checked-out branch, or "" when detached.
	Branch string
}

// Worktrees lists every worktree registered with the repository at repoDir,
// the main checkout included.
func Worktrees(ctx context.Context, repoDir string) ([]Worktree, error) {
	// -z ends each field with NUL, so a path may hold a newline.
	out, err := capture(ctx, repoDir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var list []Worktree
	for line := range strings.SplitSeq(out, "\x00") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			list = append(list, Worktree{Path: strings.TrimPrefix(line, "worktree ")})
		case strings.HasPrefix(line, "branch ") && len(list) > 0:
			list[len(list)-1].Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		}
	}
	return list, nil
}

// AddDetachedNoCheckout registers path as a detached linked worktree of
// repoDir's HEAD without checking out any files.
func AddDetachedNoCheckout(ctx context.Context, repoDir, path string) error {
	return run(ctx, repoDir, "worktree", "add", "--quiet", "--no-checkout", "--detach", path)
}

// SparseCheckoutOnly restricts the checkout at dir to the given non-cone
// patterns and populates the working tree from HEAD.
func SparseCheckoutOnly(ctx context.Context, dir string, patterns ...string) error {
	if err := run(ctx, dir, append([]string{"sparse-checkout", "set", "--no-cone"}, patterns...)...); err != nil {
		return err
	}
	return run(ctx, dir, "reset", "--quiet", "--hard")
}

// ExpectFilesOutsideSparse tells git, for the repo that dir belongs to, that
// files present at paths outside a sparse checkout's patterns are expected.
// Without it git drops the skip-worktree bit from any such path it finds on
// disk and then reports the file as modified. A repo that already has the
// setting is left alone: every write replaces the repo's config file, and git
// fails instead of waiting when another process is replacing it.
func ExpectFilesOutsideSparse(ctx context.Context, dir string) error {
	const key = "sparse.expectFilesOutsideOfPatterns"
	// Exit 1 is git's answer for a key the repo's config does not hold.
	out, ok, err := captureAnswer(ctx, dir, 1, "config", "--local", "--type=bool", "--get", key)
	if err != nil {
		return err
	}
	if ok && strings.TrimSpace(out) == "true" {
		return nil
	}
	return run(ctx, dir, "config", "--local", key, "true")
}

// AddWorktree checks out an existing branch at path as a linked worktree of repoDir.
func AddWorktree(ctx context.Context, repoDir, path, branch string) error {
	return run(ctx, repoDir, "worktree", "add", "--quiet", path, branch)
}

// AddWorktreeNewBranch creates branch at base and checks it out at path as a
// linked worktree of repoDir.
func AddWorktreeNewBranch(ctx context.Context, repoDir, path, branch, base string) error {
	return run(ctx, repoDir, "worktree", "add", "--quiet", "-b", branch, path, base)
}

// RemoveWorktreeForce unregisters the linked worktree at path and deletes its
// files, discarding any local changes, then prunes stale registrations.
func RemoveWorktreeForce(ctx context.Context, repoDir, path string) error {
	removeErr := run(ctx, repoDir, "worktree", "remove", "--force", "--force", path)
	return errors.Join(removeErr, run(ctx, repoDir, "worktree", "prune"))
}

// RemoveWorktree unregisters the linked worktree at path and deletes its
// files. git refuses when the worktree has local changes or is locked.
func RemoveWorktree(ctx context.Context, repoDir, path string) error {
	return run(ctx, repoDir, "worktree", "remove", path)
}

// PruneWorktrees drops registrations of linked worktrees whose directories
// are gone.
func PruneWorktrees(ctx context.Context, repoDir string) error {
	return run(ctx, repoDir, "worktree", "prune")
}

// RepairWorktree reconnects repoDir's registration of the linked worktree at
// path after either side moved.
func RepairWorktree(ctx context.Context, repoDir, path string) error {
	return run(ctx, repoDir, "worktree", "repair", path)
}

// IsDirty reports whether the checkout at dir has modified, staged or
// untracked (not ignored) files.
func IsDirty(ctx context.Context, dir string) (bool, error) {
	out, err := capture(ctx, dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// UniqueCommits counts the commits on branch that no other local branch,
// tag or remote-tracking branch reaches: the work lost if branch is deleted.
// Worktree HEADs are deliberately not counted as other refs.
func UniqueCommits(ctx context.Context, repoDir, branch string) (int, error) {
	out, err := capture(ctx, repoDir, "rev-list", "--count", "refs/heads/"+branch,
		"--not", "--exclude="+branch, "--branches", "--tags", "--remotes")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count printed %q: %w", strings.TrimSpace(out), err)
	}
	return n, nil
}

// DetachedUniqueCommits counts the commits on the detached HEAD of the
// worktree at dir that no local branch, tag or remote-tracking branch
// reaches: the work lost if that worktree is removed.
func DetachedUniqueCommits(ctx context.Context, dir string) (int, error) {
	out, err := capture(ctx, dir, "rev-list", "--count", "HEAD", "--not", "--branches", "--tags", "--remotes")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("git rev-list --count printed %q: %w", strings.TrimSpace(out), err)
	}
	return n, nil
}

// DeleteBranch force-deletes a local branch.
func DeleteBranch(ctx context.Context, repoDir, branch string) error {
	return run(ctx, repoDir, "branch", "--quiet", "-D", branch)
}

// ErrNotFound reports that a ref does not resolve to a commit.
var ErrNotFound = errors.New("not found")

// ErrInvalidBranchName reports a name git does not accept as a branch.
var ErrInvalidBranchName = errors.New("not a valid git branch name")

// captureAnswer runs git like capture, except that a normal exit with
// answerCode is git's answer to the question asked (no such ref, invalid
// name) and comes back as ok == false with a nil error.
func captureAnswer(ctx context.Context, cwd string, answerCode int, args ...string) (out string, ok bool, err error) {
	out, err = capture(ctx, cwd, args...)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == answerCode {
		return "", false, nil
	}
	return out, err == nil, err
}

// BranchExists reports whether refs/heads/<branch> exists in repoDir.
func BranchExists(ctx context.Context, repoDir, branch string) (bool, error) {
	_, ok, err := captureAnswer(ctx, repoDir, 1, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return ok, err
}

// ResolveCommit resolves ref to a full commit id in repoDir, failing with
// ErrNotFound when ref names no commit there.
func ResolveCommit(ctx context.Context, repoDir, ref string) (string, error) {
	out, ok, err := captureAnswer(ctx, repoDir, 1, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%q is not a commit in %s: %w", ref, repoDir, ErrNotFound)
	}
	return strings.TrimSpace(out), nil
}

// CheckBranchName fails with ErrInvalidBranchName when name is not a valid
// branch name.
func CheckBranchName(ctx context.Context, name string) error {
	_, ok, err := captureAnswer(ctx, "", 128, "check-ref-format", "--branch", name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%q is %w", name, ErrInvalidBranchName)
	}
	return nil
}

// OperationInProgress names the multi-step operation (merge, rebase,
// cherry-pick, revert) the checkout at dir is in the middle of, or "" if none.
func OperationInProgress(ctx context.Context, dir string) (string, error) {
	for _, op := range []struct{ name, path string }{
		{"merge", "MERGE_HEAD"},
		{"rebase", "rebase-merge"},
		{"rebase", "rebase-apply"},
		{"cherry-pick", "CHERRY_PICK_HEAD"},
		{"revert", "REVERT_HEAD"},
	} {
		out, err := capture(ctx, dir, "rev-parse", "--git-path", op.path)
		if err != nil {
			return "", err
		}
		p := strings.TrimSpace(out)
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		if _, err := os.Stat(p); err == nil {
			return op.name, nil
		}
	}
	return "", nil
}
