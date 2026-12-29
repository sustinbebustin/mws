package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitIn runs git in dir with a fixed identity and returns its trimmed output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitTry(dir, args...)
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return out
}

func gitTry(dir string, args ...string) (string, error) {
	full := append([]string{
		"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false",
		"-C", dir,
	}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// remote is a bare repo served over file://, so a clone of it goes through
// the transport as a network clone does, with a work repo that pushes to it.
type remote struct {
	url  string
	work string
}

func newRemote(t *testing.T) remote {
	t.Helper()
	gitAvailable(t)
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	gitIn(t, root, "init", "-q", "--bare", bare)
	gitIn(t, bare, "symbolic-ref", "HEAD", "refs/heads/main")
	r := remote{url: "file://" + bare, work: filepath.Join(root, "work")}
	gitIn(t, root, "init", "-q", r.work)
	gitIn(t, r.work, "remote", "add", "origin", r.url)
	r.commit(t, "a")
	return r
}

// commit adds a file called name to the remote's main branch.
func (r remote) commit(t *testing.T, name string) {
	t.Helper()
	commitFile(t, r.work, name)
	gitIn(t, r.work, "push", "-q", "origin", "HEAD:refs/heads/main")
}

func commitFile(t *testing.T, repo, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", name)
	gitIn(t, repo, "commit", "-q", "-m", name)
}

// plainClone clones the remote with git alone, as the reference a seeded
// clone must match.
func (r remote) plainClone(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "plain")
	gitIn(t, filepath.Dir(dst), "clone", "-q", r.url, dst)
	return dst
}

func TestCloneSeededTakesOnlyObjectsFromThePeer(t *testing.T) {
	r := newRemote(t)
	peer := r.plainClone(t)
	gitIn(t, peer, "checkout", "-q", "-b", "private")
	commitFile(t, peer, "unpushed")
	private := gitIn(t, peer, "rev-parse", "private")
	gitIn(t, peer, "checkout", "-q", "main")
	r.commit(t, "b") // the peer never fetches this

	dst := filepath.Join(t.TempDir(), "seeded")
	if err := CloneSeeded(context.Background(), r.url, dst, []string{peer}, false); err != nil {
		t.Fatalf("CloneSeeded: %v", err)
	}

	if got, want := gitIn(t, dst, "for-each-ref"), gitIn(t, r.plainClone(t), "for-each-ref"); got != want {
		t.Errorf("refs differ from a plain clone of the remote:\n got: %s\nwant: %s", got, want)
	}
	if _, err := gitTry(dst, "cat-file", "-e", private); err == nil {
		t.Errorf("the peer's unpushed commit %s is in the seeded clone", private)
	}
	for _, name := range []string{"a", "b"} {
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Errorf("file %q is not checked out: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, ".git", "objects", "info", "alternates")); err == nil {
		t.Error("the seeded clone still links to the peer through objects/info/alternates")
	}

	if err := os.RemoveAll(peer); err != nil {
		t.Fatal(err)
	}
	if out, err := gitTry(dst, "fsck", "--no-dangling"); err != nil {
		t.Errorf("the seeded clone is incomplete once the peer is gone: %v\n%s", err, out)
	}
}

// git 2.43 fails `git clone --reference --dissociate` at checkout for this
// peer, which is why CloneSeeded runs the steps as separate commands.
func TestCloneSeededFromAnUpToDatePeerWithACommitGraph(t *testing.T) {
	r := newRemote(t)
	peer := r.plainClone(t)
	gitIn(t, peer, "commit-graph", "write", "--reachable")

	dst := filepath.Join(t.TempDir(), "seeded")
	if err := CloneSeeded(context.Background(), r.url, dst, []string{peer}, false); err != nil {
		t.Fatalf("CloneSeeded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "a")); err != nil {
		t.Errorf("file a is not checked out: %v", err)
	}
	if got, want := gitIn(t, dst, "rev-parse", "HEAD"), gitIn(t, r.work, "rev-parse", "HEAD"); got != want {
		t.Errorf("HEAD = %s, want the remote's %s", got, want)
	}
}

func TestCloneSeededSkipsASeedThatIsNoRepository(t *testing.T) {
	r := newRemote(t)
	dst := filepath.Join(t.TempDir(), "seeded")
	if err := CloneSeeded(context.Background(), r.url, dst, []string{t.TempDir()}, false); err != nil {
		t.Fatalf("CloneSeeded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "a")); err != nil {
		t.Errorf("file a is not checked out: %v", err)
	}
}

func TestCloneSeededWithoutSeedsIsAPlainClone(t *testing.T) {
	r := newRemote(t)
	dst := filepath.Join(t.TempDir(), "seeded")
	if err := CloneSeeded(context.Background(), r.url, dst, nil, false); err != nil {
		t.Fatalf("CloneSeeded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "a")); err != nil {
		t.Errorf("file a is not checked out: %v", err)
	}
}
