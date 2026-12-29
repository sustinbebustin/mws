package commands

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sustinbebustin/mws/internal/config"
)

// seedTransportMeta is a meta workspace whose frontend repo is served over
// file://, so cloning it goes through git's transport as a network clone
// does. Returns the meta root.
func seedTransportMeta(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	root := t.TempDir()
	meta := filepath.Join(root, "demo")
	mustMkdir(t, filepath.Join(meta, ".mws"))
	cfg := &config.Config{
		ProjectName: "demo",
		Repos:       []config.Repo{{Folder: "frontend", URL: "file://" + seedBareUpstream(t, root, "upstream-frontend")}},
	}
	if err := config.Save(meta, cfg); err != nil {
		t.Fatalf("config.Save: %v", err)
	}
	return meta
}

// cloneCopyT runs `mws clone <name>` in meta without setup or optional repos.
func cloneCopyT(t *testing.T, meta, name string, r Reporter) {
	t.Helper()
	withCwd(t, meta, func() {
		if err := runClone(context.Background(), r, discardOut, name, setupSkip, optionalChoice{kind: optionalNone}, false); err != nil {
			t.Fatalf("mws clone %s: %v", name, err)
		}
	})
}

func TestRunCloneSeededFromAPeerHoldsNoneOfItsUnpushedWork(t *testing.T) {
	meta := seedTransportMeta(t)
	cloneCopyT(t, meta, "one", nopReporter{})
	peer := filepath.Join(meta, "one", "frontend")
	gitT(t, peer, "switch", "-q", "-c", "private")
	mustWriteFile(t, filepath.Join(peer, "unpushed"), "x")
	gitT(t, peer, "add", "unpushed")
	gitT(t, peer, "commit", "-q", "-m", "unpushed")
	private := gitT(t, peer, "rev-parse", "private")

	cloneCopyT(t, meta, "two", nopReporter{})

	repo := filepath.Join(meta, "two", "frontend")
	if err := exec.Command("git", "-C", repo, "cat-file", "-e", private).Run(); err == nil {
		t.Errorf("the peer's unpushed commit %s is in the new copy's repo", private)
	}
	if got := gitT(t, repo, "branch", "--format=%(refname:short)"); got != "main" {
		t.Errorf("local branches = %q, want only main", got)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "objects", "info", "alternates")); err == nil {
		t.Error("the new copy's repo still links to the peer through objects/info/alternates")
	}
	if _, err := os.Stat(filepath.Join(repo, "x")); err != nil {
		t.Errorf("the default branch is not checked out: %v", err)
	}
}

func TestRunCloneFallsBackToTheRemoteWhenSeedingFails(t *testing.T) {
	meta := seedTransportMeta(t)
	cloneCopyT(t, meta, "one", nopReporter{})
	// The peer keeps its commit, so git counts on it for that history, but has
	// lost the tree and file the commit names.
	peer := filepath.Join(meta, "one", "frontend")
	commit, err := exec.Command("git", "-C", peer, "cat-file", "commit", "HEAD").Output()
	if err != nil {
		t.Fatalf("read the peer's commit: %v", err)
	}
	objects := filepath.Join(peer, ".git", "objects")
	if err := os.RemoveAll(objects); err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, objects)
	restore := exec.Command("git", "-C", peer, "hash-object", "-t", "commit", "-w", "--stdin")
	restore.Stdin = bytes.NewReader(commit)
	if out, err := restore.CombinedOutput(); err != nil {
		t.Fatalf("write the peer's commit back: %v\n%s", err, out)
	}

	rep := &recordingReporter{}
	cloneCopyT(t, meta, "two", rep)

	repo := filepath.Join(meta, "two", "frontend")
	if _, err := os.Stat(filepath.Join(repo, "x")); err != nil {
		t.Errorf("the default branch is not checked out: %v", err)
	}
	if out, err := exec.Command("git", "-C", repo, "fsck", "--no-dangling").CombinedOutput(); err != nil {
		t.Errorf("the new copy's repo is incomplete: %v\n%s", err, out)
	}
	if len(rep.warns) != 1 || !strings.Contains(rep.warns[0], "frontend") || !strings.Contains(rep.warns[0], "remote alone") {
		t.Errorf("warnings = %q, want one saying frontend is cloned from the remote alone", rep.warns)
	}
}

func TestRunCloneNamesFailedReposInConfigOrder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	root := t.TempDir()
	meta := filepath.Join(root, "demo")
	mustMkdir(t, filepath.Join(meta, ".mws"))
	cfg := &config.Config{
		ProjectName: "demo",
		Repos: []config.Repo{
			{Folder: "a", URL: filepath.Join(root, "missing-a")},
			{Folder: "ok", URL: seedBareUpstream(t, root, "upstream-ok")},
			{Folder: "b", URL: filepath.Join(root, "missing-b")},
			{Folder: "c", URL: filepath.Join(root, "missing-c")},
		},
	}
	if err := config.Save(meta, cfg); err != nil {
		t.Fatalf("config.Save: %v", err)
	}

	var err error
	withCwd(t, meta, func() {
		err = runClone(context.Background(), nopReporter{}, discardOut, "peer", setupSkip, optionalChoice{kind: optionalNone}, false)
	})
	if err == nil || !strings.Contains(err.Error(), "3 repo(s) failed: a, b, c;") {
		t.Fatalf("error = %v, want the three failed repos in config order", err)
	}
	if _, statErr := os.Stat(filepath.Join(meta, "peer", "ok", "x")); statErr != nil {
		t.Errorf("the repo that could be cloned is not in place: %v", statErr)
	}
}
