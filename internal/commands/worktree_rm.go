package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/sustinbebustin/mws/internal/clierr"
	"github.com/sustinbebustin/mws/internal/config"
	"github.com/sustinbebustin/mws/internal/project"
	"github.com/sustinbebustin/mws/internal/worktree"
)

type wtRmFlags struct {
	force, keepBranch, dryRun, noRemoveCommands bool
}

// noRemoveCommandsFlag is the opt-out of [[worktrees.remove]], the removal
// counterpart of `wt new --no-setup`.
const noRemoveCommandsFlag = "no-remove-commands"

// removeCommandRunner returns the runner of the [[worktrees.remove]] commands
// for the worktrees of ws's working copy, or nil when skip is set. Each
// command gets the copy's export set, as setup commands do, and streams its
// output to w, so stdout stays reserved for the result.
func removeCommandRunner(r Reporter, w io.Writer, ws *project.Workspace, cfg *config.Config, skip bool) worktree.CommandRunner {
	if skip {
		return nil
	}
	var heading string
	return func(ctx context.Context, root, line string) error {
		exports, err := workingCopy{metaRoot: ws.MetaRoot, cfg: cfg, path: ws.WorkingCopy}.exports()
		if err != nil {
			return fmt.Errorf("it did not run: %w", err)
		}
		if root != heading {
			r.Heading(fmt.Sprintf("Remove: %s ...", filepath.Base(root)))
			heading = root
		}
		r.Info("$ " + line)
		start := time.Now()
		cmd := shellCommand(ctx, root, line, exports)
		cmd.Stdout = w
		cmd.Stderr = w
		if err := cmd.Run(); err != nil {
			return err
		}
		r.Done(line, time.Since(start))
		return nil
	}
}

func newWorktreeRmCmd(jsonOut *bool) *cobra.Command {
	var f wtRmFlags
	cmd := &cobra.Command{
		Use:   "rm <name>...",
		Short: "Remove worktrees, deleting their fully merged branches",
		Long: `rm removes each named worktree: its native repo worktrees, then its root.
A branch named <prefix><name> is deleted in every native repo that has it,
whatever that repo's worktree has checked out, but only when other branches,
tags or remote-tracking branches reach all of its commits and no other
worktree has it checked out; otherwise it is kept and reported. --keep-branch
keeps every branch.

rm first checks the work in every named worktree, and one refusal (exit 3)
changes nothing: a directory that is not both marked and registered, a native
repo with modified or untracked files or with commits on a detached HEAD that
no branch reaches, root files mws did not create or that changed since
creation, and an orphaned checkout (--force discards all four).

An orphaned checkout is a folder in the worktree that no native repo of the
working copy registers as a worktree, because that repo was deleted or cloned
again. Git cannot check it for unsaved work, so rm names it and refuses;
--force deletes it with the worktree and settles the other repos as usual.

Then, one worktree at a time: the [[worktrees.remove]] commands run in its
root (sh -c, the working copy's exports, output on stderr), rm refuses (exit
3) if a process outside its own process tree is still running there, and the
worktree is removed. A command that exits non-zero keeps its worktree (exit
1); with --force every command still runs and a failure only warns.
--no-remove-commands skips them. The first worktree that fails stops rm: the
ones before it are removed and reported, the ones after it are untouched and
their commands have not run. The live check needs /proc; on other systems it
is skipped with a warning.

A name with no worktree exits 4 (not_found), so a retried rm can tell "already
gone" from a failure. --dry-run runs the checks and prints "would run <cmd>"
for each remove command and "would remove <path>" for each worktree, running
and changing nothing; a worktree in use is refused only when no remove command
would run, and otherwise gets a warning, since those commands may stop the
processes.`,
		Example: `  mws wt rm 04
  mws wt rm 04 --dry-run --json
  mws wt rm 04 05 --keep-branch --json
  mws wt rm 04 --no-remove-commands`,
		Args: usageCheckedArgs(cobra.MinimumNArgs(1), jsonOut),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorktreeRm(cmd.Context(), newOutput(cmd, *jsonOut), args, f)
		},
	}
	cmd.Flags().BoolVar(&f.force, "force", false, "discard modified and untracked files and unreachable detached commits in the native repos, changed files at the root, and orphaned checkouts; remove even when a [[worktrees.remove]] command fails")
	cmd.Flags().BoolVar(&f.keepBranch, "keep-branch", false, "keep every branch, merged or not")
	cmd.Flags().BoolVar(&f.dryRun, "dry-run", false, "run the checks and list what would be run and removed; change nothing")
	cmd.Flags().BoolVar(&f.noRemoveCommands, noRemoveCommandsFlag, false, "skip [[worktrees.remove]]")
	return cmd
}

