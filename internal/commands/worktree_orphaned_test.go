package commands

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// seedOrphanedCheckout makes worktree name with a checkout of "tools", a repo
// cloned into the copy by hand and never registered in .mws.toml, then
// deletes the copy's clone, so no repo registers the worktree's checkout any
// more. It returns that checkout.
func seedOrphanedCheckout(t *testing.T, f wtFixture, name string) string {
	t.Helper()
	cloneIntegration(t, f.cfg.OptionalRepos[0].URL, f.repo("tools"))
	mustNew(t, f.copy, name, "--no-setup")
	if err := os.RemoveAll(f.repo("tools")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(f.wtPath(name), "tools")
}

func assertExists(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); err != nil {
		t.Fatalf("%s should still exist: %v", p, err)
	}
}

func TestWtLsReportsAnOrphanedCheckout(t *testing.T) {
	f := seedWtWorkspace(t)
	seedOrphanedCheckout(t, f, "one")

	e := runLs(t, f.copy).entry(t, f.wtPath("one"))
	if e.State != "managed" || len(e.Repos) != 3 {
		t.Fatalf("entry = %+v, want managed with backend, frontend and tools", e)
	}
	back, tools := e.Repos[0], e.Repos[2]
	if back.Folder != "backend" || back.Orphaned || back.Branch != "wt/one" || back.SHA == "" {
		t.Fatalf("backend = %+v, want a live checkout on wt/one", back)
	}
	if tools.Folder != "tools" || !tools.Orphaned || tools.Branch != "" || tools.SHA != "" {
		t.Fatalf("tools = %+v, want orphaned with no branch or sha", tools)
	}

	plain := runWt(t, f.copy, "ls")
	if plain.code != 0 || !strings.Contains(plain.stdout, "tools:(orphaned)") || !strings.Contains(plain.stdout, "backend:wt/one@") {
		t.Fatalf("exit %d, plain ls:\n%s\nwant tools:(orphaned) next to the live repos", plain.code, plain.stdout)
	}
}

func TestWtRmRefusesAnOrphanedCheckoutUnlessForced(t *testing.T) {
	f := seedWtWorkspace(t)
	checkout := seedOrphanedCheckout(t, f, "one")

	for _, args := range [][]string{{"rm", "one", "--json"}, {"rm", "one", "--dry-run", "--json"}} {
		res := runWt(t, f.copy, args...)
		e := decodeError(t, res)
		if res.code != 3 || e.Code != "refused" {
			t.Fatalf("%v: exit %d, error %+v; want a refusal (exit 3)", args, res.code, e)
		}
		for _, want := range []string{"tools", "orphaned", "nothing was removed", "--force"} {
			if !strings.Contains(e.Message, want) {
				t.Fatalf("%v: message lacks %q:\n%s", args, want, e.Message)
			}
		}
	}
	assertExists(t, filepath.Join(checkout, "x"))
	if got := gitT(t, filepath.Join(f.wtPath("one"), "backend"), "branch", "--show-current"); got != "wt/one" {
		t.Fatalf("backend branch = %q after the refusals, want wt/one untouched", got)
	}

	var dry struct {
		Removed []struct {
			Path     string   `json:"path"`
			Orphaned []string `json:"orphaned"`
		} `json:"removed"`
	}
	res := runWt(t, f.copy, "rm", "one", "--force", "--dry-run", "--json")
	if res.code != 0 {
		t.Fatalf("forced dry run: exit %d\nstderr: %s", res.code, res.stderr)
	}
	decodeJSON(t, res, &dry)
	if len(dry.Removed) != 1 || dry.Removed[0].Path != f.wtPath("one") || !slices.Equal(dry.Removed[0].Orphaned, []string{"tools"}) {
		t.Fatalf("forced dry run = %+v, want one with tools orphaned", dry.Removed)
	}
	assertExists(t, checkout)

	var out struct {
		Removed []struct {
			Name     string        `json:"name"`
			Orphaned []string      `json:"orphaned"`
			Branches []rmBranchOut `json:"branches"`
		} `json:"removed"`
	}
	res = runWt(t, f.copy, "rm", "one", "--force", "--json")
	if res.code != 0 {
		t.Fatalf("forced rm: exit %d\nstderr: %s", res.code, res.stderr)
	}
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || out.Removed[0].Name != "one" || !slices.Equal(out.Removed[0].Orphaned, []string{"tools"}) {
		t.Fatalf("forced rm = %+v, want one removed with tools orphaned", out.Removed)
	}
	if !strings.Contains(res.stderr, "orphaned checkout tools") {
		t.Fatalf("stderr does not name the orphaned checkout:\n%s", res.stderr)
	}
	assertRemoved(t, f, "one")
	for _, folder := range []string{"backend", "frontend"} {
		if branchExists(t, f, folder, "wt/one") {
			t.Fatalf("%s still has wt/one; the live repos' branches must be settled as usual", folder)
		}
	}
}

