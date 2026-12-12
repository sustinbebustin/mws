package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPath(t *testing.T) {
	metaRoot := filepath.Join(t.TempDir(), "demo")
	got := Path(metaRoot)
	want := filepath.Join(metaRoot, ConfigFileName)
	if got != want {
		t.Fatalf("Path: got %q want %q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := &Config{
		ProjectName: "demo",
		Description: "Demo workspace",
		Repos: []Repo{
			{Folder: "frontend", URL: "git@github.com:example/frontend.git"},
			{Folder: "backend", URL: "git@github.com:example/backend.git"},
		},
	}

	if err := Save(dir, want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Save writes directly to <dir>/.mws.toml, not <dir>/.mws/config.toml.
	if _, err := os.Stat(filepath.Join(dir, ConfigFileName)); err != nil {
		t.Fatalf("expected %s at meta root: %v", ConfigFileName, err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestAppendRepoRoundTripsStringsNeedingEscapes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("project_name = \"demo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	url := "C:\\repos\\\"odd\"\tname\x7f"
	if err := AppendRepo(dir, ListDefault, "odd", url); err != nil {
		t.Fatalf("AppendRepo: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := []Repo{{Folder: "odd", URL: url}}; !reflect.DeepEqual(got.Repos, want) {
		t.Fatalf("repos: got %+v want %+v", got.Repos, want)
	}
}

func TestRoundTripWithEnvs(t *testing.T) {
	dir := t.TempDir()
	want := &Config{
		ProjectName: "demo",
		Repos: []Repo{
			{
				Folder: "frontend",
				URL:    "git@github.com:example/frontend.git",
				Envs: []EnvMapping{
					{Source: "apps-internal.env", Target: "apps/internal/.env"},
					{Source: "apps-public.env", Target: "apps/public/.env"},
				},
			},
			{Folder: "backend", URL: "git@github.com:example/backend.git"},
		},
	}

	if err := Save(dir, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch\n got: %+v\nwant: %+v", got, want)
	}

	// Backend has no envs -- omitempty keeps the toml clean.
	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Count(string(body), "envs") != 2 { // 2 entries on the frontend repo
		t.Fatalf("expected exactly 2 [[repos.envs]] entries in toml, got:\n%s", string(body))
	}
}

func TestRoundTripWithSetup(t *testing.T) {
	dir := t.TempDir()
	want := &Config{
		ProjectName: "demo",
		Repos: []Repo{
			{
				Folder: "frontend",
				URL:    "git@github.com:example/frontend.git",
				Setup: []SetupCommand{
					{Cmd: "pnpm install --frozen-lockfile"},
					{Cmd: "pnpm build"},
				},
			},
			{Folder: "backend", URL: "git@github.com:example/backend.git"},
		},
	}

	if err := Save(dir, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch\n got: %+v\nwant: %+v", got, want)
	}

	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if n := strings.Count(string(body), "[[repos.setup]]"); n != 2 {
		t.Fatalf("expected 2 [[repos.setup]] entries in toml, got %d:\n%s", n, string(body))
	}
}

func TestRegisterDedup(t *testing.T) {
	c := &Config{}
	if got := c.Register(Repo{Folder: "frontend", URL: "a"}, ListDefault); got != Registered {
		t.Fatalf("first register = %v, want Registered", got)
	}
	if got := c.Register(Repo{Folder: "frontend", URL: "a"}, ListDefault); got != AlreadyRegistered {
		t.Fatalf("same folder and URL = %v, want AlreadyRegistered", got)
	}
	if got := c.Register(Repo{Folder: "frontend", URL: "b"}, ListDefault); got != FolderTaken {
		t.Fatalf("same folder, other URL = %v, want FolderTaken", got)
	}
	if len(c.Repos) != 1 {
		t.Fatalf("got %d repos, want 1", len(c.Repos))
	}
	if c.Repos[0].URL != "a" {
		t.Fatalf("existing URL was overwritten: %q", c.Repos[0].URL)
	}
}

func TestRoundTripWithOptionalRepos(t *testing.T) {
	dir := t.TempDir()
	want := &Config{
		ProjectName: "demo",
		Repos: []Repo{
			{Folder: "frontend", URL: "git@github.com:example/frontend.git"},
		},
		OptionalRepos: []Repo{
			{
				Folder: "worker",
				URL:    "git@github.com:example/worker.git",
				Setup:  []SetupCommand{{Cmd: "go build ./..."}},
			},
		},
	}

	if err := Save(dir, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch\n got: %+v\nwant: %+v", got, want)
	}
	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(body), "[[optional_repos]]") {
		t.Fatalf("expected [[optional_repos]] in toml, got:\n%s", string(body))
	}
}

func TestOptionalReposOmittedWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, &Config{ProjectName: "demo"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Contains(string(body), "optional_repos") {
		t.Fatalf("optional_repos should be omitted when empty, got:\n%s", string(body))
	}
}

func TestRegisterOptionalDedup(t *testing.T) {
	c := &Config{}
	if got := c.Register(Repo{Folder: "worker", URL: "a"}, ListOptional); got != Registered {
		t.Fatalf("first register = %v, want Registered", got)
	}
	if got := c.Register(Repo{Folder: "worker", URL: "b"}, ListOptional); got != FolderTaken {
		t.Fatalf("duplicate optional folder = %v, want FolderTaken", got)
	}
	if len(c.OptionalRepos) != 1 || c.OptionalRepos[0].URL != "a" {
		t.Fatalf("optional repos unexpected: %+v", c.OptionalRepos)
	}
}

func TestFolderUniqueAcrossLists(t *testing.T) {
	c := &Config{Repos: []Repo{{Folder: "shared", URL: "a"}}}
	// Even the same URL: a folder lives in one list only.
	if got := c.Register(Repo{Folder: "shared", URL: "a"}, ListOptional); got != FolderTaken {
		t.Fatalf("optional folder colliding with a default repo = %v, want FolderTaken", got)
	}

	c2 := &Config{OptionalRepos: []Repo{{Folder: "shared", URL: "a"}}}
	if got := c2.Register(Repo{Folder: "shared", URL: "b"}, ListDefault); got != FolderTaken {
		t.Fatalf("default folder colliding with an optional repo = %v, want FolderTaken", got)
	}
}

func TestOptionalRepoLookup(t *testing.T) {
	c := &Config{OptionalRepos: []Repo{{Folder: "worker", URL: "a"}}}
	if got, ok := c.OptionalRepo("worker"); !ok || got.URL != "a" {
		t.Fatalf("lookup hit: got %+v ok=%v", got, ok)
	}
	if _, ok := c.OptionalRepo("missing"); ok {
		t.Fatal("lookup miss should report ok=false")
	}
}

func TestLoadMissing(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("expected error for missing config")
	}
}

func TestTrashPolicyDefaults(t *testing.T) {
	got := (&Config{}).TrashPolicy()
	if !got.Enabled {
		t.Fatal("trash should be enabled when [trash] is absent")
	}
	if got.Retention != DefaultTrashRetention {
		t.Fatalf("retention = %v, want %v", got.Retention, DefaultTrashRetention)
	}
}

func days(n int) *int { return &n }

func TestTrashPolicyExplicit(t *testing.T) {
	got := (&Config{Trash: &Trash{RetentionDays: days(30)}}).TrashPolicy()
	if !got.Enabled || got.Retention != 30*24*time.Hour {
		t.Fatalf("got %+v, want enabled with 30d retention", got)
	}

	// An explicit 0 means keep forever, which is distinct both from disabled
	// and from omitting the key.
	forever := (&Config{Trash: &Trash{RetentionDays: days(0)}}).TrashPolicy()
	if !forever.Enabled || forever.Retention != 0 {
		t.Fatalf("got %+v, want enabled with no expiry", forever)
	}

	off := (&Config{Trash: &Trash{Disabled: true}}).TrashPolicy()
	if off.Enabled {
		t.Fatal("trash.disabled should disable the trash")
	}
}

// A [trash] table that omits retention_days must still get the default. The
// table is easy to materialise by setting any other key, and silently
// switching such a workspace to "keep forever" would grow the trash unbounded.
func TestTrashPolicyPartialTableKeepsDefaultRetention(t *testing.T) {
	for name, c := range map[string]*Config{
		"disabled false": {Trash: &Trash{Disabled: false}},
		"disabled true":  {Trash: &Trash{Disabled: true}},
	} {
		if got := c.TrashPolicy().Retention; got != DefaultTrashRetention {
			t.Fatalf("%s: retention = %v, want %v", name, got, DefaultTrashRetention)
		}
	}
}

func TestLoadPartialTrashTableFromDisk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("project_name = \"demo\"\n\n[trash]\ndisabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Trash == nil || c.Trash.RetentionDays != nil {
		t.Fatalf("retention_days should decode as absent, got %+v", c.Trash)
	}
	if got := c.TrashPolicy().Retention; got != DefaultTrashRetention {
		t.Fatalf("retention = %v, want %v", got, DefaultTrashRetention)
	}
}

// An explicit retention_days = 0 must survive a save/load cycle as "keep
// forever" rather than being dropped back to the default.
func TestSaveRoundTripsExplicitZeroRetention(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, &Config{ProjectName: "demo", Trash: &Trash{RetentionDays: days(0)}}); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Trash == nil || c.Trash.RetentionDays == nil || *c.Trash.RetentionDays != 0 {
		t.Fatalf("explicit zero retention was lost: %+v", c.Trash)
	}
	if c.TrashPolicy().Retention != 0 {
		t.Fatal("explicit zero should resolve to keep-forever")
	}
}

// A config that never mentions [trash] must round-trip without gaining one, so
// upgrading mws doesn't rewrite every existing .mws.toml.
func TestSaveOmitsAbsentTrashTable(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, &Config{ProjectName: "demo"}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "trash") {
		t.Fatalf("Save wrote a trash table for a config that had none:\n%s", body)
	}

	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Trash != nil {
		t.Fatalf("Load invented a trash table: %+v", loaded.Trash)
	}
	if loaded.TrashPolicy().Retention != DefaultTrashRetention {
		t.Fatal("round-tripped config lost the default retention")
	}
}

func TestLoadRejectsNegativeRetention(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("project_name = \"demo\"\n\n[trash]\nretention_days = -1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("negative retention_days should be a load error")
	}
	if !strings.Contains(err.Error(), "retention_days") {
		t.Fatalf("error should name the offending key: %v", err)
	}
}

func TestWorktreePolicyDefaults(t *testing.T) {
	got := (&Config{}).WorktreePolicy()
	want := WorktreePolicy{Dir: ".wt", BranchPrefix: "wt/", RepoSetup: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("policy = %+v, want %+v", got, want)
	}
}

func TestLoadWorktreesTable(t *testing.T) {
	dir := t.TempDir()
	body := "project_name = \"demo\"\n\n" +
		"[worktrees]\ndir = \".trees\"\nbranch_prefix = \"agent/\"\nrepo_setup = false\n\n" +
		"[[worktrees.setup]]\ncmd = \"direnv allow\"\n\n" +
		"[[worktrees.remove]]\ncmd = \"./stop-services\"\n"
	if err := os.WriteFile(Path(dir), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := WorktreePolicy{
		Dir:          ".trees",
		BranchPrefix: "agent/",
		RepoSetup:    false,
		Setup:        []SetupCommand{{Cmd: "direnv allow"}},
		Remove:       []SetupCommand{{Cmd: "./stop-services"}},
	}
	if got := c.WorktreePolicy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("policy = %+v, want %+v", got, want)
	}
}

// A [worktrees] table that sets only some keys keeps the defaults for the rest;
// in particular an omitted repo_setup must not read as false.
func TestLoadPartialWorktreesTableKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("project_name = \"demo\"\n\n[[worktrees.setup]]\ncmd = \"true\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := c.WorktreePolicy()
	if got.Dir != ".wt" || got.BranchPrefix != "wt/" || !got.RepoSetup {
		t.Fatalf("policy = %+v, want default dir, prefix and repo_setup", got)
	}
}

func TestLoadRejectsInvalidWorktreesDir(t *testing.T) {
	for _, bad := range []string{"wt", ".", "..", ".a/b", ".a b", ""} {
		dir := t.TempDir()
		body := "project_name = \"demo\"\n\n[worktrees]\ndir = \"" + bad + "\"\n"
		if err := os.WriteFile(Path(dir), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Load(dir)
		if err == nil {
			t.Fatalf("worktrees.dir = %q should be a load error", bad)
		}
		if !strings.Contains(err.Error(), "worktrees.dir") {
			t.Fatalf("dir %q: error should name the offending key: %v", bad, err)
		}
	}
}
