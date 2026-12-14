package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sustinbebustin/mws/internal/worktree"
)

func newWorktreePruneCmd(jsonOut *bool) *cobra.Command {
	var dryRun, noRemoveCommands bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove every clean, idle, fully merged worktree",
		Long: `prune tidies this working copy's worktrees in three steps:

  1. repairs marked roots whose registration went stale (e.g. after a restore)
  2. runs git worktree prune in the meta repo and every native repo, dropping
     registrations whose directories are gone
  3. removes, like rm without --force, every managed worktree whose native
     repos are clean and on a branch and whose branches hold no commit
     missing from other refs: its [[worktrees.remove]] commands run first,
     and it is kept if a process still runs in it afterwards; the worktree
     prune runs in is kept

It prints what it kept and why. A worktree whose remove command exits non-zero
is kept; prune finishes the others, reports everything and exits 1.
--no-remove-commands skips the commands. --dry-run reports the same, with a
"would run <cmd>" line per remove command, and runs and changes nothing; a
worktree in use is listed as kept only when no remove command would run.`,
		Example: `  mws wt prune --dry-run
  mws wt prune --json
  mws wt prune --no-remove-commands`,
		Args: usageCheckedArgs(cobra.NoArgs, jsonOut),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runWorktreePrune(cmd.Context(), newOutput(cmd, *jsonOut), dryRun, noRemoveCommands)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be repaired, dropped, run and removed; change nothing")
	cmd.Flags().BoolVar(&noRemoveCommands, noRemoveCommandsFlag, false, "skip [[worktrees.remove]]")
	return cmd
}

// wtPruneJSON is the `wt prune --json` shape. Error is set only when prune
// finished but kept a worktree whose remove command failed.
type wtPruneJSON struct {
	worktree.PruneResult
	Error *jsonError `json:"error,omitempty"`
}

func runWorktreePrune(ctx context.Context, o output, dryRun, noRemoveCommands bool) error {
	ws, cfg, err := o.locate()
	if err != nil {
		return err
	}
	r := o.reporter()
	res, err := worktree.Prune(ctx, r, worktree.PruneOptions{
		Workspace: ws, Config: cfg, DryRun: dryRun,
		RunCommand: removeCommandRunner(r, o.stderr, ws, cfg, noRemoveCommands),
	})
	payload := wtPruneJSON{PruneResult: res}
	var cmdErr *worktree.RemoveCommandError
	switch {
	case errors.As(err, &cmdErr):
		// Prune finished: report what it did along with the failure.
		payload.Error = toJSONError(err)
	case err != nil:
		return o.fail(err)
	}
	return errors.Join(err, o.result(payload, func(w io.Writer) error {
		if res.DryRun {
			return printPruneDryRun(w, r, res)
		}
		return printPrune(w, res)
	}))
}

// printPruneDryRun writes one "would <verb> <object>" line per planned change
// to w; what prune would keep, and why, goes to r.
func printPruneDryRun(w io.Writer, r Reporter, res worktree.PruneResult) error {
	var lines []string
	for _, p := range res.Repaired {
		lines = append(lines, "would repair "+p)
	}
	for _, p := range res.Dropped {
		lines = append(lines, "would drop registration of "+p)
	}
	for i := range res.Removed {
		rm := &res.Removed[i]
		lines = append(lines, wouldRemoveLines(rm.Commands, rm.Path)...)
	}
	for _, k := range res.Kept {
		r.Info(fmt.Sprintf("kept %s: %s", k.Name, strings.Join(k.Reasons, "; ")))
	}
	if len(lines) == 0 {
		r.Info("nothing to prune")
		return nil
	}
	_, err := fmt.Fprintln(w, strings.Join(lines, "\n"))
	return err
}

// printPrune writes one line per repair, dropped registration, removal and
// kept worktree of a real prune, or "nothing to prune".
func printPrune(w io.Writer, res worktree.PruneResult) error {
	var lines []string
	for _, p := range res.Repaired {
		lines = append(lines, "repair "+p)
	}
	for _, p := range res.Dropped {
		lines = append(lines, fmt.Sprintf("drop registration of %s (directory gone)", p))
	}
	for i := range res.Removed {
		r := &res.Removed[i]
		lines = append(lines, "remove "+r.Path)
		for _, b := range r.Branches {
			if !b.Deleted {
				lines = append(lines, fmt.Sprintf("kept %s:%s, %s", b.Folder, b.Branch, b.Reason))
			}
		}
	}
	for _, k := range res.Kept {
		lines = append(lines, fmt.Sprintf("kept %s: %s", k.Name, strings.Join(k.Reasons, "; ")))
	}
	if len(lines) == 0 {
		lines = append(lines, "nothing to prune")
	}
	_, err := fmt.Fprintln(w, strings.Join(lines, "\n"))
	return err
}
