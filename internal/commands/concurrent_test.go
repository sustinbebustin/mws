package commands

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/sustinbebustin/mws/internal/ports"
)

func TestForEachLimitedRunsEveryItemWithinTheLimit(t *testing.T) {
	const limit, n = 3, 20
	items := make([]int, n)
	var inFlight, peak atomic.Int32
	ran := make([]bool, n)

	forEachLimited(limit, items, func(i int, _ int) {
		now := inFlight.Add(1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		ran[i] = true
		inFlight.Add(-1)
	})

	if slices.Contains(ran, false) {
		t.Errorf("not every item ran: %v", ran)
	}
	if got := peak.Load(); got > limit || got < 2 {
		t.Errorf("peak concurrency = %d, want more than 1 and at most %d", got, limit)
	}
}

// Whatever the sizes of the writes it arrives in, text comes out as its
// lines, each behind the prefix.
func TestPrefixWriterPrefixesEveryLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := rapid.StringMatching(`[a-z \n]{0,40}`).Draw(t, "text")
		var out bytes.Buffer
		w := &prefixWriter{mu: &sync.Mutex{}, out: &out, prefix: "repo | "}

		for rest := text; rest != ""; {
			n := rapid.IntRange(1, len(rest)).Draw(t, "chunk")
			if _, err := w.Write([]byte(rest[:n])); err != nil {
				t.Fatalf("Write: %v", err)
			}
			rest = rest[n:]
		}
		if err := w.Flush(); err != nil {
			t.Fatalf("Flush: %v", err)
		}

		var want strings.Builder
		lines := strings.Split(text, "\n")
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for _, line := range lines {
			want.WriteString("repo | ")
			want.WriteString(line)
			want.WriteString("\n")
		}
		if out.String() != want.String() {
			t.Fatalf("got %q, want %q", out.String(), want.String())
		}
	})
}

// A progress line redrawn with carriage returns shows as its final state, as
// a terminal would leave it, so it cannot overwrite the prefix.
func TestPrefixWriterKeepsTheLastRedrawOfALine(t *testing.T) {
	var out bytes.Buffer
	w := &prefixWriter{mu: &sync.Mutex{}, out: &out, prefix: "repo | "}
	if _, err := w.Write([]byte("10%\r50%\r100%\ndone\r\n")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "repo | 100%\nrepo | done\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func setupDirs(t *testing.T, folders ...string) string {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not on PATH")
	}
	target := t.TempDir()
	for _, f := range folders {
		mustMkdir(t, filepath.Join(target, f))
	}
	return target
}

// Each repo waits for the other to have started, which only ends when both
// run at once.
func TestRunSetupRunsReposSideBySide(t *testing.T) {
	target := setupDirs(t, "a", "b")
	wait := func(self, other string) string {
		return "touch ../" + self + "-started; until [ -e ../" + other + "-started ]; do sleep 0.01; done"
	}
	items := []setupItem{
		{Folder: "a", Cmd: wait("a", "b")},
		{Folder: "b", Cmd: wait("b", "a")},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var out bytes.Buffer
	if failed := runSetup(ctx, nopReporter{}, target, ports.Exports{}, items, &out); len(failed) > 0 {
		t.Fatalf("setup failed, so the repos did not run side by side: %v", failed)
	}
}

func TestRunSetupPrefixesTheOutputOfReposRunSideBySide(t *testing.T) {
	target := setupDirs(t, "a", "longer")
	items := []setupItem{
		{Folder: "a", Cmd: "echo from-a"},
		{Folder: "longer", Cmd: "echo from-longer; echo to-stderr >&2"},
	}

	var out bytes.Buffer
	if failed := runSetup(context.Background(), nopReporter{}, target, ports.Exports{}, items, &out); len(failed) > 0 {
		t.Fatalf("setup failed: %v", failed)
	}

	got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	slices.Sort(got)
	want := []string{"a      | from-a", "longer | from-longer", "longer | to-stderr"}
	if !slices.Equal(got, want) {
		t.Errorf("output lines = %q, want %q", got, want)
	}
}

func TestRunSetupOfOneRepoWritesItsOutputAsIs(t *testing.T) {
	target := setupDirs(t, "a")
	var out bytes.Buffer
	items := []setupItem{{Folder: "a", Cmd: "echo from-a"}, {Folder: copyRootFolder, Cmd: "echo from-root"}}
	if failed := runSetup(context.Background(), nopReporter{}, target, ports.Exports{}, items, &out); len(failed) > 0 {
		t.Fatalf("setup failed: %v", failed)
	}
	if got, want := out.String(), "from-a\nfrom-root\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

func TestRunSetupRunsTheRootCommandsAfterEveryRepo(t *testing.T) {
	target := setupDirs(t, "a", "b")
	items := []setupItem{
		{Folder: "a", Cmd: "sleep 0.2; touch ../a-done"},
		{Folder: "b", Cmd: "sleep 0.1; touch ../b-done"},
		{Folder: copyRootFolder, Cmd: "test -e a-done && test -e b-done && touch root-ran"},
	}
	var out bytes.Buffer
	if failed := runSetup(context.Background(), nopReporter{}, target, ports.Exports{}, items, &out); len(failed) > 0 {
		t.Fatalf("setup failed: %v", failed)
	}
	if _, err := os.Stat(filepath.Join(target, "root-ran")); err != nil {
		t.Errorf("the root command did not run after both repos: %v", err)
	}
}
