package commands

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sustinbebustin/mws/internal/config"
	"github.com/sustinbebustin/mws/internal/project"
)

// setRemoveCommands configures [[worktrees.remove]] with cmds.
func setRemoveCommands(t *testing.T, f wtFixture, cmds ...string) {
	t.Helper()
	f.cfg.Worktrees = &config.Worktrees{}
	for _, cmd := range cmds {
		f.cfg.Worktrees.Remove = append(f.cfg.Worktrees.Remove, config.SetupCommand{Cmd: cmd})
	}
	f.saveConfig(t)
}

// rmCommandsOut is the part of `wt rm --json` these tests read.
type rmCommandsOut struct {
	Removed []struct {
		Name           string   `json:"name"`
		Commands       []string `json:"commands"`
		FailedCommands []string `json:"failed_commands"`
	} `json:"removed"`
	Error *jsonErrorOut `json:"error"`
}

// logCommand is a remove command appending the worktree's name to log.
func logCommand(log string) string {
	return `basename "$PWD" >> "` + log + `"`
}

// ranIn returns the worktree names logCommand recorded, in order.
func ranIn(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

// assertKept checks that worktree name is still in place.
func assertKept(t *testing.T, f wtFixture, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.wtPath(name), project.WorktreeMarkerFileName)); err != nil {
		t.Fatalf("worktree %s should be kept: %v", name, err)
	}
}

// stopCommand is a remove command that kills pid and waits until its cwd is
// gone from /proc.
func stopCommand(pid int) string {
	p := strconv.Itoa(pid)
	return "kill " + p + "; while readlink /proc/" + p + "/cwd >/dev/null 2>&1; do sleep 0.05; done"
}

func TestWtRmRunsRemoveCommandsInTheWorktreeRoot(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	cmd := `printf '%s %s\n' "$PWD" "$MWS_COPY" >> "` + log + `"`
	setRemoveCommands(t, f, cmd, "  ")
	mustNew(t, f.copy, "x", "--no-setup")

	res := runWt(t, f.copy, "rm", "x", "--json")
	if res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	if got, want := strings.TrimSpace(readFile(t, log)), f.wtPath("x")+" c"; got != want {
		t.Fatalf("remove command logged %q, want the worktree root and the copy's exports: %q", got, want)
	}
	assertRemoved(t, f, "x")
	var out rmCommandsOut
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || !slices.Equal(out.Removed[0].Commands, []string{cmd}) {
		t.Fatalf("removed = %+v, want x with commands [%s]", out.Removed, cmd)
	}
}

// A worktree refused for holding work keeps its resources.
func TestWtRmRunsNoRemoveCommandForARefusedWorktree(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")
	mustNew(t, f.copy, "y", "--no-setup")
	writeFileAll(t, filepath.Join(f.wtPath("y"), "backend", "wip.txt"), "unsaved")

	if res := runWt(t, f.copy, "rm", "x", "y"); res.code != 3 {
		t.Fatalf("exit %d, want 3\nstderr: %s", res.code, res.stderr)
	}
	if ran := ranIn(t, log); len(ran) != 0 {
		t.Fatalf("remove commands ran in %v although y refused", ran)
	}
	assertKept(t, f, "x")
}

func TestWtRmKeepsTheWorktreeWhenARemoveCommandFails(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, "exit 7", logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")

	res := runWt(t, f.copy, "rm", "x", "--json")
	if res.code != 1 {
		t.Fatalf("exit %d, want 1\nstderr: %s", res.code, res.stderr)
	}
	e := decodeError(t, res)
	if e.Code != "failure" || !strings.Contains(e.Message, "`exit 7`") || !strings.Contains(e.Message, "exit status 7") {
		t.Fatalf("error = %+v, want a failure naming the command and its exit status", e)
	}
	assertKept(t, f, "x")
	if ran := ranIn(t, log); len(ran) != 0 {
		t.Fatalf("a command after the failed one still ran: %v", ran)
	}
}

func TestWtRmForceRemovesDespiteAFailingRemoveCommand(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, "exit 7", logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")

	res := runWt(t, f.copy, "rm", "x", "--force", "--json")
	if res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "x")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("commands after the failed one ran in %v, want [x]", ran)
	}
	var out rmCommandsOut
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || len(out.Removed[0].Commands) != 2 || !slices.Equal(out.Removed[0].FailedCommands, []string{"exit 7"}) {
		t.Fatalf("removed = %+v, want both commands run and `exit 7` failed", out.Removed)
	}
	if !strings.Contains(res.stderr, "[WARN]") || !strings.Contains(res.stderr, "exit status 7") {
		t.Fatalf("stderr should warn about the failed command:\n%s", res.stderr)
	}
}

