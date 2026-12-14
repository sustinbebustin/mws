package commands

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/sustinbebustin/mws/internal/worktree"
)

func newWorktreeLsCmd(jsonOut *bool) *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List worktrees with their branches, state and liveness",
		Long: `ls lists the worktrees of this working copy (--all: of every copy). A managed
worktree shows each native repo as folder:branch@sha, marked dirty when it has
modified or untracked files and +N when N commits on its branch are reachable
from no other ref; then the pids of processes running inside it and its age.
A folder shown as folder:(orphaned) is an orphaned checkout: no native repo of
the working copy registers it as a worktree, because that repo was deleted or
cloned again. rm --force deletes it with the worktree.

orphan: registered in the meta repo, directory gone (prune drops it).
unmanaged: a directory in the worktrees dir without marker and registration,
or a native repo worktree registered outside the worktrees dir. mws never
removes unmanaged entries.

With no entries, stdout stays empty and a "no worktrees in ..." line goes to
stderr; --json prints {"worktrees": []}. Either way the exit code is 0.`,
		Example: `  mws wt ls
  mws wt ls --all --json`,
		Args: usageCheckedArgs(cobra.NoArgs, jsonOut),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runWorktreeLs(cmd.Context(), newOutput(cmd, *jsonOut), all)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "list the worktrees of every working copy")
	return cmd
}

func runWorktreeLs(ctx context.Context, o output, all bool) error {
	ws, cfg, err := o.locate()
	if err != nil {
		return err
	}
	entries, err := worktree.List(ctx, o.reporter(), worktree.ListOptions{Workspace: ws, Config: cfg, All: all})
	if err != nil {
		return o.fail(err)
	}
	if entries == nil {
		entries = []worktree.Entry{}
	}
	if !o.json && len(entries) == 0 {
		// stderr, so scripts parsing stdout still see an empty list.
		o.reporter().Info(emptyWorktreesMessage(ws.WorkingCopy, all))
		return nil
	}
	return o.result(struct {
		Worktrees []worktree.Entry `json:"worktrees"`
	}{entries}, func(w io.Writer) error { return printWorktrees(w, entries, all) })
}

// emptyWorktreesMessage says where ls looked when it found nothing.
func emptyWorktreesMessage(workingCopy string, all bool) string {
	if all {
		return "no worktrees in any working copy"
	}
	return "no worktrees in " + filepath.Base(workingCopy)
}

// printWorktrees writes one aligned line per entry; with all, each name is
// prefixed with its working copy.
func printWorktrees(w io.Writer, entries []worktree.Entry, all bool) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for i := range entries {
		e := &entries[i]
		name := e.Name
		if all {
			name = filepath.Base(e.Copy) + "/" + e.Name
		}
		if e.State != worktree.Managed {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, e.State, e.Path, e.Detail)
			continue
		}
		repos := describeRepos(e.Repos)
		if len(e.RootFiles) > 0 {
			repos += ", root:" + strings.Join(e.RootFiles, ",")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, repos, describeLive(e.Live), describeAge(e))
	}
	return tw.Flush()
}

func describeRepos(repos []worktree.RepoStatus) string {
	parts := make([]string, 0, len(repos))
	for _, r := range repos {
		if r.Orphaned {
			parts = append(parts, r.Folder+":(orphaned)")
			continue
		}
		branch := r.Branch
		if branch == "" {
			branch = "(detached)"
		}
		s := fmt.Sprintf("%s:%s@%.7s", r.Folder, branch, r.SHA)
		if r.Dirty {
			s += " dirty"
		}
		if r.UniqueCommits > 0 {
			s += fmt.Sprintf(" +%d", r.UniqueCommits)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

func describeLive(pids worktree.PIDs) string {
	if len(pids) == 0 {
		return "idle"
	}
	return "live " + pids.Join(",")
}

func describeAge(e *worktree.Entry) string {
	if e.Created == nil {
		return "age unknown"
	}
	d := time.Duration(e.AgeSeconds) * time.Second
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
