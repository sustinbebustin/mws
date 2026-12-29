package commands

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// cliEnv makes the test binary act as the mws CLI, so a test can run mws as
// a real child process (e.g. under a shell whose cwd is a worktree).
const cliEnv = "MWS_TEST_AS_CLI"

func TestMain(m *testing.M) {
	if os.Getenv(cliEnv) == "1" {
		err := Execute(context.Background(), os.Args[1:])
		if err != nil && !Silent(err) {
			PrintError(os.Stderr, err)
		}
		os.Exit(ExitCode(err))
	}
	os.Exit(m.Run())
}

// mwsResult is one in-process invocation of mws.
type mwsResult struct {
	stdout, stderr string
	code           int
}

// lastLine is the final non-empty stdout line: the path contract of the
// commands that print one.
func (r mwsResult) lastLine() string {
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	return lines[len(lines)-1]
}

// runMWS executes `mws <args>` from cwd through the real root command, as an
// agent would run it: stdin is not a terminal, stdout and stderr are
// captured, and the returned error is printed and mapped to the exit code the
// way main does.
func runMWS(t *testing.T, cwd string, args ...string) mwsResult {
	t.Helper()
	return runMWSIn(t, cwd, "", args...)
}

// runMWSIn is runMWS with stdin fed from the given string.
func runMWSIn(t *testing.T, cwd, stdin string, args ...string) mwsResult {
	t.Helper()
	noTerminal(t)
	var out, errb bytes.Buffer
	var err error
	withCwd(t, cwd, func() {
		root := NewRootCmd()
		root.SetIn(strings.NewReader(stdin))
		root.SetOut(&out)
		root.SetErr(&errb)
		err = execute(t.Context(), root, args)
	})
	if err != nil && !Silent(err) {
		PrintError(&errb, err)
	}
	return mwsResult{stdout: out.String(), stderr: errb.String(), code: ExitCode(err)}
}

// runMWSProcess runs `mws <args>` from cwd as a child process. Unlike runMWS
// it does not change this process's working directory, so several can run at
// once, and it is safe to call from a goroutine: a run that cannot start or
// that outlives the timeout marks the test failed and comes back with code -1.
func runMWSProcess(t *testing.T, cwd string, args ...string) mwsResult {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Errorf("locate the test binary to run mws %v: %v", args, err)
		return mwsResult{code: -1}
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
		res.code = cmd.ProcessState.ExitCode()
		// ExitCode is -1 for a process that never started or was killed.
		if res.code == -1 {
			t.Errorf("run mws %v in %s: %v", args, cwd, err)
		}
	}
	res.stdout, res.stderr = out.String(), errb.String()
	return res
}

// withCwd temporarily changes the working directory for the duration of fn.
func withCwd(t *testing.T, dir string, fn func()) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(old); err != nil {
			t.Fatal(err)
		}
	}()
	fn()
}