func TestWtRmDryRunListsRemoveCommandsAndRunsNone(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	cmd := logCommand(log)
	setRemoveCommands(t, f, cmd, "true")
	mustNew(t, f.copy, "x", "--no-setup")
	mustNew(t, f.copy, "y", "--no-setup")

	res := runWt(t, f.copy, "rm", "x", "y", "--dry-run")
	want := "would run " + cmd + "\nwould run true\nwould remove " + f.wtPath("x") + "\n" +
		"would run " + cmd + "\nwould run true\nwould remove " + f.wtPath("y") + "\n"
	if res.code != 0 || res.stdout != want {
		t.Fatalf("exit %d, stdout:\n%s\nwant:\n%s", res.code, res.stdout, want)
	}
	if ran := ranIn(t, log); len(ran) != 0 {
		t.Fatalf("--dry-run ran remove commands in %v", ran)
	}
	assertKept(t, f, "x")

	var out struct {
		Removed []struct {
			Commands []string `json:"commands"`
		} `json:"removed"`
	}
	decodeJSON(t, runWt(t, f.copy, "rm", "x", "--dry-run", "--json"), &out)
	if len(out.Removed) != 1 || !slices.Equal(out.Removed[0].Commands, []string{cmd, "true"}) {
		t.Fatalf("removed = %+v, want x with both commands", out.Removed)
	}
}

func TestWtRmNoRemoveCommandsSkipsThem(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")

	dry := runWt(t, f.copy, "rm", "x", "--no-remove-commands", "--dry-run")
	if dry.code != 0 || strings.Contains(dry.stdout, "would run") {
		t.Fatalf("--dry-run: exit %d, stdout should list no command:\n%s", dry.code, dry.stdout)
	}
	res := runWt(t, f.copy, "rm", "x", "--no-remove-commands", "--json")
	if res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "x")
	if ran := ranIn(t, log); len(ran) != 0 {
		t.Fatalf("--no-remove-commands still ran them in %v", ran)
	}
	var out rmCommandsOut
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || out.Removed[0].Commands == nil || len(out.Removed[0].Commands) != 0 {
		t.Fatalf("removed = %+v, want x with an empty commands list", out.Removed)
	}
}

// The in-use check runs after the remove commands, so a command that stops
// the worktree's processes lets the removal go ahead.
func TestWtRmRemovesAWorktreeItsRemoveCommandsFreed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process cwds are read from /proc")
	}
	f := seedWtWorkspace(t)
	mustNew(t, f.copy, "x", "--no-setup")
	service := startIn(t, f.wtPath("x"))
	setRemoveCommands(t, f, stopCommand(service.Process.Pid))

	dry := runWt(t, f.copy, "rm", "x", "--dry-run")
	if dry.code != 0 || !strings.Contains(dry.stdout, "would remove "+f.wtPath("x")) || !strings.Contains(dry.stderr, strconv.Itoa(service.Process.Pid)) {
		t.Fatalf("--dry-run: exit %d; want the plan on stdout and a warning naming the pid\nstdout: %s\nstderr: %s", dry.code, dry.stdout, dry.stderr)
	}
	if res := runWt(t, f.copy, "rm", "x"); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "x")
}

func TestWtRmRefusesAWorktreeStillInUseAfterItsRemoveCommands(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process cwds are read from /proc")
	}
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")
	agent := startIn(t, f.wtPath("x"))

	res := runWt(t, f.copy, "rm", "x", "--json")
	if res.code != 3 {
		t.Fatalf("exit %d, want 3\nstderr: %s", res.code, res.stderr)
	}
	e := decodeError(t, res)
	if e.Code != "refused" || !strings.Contains(e.Message, strconv.Itoa(agent.Process.Pid)) || !strings.Contains(e.Message, "[[worktrees.remove]] commands left running") {
		t.Fatalf("error = %+v, want refused naming pid %d and the commands that ran", e, agent.Process.Pid)
	}
	assertKept(t, f, "x")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("remove commands ran in %v, want [x] before the in-use check", ran)
	}
}