func runWorktreeRm(ctx context.Context, o output, names []string, f wtRmFlags) error {
	ws, cfg, err := o.locate()
	if err != nil {
		return err
	}
	// A retried rm finds some names already gone: skip those, so the rest are
	// still removed. Only when every name is gone is it "not found".
	present, missing := splitMissing(ctx, ws, cfg, names)
	if len(present) == 0 {
		return o.fail(clierr.NotFoundf("no worktree named %s in working copy %s; a previous rm may have removed them; `mws wt ls` lists the worktrees",
			strings.Join(missing, ", "), ws.WorkingCopy))
	}
	r := o.reporter()
	for _, name := range missing {
		r.Info(fmt.Sprintf("No worktree named %s; skipped", name))
	}
	opts := worktree.RemoveOptions{
		Workspace: ws, Config: cfg, Names: present, Force: f.force, KeepBranch: f.keepBranch,
		RunCommand: removeCommandRunner(r, o.stderr, ws, cfg, f.noRemoveCommands),
	}

	if f.dryRun {
		checked, err := worktree.Check(ctx, r, opts)
		if err != nil {
			return o.fail(err)
		}
		return o.result(struct {
			DryRun   bool               `json:"dry_run"`
			Removed  []worktree.Checked `json:"removed"`
			NotFound []string           `json:"not_found"`
		}{true, checked, missing}, func(w io.Writer) error {
			for _, c := range checked {
				if _, err := fmt.Fprintln(w, strings.Join(wouldRemoveLines(c.Commands, c.Path), "\n")); err != nil {
					return err
				}
			}
			return nil
		})
	}

	removed, err := worktree.Remove(ctx, r, opts)
	switch {
	case err == nil:
		return o.result(struct {
			Removed  []worktree.Removed `json:"removed"`
			NotFound []string           `json:"not_found"`
		}{removed, missing}, func(w io.Writer) error { return printRemoved(w, removed) })
	case len(removed) == 0:
		return o.fail(err)
	case o.json:
		// A later name failed after earlier ones were removed: report both.
		return errors.Join(err, writeJSON(o.stdout, struct {
			Removed  []worktree.Removed `json:"removed"`
			NotFound []string           `json:"not_found"`
			Error    *jsonError         `json:"error"`
		}{removed, missing, toJSONError(err)}))
	default:
		return errors.Join(err, printRemoved(o.stdout, removed))
	}
}

// splitMissing separates the names with no worktree from the rest; any other
// problem with a name is left for Remove to report.
func splitMissing(ctx context.Context, ws *project.Workspace, cfg *config.Config, names []string) (present, missing []string) {
	missing = []string{}
	for _, name := range names {
		if _, err := worktree.Resolve(ctx, ws, cfg.WorktreePolicy(), name); clierr.KindOf(err) == clierr.NotFound {
			missing = append(missing, name)
			continue
		}
		present = append(present, name)
	}
	return present, missing
}

// wouldRemoveLines are the dry-run lines for one worktree: a "would run" line
// per remove command, then "would remove" for its root.
func wouldRemoveLines(cmds []string, root string) []string {
	lines := make([]string, 0, len(cmds)+1)
	for _, cmd := range cmds {
		lines = append(lines, "would run "+cmd)
	}
	return append(lines, "would remove "+root)
}

// printRemoved writes one line per removed worktree and one per kept branch.
func printRemoved(w io.Writer, removed []worktree.Removed) error {
	for i := range removed {
		r := &removed[i]
		if _, err := fmt.Fprintf(w, "removed %s\n", r.Path); err != nil {
			return err
		}
		for _, b := range r.Branches {
			if b.Deleted {
				continue
			}
			if _, err := fmt.Fprintf(w, "kept %s:%s, %s\n", b.Folder, b.Branch, b.Reason); err != nil {
				return err
			}
		}
	}
	return nil
}