// A repo deleted and cloned again exists in the copy, but knows nothing of
// the old worktree.
func TestWtRmForceRemovesACheckoutOfAReclonedRepo(t *testing.T) {
	f := seedWtWorkspace(t)
	seedOrphanedCheckout(t, f, "one")
	cloneIntegration(t, f.cfg.OptionalRepos[0].URL, f.repo("tools"))
	// The new clone names its first worktree as the old clone did, so git in
	// the orphaned checkout reads this worktree's state.
	mustNew(t, f.copy, "two", "--no-setup")

	tools := runLs(t, f.copy).entry(t, f.wtPath("one")).Repos[2]
	if tools.Folder != "tools" || !tools.Orphaned {
		t.Fatalf("one's tools = %+v, want orphaned", tools)
	}
	if two := runLs(t, f.copy).entry(t, f.wtPath("two")).Repos[2]; two.Folder != "tools" || two.Orphaned || two.Branch != "wt/two" {
		t.Fatalf("two's tools = %+v, want a live checkout on wt/two", two)
	}

	if res := runWt(t, f.copy, "rm", "one", "--force"); res.code != 0 {
		t.Fatalf("forced rm: exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "one")
	if got := gitT(t, filepath.Join(f.wtPath("two"), "tools"), "status", "--porcelain"); got != "" {
		t.Fatalf("two's tools status = %q, want it untouched and clean", got)
	}
}

// A clone made by hand inside a worktree is no worktree of a native repo
// either, so the copy has nothing to unregister or settle for it.
func TestWtRmRefusesACloneMadeInsideAWorktreeUnlessForced(t *testing.T) {
	f := seedWtWorkspace(t)
	mustNew(t, f.copy, "one", "--no-setup")
	clone := filepath.Join(f.wtPath("one"), "tools")
	cloneIntegration(t, f.cfg.OptionalRepos[0].URL, clone)

	res := runWt(t, f.copy, "rm", "one", "--json")
	if e := decodeError(t, res); res.code != 3 || !strings.Contains(e.Message, "orphaned checkouts (tools)") {
		t.Fatalf("exit %d, error %+v; want a refusal naming tools", res.code, e)
	}
	assertExists(t, clone)

	if res := runWt(t, f.copy, "rm", "one", "--force"); res.code != 0 {
		t.Fatalf("forced rm: exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "one")
}

func TestWtPruneKeepsAWorktreeWithAnOrphanedCheckout(t *testing.T) {
	f := seedWtWorkspace(t)
	checkout := seedOrphanedCheckout(t, f, "one")

	reasons := strings.Join(runPrune(t, f.copy).keptReasons("one"), "\n")
	for _, want := range []string{"orphaned checkout tools", "mws wt rm one --force"} {
		if !strings.Contains(reasons, want) {
			t.Fatalf("kept reasons lack %q:\n%s", want, reasons)
		}
	}
	if strings.Contains(reasons, "detached") {
		t.Fatalf("kept reasons call the orphaned checkout detached:\n%s", reasons)
	}
	assertExists(t, checkout)
}

func TestWtNewReusesAWorktreeWithAnOrphanedCheckout(t *testing.T) {
	f := seedWtWorkspace(t)
	seedOrphanedCheckout(t, f, "one")

	res := mustNew(t, f.copy, "one", "--json")
	out := decodeNew(t, res)
	if !out.Reused || out.Branch != "wt/one" || len(out.Repos) != 2 {
		t.Fatalf("rerun = %+v, want one reused on wt/one with its two live repos", out)
	}
	if !strings.Contains(res.stderr, "orphaned checkout tools") {
		t.Fatalf("stderr does not name the orphaned checkout:\n%s", res.stderr)
	}
}

func TestRmAndRestoreCarryAWorktreeWithAnOrphanedCheckout(t *testing.T) {
	f := seedWtWorkspace(t)
	checkout := seedOrphanedCheckout(t, f, "one")
	writeFileAll(t, filepath.Join(f.wtPath("one"), "frontend", "wip.txt"), "unsaved")

	withCwd(t, f.meta, func() {
		if err := runRm(t.Context(), discardOut, "c", rmFlags{yes: true}); err != nil {
			t.Fatalf("runRm: %v", err)
		}
		if err := runRestore(t.Context(), discardOut, "c", "", true); err != nil {
			t.Fatalf("runRestore: %v", err)
		}
	})

	assertWorktreeIntact(t, f, f.wtPath("one"), "one")
	assertExists(t, checkout)
	if tools := runLs(t, f.copy).entry(t, f.wtPath("one")).Repos[2]; !tools.Orphaned {
		t.Fatalf("tools = %+v after the restore, want still orphaned", tools)
	}
}