// Each worktree has its commands run and is removed in turn; the first that
// fails stops rm with the earlier ones removed and the later ones untouched.
func TestWtRmStopsAtTheFirstWorktreeWhoseRemoveCommandFails(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log), `test "$(basename "$PWD")" != y`)
	for _, name := range []string{"x", "y", "z"} {
		mustNew(t, f.copy, name, "--no-setup")
	}

	res := runWt(t, f.copy, "rm", "x", "y", "z", "--json")
	if res.code != 1 {
		t.Fatalf("exit %d, want 1\nstderr: %s", res.code, res.stderr)
	}
	var out rmCommandsOut
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || out.Removed[0].Name != "x" || out.Error == nil || !strings.Contains(out.Error.Message, "worktree y") {
		t.Fatalf("output = %+v, want x removed and an error naming y", out)
	}
	assertRemoved(t, f, "x")
	assertKept(t, f, "y")
	assertKept(t, f, "z")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"x", "y"}) {
		t.Fatalf("remove commands ran in %v, want [x y]", ran)
	}
}

// Prune picks its candidates without regard to liveness, so a clean, merged
// worktree whose remove commands stop its processes is pruned.
func TestWtPruneRemovesAWorktreeItsRemoveCommandsFreed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("liveness is read from /proc")
	}
	f := seedWtWorkspace(t)
	mustNew(t, f.copy, "x", "--no-setup")
	service := startIn(t, f.wtPath("x"))
	cmd := stopCommand(service.Process.Pid)
	setRemoveCommands(t, f, cmd)

	dry := runWt(t, f.copy, "prune", "--dry-run")
	want := "would run " + cmd + "\nwould remove " + f.wtPath("x") + "\n"
	if dry.code != 0 || dry.stdout != want || !strings.Contains(dry.stderr, strconv.Itoa(service.Process.Pid)) {
		t.Fatalf("--dry-run: exit %d; want the plan on stdout and a warning naming the pid\nstdout: %s\nstderr: %s", dry.code, dry.stdout, dry.stderr)
	}
	assertKept(t, f, "x")

	out := runPrune(t, f.copy)
	if len(out.Removed) != 1 || out.Removed[0].Name != "x" || !slices.Equal(out.Removed[0].Commands, []string{cmd}) {
		t.Fatalf("removed = %+v, want x with its remove command", out.Removed)
	}
	assertRemoved(t, f, "x")
}

func TestWtPruneKeepsAWorktreeStillInUseAfterItsRemoveCommands(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("liveness is read from /proc")
	}
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")
	agent := startIn(t, f.wtPath("x"))

	out := runPrune(t, f.copy)
	reasons := strings.Join(out.keptReasons("x"), "; ")
	if len(out.Removed) != 0 || !strings.Contains(reasons, "in use by process(es) "+strconv.Itoa(agent.Process.Pid)) {
		t.Fatalf("removed = %+v, kept x for %q; want x kept as in use", out.Removed, reasons)
	}
	assertKept(t, f, "x")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"x"}) {
		t.Fatalf("remove commands ran in %v, want [x] before the in-use check", ran)
	}
}

// A worktree prune keeps for holding work keeps its resources.
func TestWtPruneRunsRemoveCommandsOnlyForWorktreesItRemoves(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	for _, name := range []string{"ahead", "dirty", "done"} {
		mustNew(t, f.copy, name, "--no-setup")
	}
	commitIn(t, filepath.Join(f.wtPath("ahead"), "backend"), "a.txt")
	writeFileAll(t, filepath.Join(f.wtPath("dirty"), "frontend", "wip.txt"), "unsaved")

	out := runPrune(t, f.copy)
	if len(out.Removed) != 1 || out.Removed[0].Name != "done" {
		t.Fatalf("removed = %+v, want only done", out.Removed)
	}
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"done"}) {
		t.Fatalf("remove commands ran in %v, want [done]", ran)
	}
}

