// Package git wraps the few git plumbing operations mws needs.
//
// Each operation is implemented as a thin shell-out to /usr/bin/git so the user's
// SSH config, credential helpers, and aliases are honoured naturally.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// InitQuiet runs `git init -q` in dir, suppressing the normal banner.
func InitQuiet(ctx context.Context, dir string) error {
	return run(ctx, dir, "init", "-q")
}

// ErrNoIdentity reports that git has no author or committer identity, so it
// cannot create a commit.
var ErrNoIdentity = errors.New("git has no user identity configured")

// CheckIdentity returns ErrNoIdentity (wrapped) when git cannot name an
// author and committer for dir, the condition under which `git commit` fails.
func CheckIdentity(ctx context.Context, dir string) error {
	for _, v := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		if _, err := capture(ctx, dir, "var", v); err != nil {
			return fmt.Errorf("%w: %w", ErrNoIdentity, err)
		}
	}
	return nil
}

// CommitAll stages every non-ignored path in dir and commits it with message.
func CommitAll(ctx context.Context, dir, message string) error {
	if err := run(ctx, dir, "add", "-A"); err != nil {
		return err
	}
	return run(ctx, dir, "commit", "-q", "-m", message)
}

// Clone runs `git clone <src> <dst>`, streaming stdout/stderr through to the caller's.
func Clone(ctx context.Context, src, dst string) error {
	return runStreaming(ctx, "", "clone", src, dst)
}

// CloneSeeded clones url into dst as `git clone` does, taking the objects it
// can from the repos in seeds and downloading only the rest (Peer seeding,
// ADR-0018). Refs come from url alone, and dst keeps no link to a seed. git
// skips a seed it cannot use: a shallow one, or a path that is no repository.
// With live, git's output streams to stderr; without, it is kept for the
// error.
//
// The steps are separate commands because a single
// `git clone --reference --dissociate` fails at checkout on git 2.43 when a
// seed has a commit-graph and already holds the remote's HEAD commit. A
// failure leaves whatever was made at dst for the caller to remove.
func CloneSeeded(ctx context.Context, url, dst string, seeds []string, live bool) error {
	runGit := run
	if live {
		runGit = runStreaming
	}
	if len(seeds) == 0 {
		return runGit(ctx, "", "clone", url, dst)
	}
	args := []string{"clone", "--no-checkout"}
	for _, seed := range seeds {
		args = append(args, "--reference-if-able", seed)
	}
	if err := runGit(ctx, "", append(args, url, dst)...); err != nil {
		return err
	}
	if err := dissociate(ctx, dst, runGit); err != nil {
		return err
	}
	return runGit(ctx, dst, "checkout", "-q")
}

// dissociate copies into repoDir's own object store every object it reaches
// through an alternate, then drops the alternates, so the repo depends on
// nothing outside itself. `git repack` fails when a reachable object is
// missing, so its success means the copy is complete.
func dissociate(ctx context.Context, repoDir string, runGit func(context.Context, string, ...string) error) error {
	out, err := capture(ctx, repoDir, "rev-parse", "--git-path", "objects/info/alternates")
	if err != nil {
		return err
	}
	alternates := strings.TrimSpace(out)
	if !filepath.IsAbs(alternates) {
		alternates = filepath.Join(repoDir, alternates)
	}
	if _, err := os.Stat(alternates); errors.Is(err, os.ErrNotExist) {
		return nil // git could use none of the seeds
	} else if err != nil {
		return err
	}
	if err := runGit(ctx, repoDir, "repack", "-a", "-d", "-q"); err != nil {
		return err
	}
	return os.Remove(alternates)
}

// CurrentBranch returns the abbreviated HEAD ref for repoDir.
func CurrentBranch(ctx context.Context, repoDir string) (string, error) {
	out, err := capture(ctx, repoDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// DefaultBranch resolves the default branch of the given remote (or "origin" if empty)
// inside repoDir. Returns the short ref name (e.g., "main"), or an error.
func DefaultBranch(ctx context.Context, repoDir, remote string) (string, error) {
	if remote == "" {
		remote = "origin"
	}
	out, err := capture(ctx, repoDir, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD")
	if err == nil {
		// e.g. "origin/main" -> "main"
		s := strings.TrimSpace(out)
		if i := strings.Index(s, "/"); i >= 0 {
			return s[i+1:], nil
		}
		return s, nil
	}
	// Fall back to `git remote show` which queries the remote directly.
	out, err = capture(ctx, repoDir, "remote", "show", remote)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "HEAD branch:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "HEAD branch:")), nil
		}
	}
	return "", fmt.Errorf("could not determine default branch for remote %q", remote)
}

// Checkout runs `git checkout <ref>` in repoDir.
func Checkout(ctx context.Context, repoDir, ref string) error {
	return run(ctx, repoDir, "checkout", ref)
}

// run executes `git <args...>` in cwd, capturing combined output into the error on failure.
func run(ctx context.Context, cwd string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(buf.String()))
	}
	return nil
}

// runStreaming executes `git <args...>` with its output on stderr so the user
// sees progress live and mws's stdout stays reserved for results.
func runStreaming(ctx context.Context, cwd string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// capture executes `git <args...>` in cwd and returns stdout.
func capture(ctx context.Context, cwd string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(errBuf.String()))
	}
	return out.String(), nil
}