// A failing remove command keeps its worktree; prune goes on with the others
// and exits 1 with the full result.
func TestWtPruneKeepsAWorktreeWhoseRemoveCommandFails(t *testing.T) {
	f := seedWtWorkspace(t)
	setRemoveCommands(t, f, `test "$(basename "$PWD")" != a`)
	for _, name := range []string{"a", "b"} {
		mustNew(t, f.copy, name, "--no-setup")
	}

	res := runWt(t, f.copy, "prune", "--json")
	if res.code != 1 {
		t.Fatalf("exit %d, want 1\nstderr: %s", res.code, res.stderr)
	}
	var out struct {
		pruneOut
		Error *jsonErrorOut `json:"error"`
	}
	decodeJSON(t, res, &out)
	if len(out.Removed) != 1 || out.Removed[0].Name != "b" {
		t.Fatalf("removed = %+v, want only b", out.Removed)
	}
	if reasons := strings.Join(out.keptReasons("a"), "; "); !strings.Contains(reasons, "exit status 1") {
		t.Fatalf("kept a for %q, want the failed command and its exit status", reasons)
	}
	if out.Error == nil || out.Error.Code != "failure" || !strings.Contains(out.Error.Message, "worktree a") {
		t.Fatalf("error = %+v, want a failure naming worktree a", out.Error)
	}
	assertKept(t, f, "a")
	assertRemoved(t, f, "b")

	plain := runWt(t, f.copy, "prune")
	if plain.code != 1 || !strings.Contains(plain.stdout, "kept a: ") {
		t.Fatalf("plain prune: exit %d, want 1 and the kept line on stdout\n%s", plain.code, plain.stdout)
	}
}

func TestWtPruneNoRemoveCommandsSkipsThem(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log))
	mustNew(t, f.copy, "x", "--no-setup")

	dry := runWt(t, f.copy, "prune", "--no-remove-commands", "--dry-run")
	if dry.code != 0 || strings.Contains(dry.stdout, "would run") {
		t.Fatalf("--dry-run: exit %d, stdout should list no command:\n%s", dry.code, dry.stdout)
	}
	out := runPrune(t, f.copy, "--no-remove-commands")
	if len(out.Removed) != 1 || len(out.Removed[0].Commands) != 0 {
		t.Fatalf("removed = %+v, want x with no command run", out.Removed)
	}
	if ran := ranIn(t, log); len(ran) != 0 {
		t.Fatalf("--no-remove-commands still ran them in %v", ran)
	}
}

func TestWtHookRemoveRunsRemoveCommands(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log), `test "$(basename "$PWD")" != bad`)
	mustNew(t, f.copy, "x", "--no-setup")
	mustNew(t, f.copy, "bad", "--no-setup")

	if res := runHook(t, f, f.copy, "remove", map[string]string{"worktree_path": f.wtPath("x")}); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "x")

	res := runHook(t, f, f.copy, "remove", map[string]string{"worktree_path": f.wtPath("bad")})
	if res.code != 1 || !strings.Contains(res.stderr, "exit status 1") {
		t.Fatalf("exit %d, want 1 and the failed command on stderr\n%s", res.code, res.stderr)
	}
	assertKept(t, f, "bad")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"x", "bad"}) {
		t.Fatalf("remove commands ran in %v, want [x bad]", ran)
	}
}

func TestWtHookSubagentStopRunsRemoveCommands(t *testing.T) {
	f := seedWtWorkspace(t)
	log := filepath.Join(f.root, "ran.log")
	setRemoveCommands(t, f, logCommand(log), `test "$(basename "$PWD")" != agent-bad`)
	for _, name := range []string{"agent-a1", "agent-bad", "agent-work"} {
		mustNew(t, f.copy, name, "--no-setup")
	}
	commitIn(t, filepath.Join(f.wtPath("agent-work"), "frontend"), "work.txt")
	stop := func(id string) mwsResult {
		return runHook(t, f, f.copy, "subagent-stop", map[string]string{"cwd": f.wtPath("agent-" + id), "agent_id": id})
	}

	if res := stop("a1"); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertRemoved(t, f, "agent-a1")

	// A failing remove command keeps the worktree and still exits 0.
	res := stop("bad")
	if res.code != 0 || !strings.Contains(res.stderr, "kept worktree agent-bad") || !strings.Contains(res.stderr, "exit status 1") {
		t.Fatalf("exit %d, want 0 and the failed command on stderr\n%s", res.code, res.stderr)
	}
	assertKept(t, f, "agent-bad")

	// A worktree kept for its unmerged work keeps its resources.
	if res := stop("work"); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	assertKept(t, f, "agent-work")
	if ran := ranIn(t, log); !slices.Equal(ran, []string{"agent-a1", "agent-bad"}) {
		t.Fatalf("remove commands ran in %v, want [agent-a1 agent-bad]", ran)
	}
}
