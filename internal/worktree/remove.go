package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sustinbebustin/mws/internal/clierr"
	"github.com/sustinbebustin/mws/internal/config"
	"github.com/sustinbebustin/mws/internal/git"
	"github.com/sustinbebustin/mws/internal/project"
)

// innerRepo is the live state of one native repo's worktree inside a root.
type innerRepo struct {
	folder string
	src    string // the copy's checkout, which owns the registration
	dir    string
	branch string // "" when detached
	dirty  bool
}

// checkouts is what a worktree root holds in place of the copy's native repos.
type checkouts struct {
	// repos are the worktrees a native repo of the copy registers.
	repos []innerRepo
	// orphaned names the folders of the orphaned checkouts: ones no native
	// repo of the copy registers as a worktree, because that repo was deleted
	// or cloned again after the worktree was made. Their branches and commits
	// went with the repo, and git cannot report on their files.
	orphaned []string
}

// folders names every checkout in the root.
func (c checkouts) folders() []string {
	return append(folderNames(c.repos), c.orphaned...)
}

// readCheckouts inspects every checkout inside root.
func readCheckouts(ctx context.Context, copyPath, root string) (checkouts, error) {
	folders, err := nativeRepos(root)
	if err != nil {
		return checkouts{}, fmt.Errorf("list native repos in %s: %w", root, err)
	}
	c := checkouts{repos: make([]innerRepo, 0, len(folders))}
	for _, folder := range folders {
		ir := innerRepo{folder: folder, src: filepath.Join(copyPath, folder), dir: filepath.Join(root, folder)}
		registered, err := registers(ctx, ir.src, ir.dir)
		if err != nil {
			return checkouts{}, fmt.Errorf("%s: list worktrees of %s: %w", folder, ir.src, err)
		}
		if !registered {
			c.orphaned = append(c.orphaned, folder)
			continue
		}
		if ir.branch, err = git.CurrentBranch(ctx, ir.dir); err != nil {
			return checkouts{}, fmt.Errorf("%s: read branch: %w", folder, err)
		}
		if ir.branch == "HEAD" {
			ir.branch = ""
		}
		if ir.dirty, err = git.IsDirty(ctx, ir.dir); err != nil {
			return checkouts{}, fmt.Errorf("%s: read status: %w", folder, err)
		}
		c.repos = append(c.repos, ir)
	}
	return c, nil
}

// registers reports whether the copy's checkout at src lists dir among its
// linked worktrees. It does not when src holds no repo, and when the repo
// there was cloned again and so never made dir, even though dir's gitfile may
// still resolve into it.
func registers(ctx context.Context, src, dir string) (bool, error) {
	if _, err := os.Lstat(filepath.Join(src, ".git")); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	wts, err := git.Worktrees(ctx, src)
	if err != nil {
		return false, err
	}
	for _, w := range wts {
		if sameDir(w.Path, dir) {
			return true, nil
		}
	}
	return false, nil
}

// sameDir reports whether a and b name one directory, however each is
// spelled (a symlink on the way, another letter case on a case-insensitive
// filesystem): a checkout taken for orphaned by spelling alone would be
// deleted by a forced removal.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// Resolve returns the root of the managed worktree called name in the
// workspace's copy: NotFound when nothing is there, refused when what is
// there is not marked and registered.
func Resolve(ctx context.Context, ws *project.Workspace, policy config.WorktreePolicy, name string) (string, error) {
	if ws.WorkingCopy == "" {
		return "", usagef("not inside a working copy: run mws worktree from a working copy (or a worktree of one) under %s", ws.MetaRoot)
	}
	if err := project.ValidateName(name); err != nil {
		return "", usagef("invalid worktree name %q: %w", name, err)
	}
	root := Path(ws.WorkingCopy, policy, name)
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return "", clierr.NotFoundf("no worktree named %s in working copy %s (nothing at %s); `mws wt ls` lists the worktrees", name, ws.WorkingCopy, root)
	}
	managed, err := IsManaged(ctx, ws.MetaRoot, root)
	if err != nil {
		return "", failuref("check worktree %s: %w", root, err)
	}
	if !managed {
		return "", refusedf("%s is not a worktree mws manages (it needs both a %s marker and a registration in the meta repo's `git worktree list`), so mws will not touch it; nothing was changed; inspect it and remove it by hand if it is yours, or run `mws wt prune` to repair a moved worktree", root, project.WorktreeMarkerFileName)
	}
	return root, nil
}

// RemoveOptions describes one `mws wt rm`.
type RemoveOptions struct {
	Workspace *project.Workspace
	Config    *config.Config
	Names     []string
	// Force discards modified and untracked files, and commits on a detached
	// HEAD that no ref reaches, in the inner repos, plus root files mws did
	// not create or that changed since creation.
	Force bool
	// KeepBranch keeps every branch, merged or not.
	KeepBranch bool
	// OnlyIfMerged refuses a worktree with a detached inner repo or with an
	// inner branch holding a commit no other ref reaches, so its directory
	// survives along with the branch.
	OnlyIfMerged bool
	// RunCommand runs the [[worktrees.remove]] commands of each worktree once
	// it has passed the checks on its work and before its in-use check. Nil
	// skips them.
	RunCommand CommandRunner
}

// CommandRunner runs one [[worktrees.remove]] command through `sh -c` with
// its cwd at root, a worktree root. An error means the command failed or
// could not start.
type CommandRunner func(ctx context.Context, root, cmd string) error

// removeCommands lists the [[worktrees.remove]] commands a removal runs, in
// config order without blank entries: none when run is nil.
func removeCommands(policy config.WorktreePolicy, run CommandRunner) []string {
	cmds := []string{}
	if run == nil {
		return cmds
	}
	for _, c := range policy.Remove {
		if cmd := strings.TrimSpace(c.Cmd); cmd != "" {
			cmds = append(cmds, cmd)
		}
	}
	return cmds
}

// RemoveCommandError reports the [[worktrees.remove]] command whose failure
// kept its worktree.
type RemoveCommandError struct {
	Worktree string
	Cmd      string
	// Err is the command's failure, e.g. "exit status 1".
	Err error
}

func (e *RemoveCommandError) Error() string {
	return fmt.Sprintf("worktree %s: %s; %s was not removed; fix the cause, then retry, or rerun `mws wt rm %s` with --no-remove-commands to skip the commands or with --force to remove it even when they fail",
		e.Worktree, e.Reason(), e.Worktree, e.Worktree)
}

func (e *RemoveCommandError) Unwrap() error { return e.Err }

// Reason names the command and how it failed.
func (e *RemoveCommandError) Reason() string {
	return fmt.Sprintf("[[worktrees.remove]] command %#q failed (%v)", e.Cmd, e.Err)
}

// inUseError refuses a worktree that a process outside the caller's own tree
// works in: removing it would pull the directory from under that process.
type inUseError struct {
	name, root string
	pids       PIDs
	// ranCommands is set when the worktree's remove commands ran first.
	ranCommands bool
}

func (e *inUseError) Error() string {
	return fmt.Sprintf("worktree %s is %s in %s; it was not removed; stop those processes (or wait for the agent to finish), then retry", e.name, e.reason(), e.root)
}

// untilCommandsRun is the dry-run warning for a worktree in use whose remove
// commands, which a dry run does not run, may yet stop the processes.
func (e *inUseError) untilCommandsRun() string {
	return fmt.Sprintf("worktree %s is %s; it is removed only if its [[worktrees.remove]] commands stop them", e.name, e.reason())
}

// reason names the processes, and says when the remove commands left them
// running.
func (e *inUseError) reason() string {
	reason := "in use by process(es) " + e.pids.Join(", ")
	if e.ranCommands {
		reason += " that its [[worktrees.remove]] commands left running"
	}
	return reason
}

// BranchOutcome says what happened to one inner repo's branch.
type BranchOutcome struct {
	Folder  string `json:"folder"`
	Branch  string `json:"branch"`
	Deleted bool   `json:"deleted"`
	// UniqueCommits counts commits no other ref reaches; set when counted.
	UniqueCommits int `json:"unique_commits"`
	// Reason says why a branch was kept; empty when deleted.
	Reason string `json:"reason,omitempty"`
}

// Removed describes one removed worktree.
type Removed struct {
	Name     string          `json:"name"`
	Path     string          `json:"path"`
	Branches []BranchOutcome `json:"branches"`
	// Commands lists the [[worktrees.remove]] commands run, in order.
	Commands []string `json:"commands"`
	// FailedCommands lists those of Commands that failed; only a forced
	// removal goes ahead after one.
	FailedCommands []string `json:"failed_commands,omitempty"`
	// Orphaned names the folders of the orphaned checkouts deleted with the
	// worktree; only a forced removal deletes one.
	Orphaned []string `json:"orphaned,omitempty"`
}

// target is one worktree that passed every safety check.
type target struct {
	name string
	root string
	checkouts
}

// Checked is a worktree Check found safe to remove.
type Checked struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Commands lists the [[worktrees.remove]] commands a removal would run.
	Commands []string `json:"commands"`
	// Orphaned names the folders of the orphaned checkouts a removal would
	// delete with the worktree.
	Orphaned []string `json:"orphaned,omitempty"`
}

// Check runs the checks Remove runs -- managed, clean unless forced, merged
// when asked, no foreign process inside -- and reports the worktrees that
// would be removed and the remove commands that would run, changing and
// running nothing. A worktree in use is refused only when no remove command
// would run; otherwise Check warns, since those commands may stop the
// processes.
func Check(ctx context.Context, r Reporter, opts RemoveOptions) ([]Checked, error) {
	targets, err := check(ctx, opts)
	if err != nil {
		return nil, err
	}
	cmds := removeCommands(opts.Config.WorktreePolicy(), opts.RunCommand)
	out := make([]Checked, len(targets))
	for i, t := range targets {
		if pids := liveIn(r, t); len(pids) > 0 {
			inUse := &inUseError{name: t.name, root: t.root, pids: pids}
			if len(cmds) == 0 {
				return nil, &clierr.Error{Kind: clierr.Refused, Err: inUse}
			}
			r.Warn(inUse.untilCommandsRun())
		}
		out[i] = Checked{Name: t.name, Path: t.root, Commands: cmds, Orphaned: t.orphaned}
	}
	return out, nil
}

// Remove removes the named worktrees of the workspace's copy. The checks on
// each worktree's work (see check) run for every name first, and nothing
// changes if one refuses. Then each worktree in turn has its remove commands
// run, is refused if a process still works in it, and is removed. The first
// worktree that fails stops Remove: the ones before it are removed and
// returned with the error, the ones after it are untouched. If the process's
// working directory is inside a target, Remove first changes it to the meta
// root.
func Remove(ctx context.Context, r Reporter, opts RemoveOptions) ([]Removed, error) {
	ws := opts.Workspace
	policy := opts.Config.WorktreePolicy()
	targets, err := check(ctx, opts)
	if err != nil {
		return nil, err
	}
	if err := leaveTargets(ws.MetaRoot, targets); err != nil {
		return nil, failuref("leave the worktree before removing it: %w", err)
	}

	out := make([]Removed, 0, len(targets))
	for _, t := range targets {
		ran, failed, err := runRemoveCommands(ctx, r, t, opts)
		if err != nil {
			return out, err
		}
		if pids := liveIn(r, t); len(pids) > 0 {
			return out, &clierr.Error{Kind: clierr.Refused, Err: &inUseError{name: t.name, root: t.root, pids: pids, ranCommands: len(ran) > 0}}
		}
		for _, folder := range t.orphaned {
			r.Warn(fmt.Sprintf("worktree %s: deleting orphaned checkout %s, which no native repo in %s registers as a worktree (--force)", t.name, folder, ws.WorkingCopy))
		}
		removed, err := removeOne(ctx, ws.MetaRoot, policy, t, opts)
		if err != nil {
			return out, err
		}
		removed.Commands, removed.FailedCommands = ran, failed
		r.OK(fmt.Sprintf("Removed worktree %s", t.name))
		out = append(out, removed)
	}
	return out, nil
}

// runRemoveCommands runs the [[worktrees.remove]] commands in t's root, in
// order. The first failure stops them and keeps the worktree, unless the
// removal is forced: then every command runs and a failure only warns, since
// the directory goes either way. It returns the commands run and, of those,
// the ones that failed.
func runRemoveCommands(ctx context.Context, r Reporter, t target, opts RemoveOptions) (ran, failed []string, err error) {
	ran = []string{}
	for _, cmd := range removeCommands(opts.Config.WorktreePolicy(), opts.RunCommand) {
		ran = append(ran, cmd)
		runErr := opts.RunCommand(ctx, t.root, cmd)
		if runErr == nil {
			continue
		}
		cmdErr := &RemoveCommandError{Worktree: t.name, Cmd: cmd, Err: runErr}
		if !opts.Force {
			return ran, nil, &clierr.Error{Kind: clierr.Failure, Err: cmdErr}
		}
		r.Warn(fmt.Sprintf("worktree %s: %s; removing it anyway (--force)", t.name, cmdErr.Reason()))
		failed = append(failed, cmd)
	}
	return ran, failed, nil
}

// check resolves every named worktree and runs the checks that do not depend
// on running processes; the first refusal stops it.
func check(ctx context.Context, opts RemoveOptions) ([]target, error) {
	ws := opts.Workspace
	policy := opts.Config.WorktreePolicy()
	targets := make([]target, 0, len(opts.Names))
	for _, name := range opts.Names {
		root, err := Resolve(ctx, ws, policy, name)
		if err != nil {
			return nil, err
		}
		co, err := readCheckouts(ctx, ws.WorkingCopy, root)
		if err != nil {
			return nil, failuref("inspect worktree %s: %w", name, err)
		}
		repos := co.repos
		if !opts.Force {
			if len(co.orphaned) > 0 {
				return nil, refusedf("worktree %s has orphaned checkouts (%s): no native repo in %s registers them as a worktree (the repo was deleted or cloned again), so mws cannot check them for unsaved work; nothing was removed; save anything you need from them in %s, then rerun with --force to delete them with the worktree", name, strings.Join(co.orphaned, ", "), ws.WorkingCopy, root)
			}
			if dirty := dirtyFolders(repos); len(dirty) > 0 {
				return nil, refusedf("worktree %s has modified or untracked files in %s; nothing was removed; commit or stash them there, or rerun with --force to discard them", name, strings.Join(dirty, ", "))
			}
			changed, err := rootChanges(root, co.folders())
			if err != nil {
				return nil, failuref("inspect the root of worktree %s: %w", name, err)
			}
			if len(changed) > 0 {
				return nil, refusedf("worktree %s has files at its root that mws did not put there or that changed since creation (%s), and no git repo tracks them; nothing was removed; move them out of %s, or rerun with --force to discard them", name, strings.Join(changed, ", "), root)
			}
			detached, err := detachedWork(ctx, repos)
			if err != nil {
				return nil, failuref("inspect worktree %s: %w", name, err)
			}
			if len(detached) > 0 {
				return nil, refusedf("worktree %s has commits on a detached HEAD that no branch reaches (%s), and git deletes them with the worktree; nothing was removed; create a branch there (`git switch -c <branch>`), or rerun with --force to discard them", name, strings.Join(detached, "; "))
			}
		}
		if opts.OnlyIfMerged {
			unmerged, err := unmergedWork(ctx, repos)
			if err != nil {
				return nil, failuref("inspect worktree %s: %w", name, err)
			}
			if len(unmerged) > 0 {
				return nil, refusedf("worktree %s holds work no other ref reaches (%s); nothing was removed; merge or push it, then run `mws wt rm %s`", name, strings.Join(unmerged, "; "), name)
			}
		}
		targets = append(targets, target{name: name, root: root, checkouts: co})
	}
	return targets, nil
}

func folderNames(repos []innerRepo) []string {
	names := make([]string, len(repos))
	for i, ir := range repos {
		names[i] = ir.folder
	}
	return names
}

func dirtyFolders(repos []innerRepo) []string {
	var dirty []string
	for _, ir := range repos {
		if ir.dirty {
			dirty = append(dirty, ir.folder)
		}
	}
	return dirty
}

// detachedWork describes each detached inner repo whose HEAD holds commits no
// ref reaches, naming the HEAD so the work can still be recovered.
func detachedWork(ctx context.Context, repos []innerRepo) ([]string, error) {
	var out []string
	for _, ir := range repos {
		if ir.branch != "" {
			continue
		}
		n, err := git.DetachedUniqueCommits(ctx, ir.dir)
		if err != nil {
			return nil, fmt.Errorf("%s: count commits on the detached HEAD: %w", ir.folder, err)
		}
		if n == 0 {
			continue
		}
		head, err := git.ResolveCommit(ctx, ir.dir, "HEAD")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ir.folder, err)
		}
		out = append(out, fmt.Sprintf("%s: %s at %s", ir.folder, unmergedReason(n), shortID(head)))
	}
	return out, nil
}

// unmergedWork describes each inner repo whose commits would survive only on
// its own branch, or that is detached (its reachability is not checked).
func unmergedWork(ctx context.Context, repos []innerRepo) ([]string, error) {
	var out []string
	for _, ir := range repos {
		n := 0
		if ir.branch != "" {
			var err error
			if n, err = git.UniqueCommits(ctx, ir.src, ir.branch); err != nil {
				return nil, fmt.Errorf("%s: count unmerged commits on %s: %w", ir.folder, ir.branch, err)
			}
		}
		if reason, ok := unmergedRepo(ir.folder, ir.branch, n); ok {
			out = append(out, reason)
		}
	}
	return out, nil
}

// unmergedRepo describes one inner repo whose work would be lost with its
// worktree: detached (branch "", reachability not checked) or holding
// uniqueCommits no other ref reaches. ok is false when nothing would be lost.
func unmergedRepo(folder, branch string, uniqueCommits int) (reason string, ok bool) {
	switch {
	case branch == "":
		return folder + ": detached HEAD", true
	case uniqueCommits > 0:
		return fmt.Sprintf("%s:%s has %s", folder, branch, unmergedReason(uniqueCommits)), true
	}
	return "", false
}

// leaveTargets moves the process out of any target so its own cwd neither
// blocks removal nor dangles afterwards.
func leaveTargets(metaRoot string, targets []target) error {
	cwd, err := os.Getwd()
	if err != nil {
		return nil // already in a deleted directory; nothing to leave
	}
	for _, t := range targets {
		if cwd == t.root || strings.HasPrefix(cwd, t.root+string(filepath.Separator)) {
			return os.Chdir(metaRoot)
		}
	}
	return nil
}

// liveIn returns the pids of the processes outside the caller's own tree
// whose cwd is inside t, and warns when that cannot be checked.
func liveIn(r Reporter, t target) PIDs {
	live := scanProcesses()
	if !live.supported {
		r.Warn(fmt.Sprintf("cannot list process working directories on this system, so worktree %s was not checked for running processes", t.name))
		return nil
	}
	return live.in(t.root)
}

// RefuseLive refuses, naming every one, when a process outside the caller's
// own tree works inside any of entries (as List fills Entry.Live): removing
// it would pull the directory from under that process.
func RefuseLive(entries []Entry) error {
	var live []string
	for i := range entries {
		e := &entries[i]
		if len(e.Live) > 0 {
			live = append(live, fmt.Sprintf("%s (process(es) %s in %s)", e.Name, e.Live.Join(", "), e.Path))
		}
	}
	if len(live) == 0 {
		return nil
	}
	return refusedf("worktrees in use: %s; nothing was removed; stop those processes (or wait for the agent to finish), then retry", strings.Join(live, "; "))
}

func unmergedReason(n int) string {
	if n == 1 {
		return "1 commit not merged anywhere"
	}
	return fmt.Sprintf("%d commits not merged anywhere", n)
}

// removeOne removes the inner worktrees, settles their branches, deletes the
// orphaned checkouts, then removes the anchor and whatever mws-made files
// remain in the root.
func removeOne(ctx context.Context, metaRoot string, policy config.WorktreePolicy, t target, opts RemoveOptions) (Removed, error) {
	res := Removed{Name: t.name, Path: t.root, Branches: []BranchOutcome{}}
	for _, ir := range t.repos {
		var err error
		if opts.Force {
			err = git.RemoveWorktreeForce(ctx, ir.src, ir.dir)
		} else {
			err = git.RemoveWorktree(ctx, ir.src, ir.dir)
		}
		if err != nil {
			return res, failuref("remove worktree %s: %s: %w\nthe repos listed before %s were already removed; the rest of %s is intact; fix the cause, then rerun `mws wt rm %s`", t.name, ir.folder, err, ir.folder, t.root, t.name)
		}
		outcomes, err := settleBranches(ctx, policy.BranchPrefix+t.name, ir, opts.KeepBranch)
		res.Branches = append(res.Branches, outcomes...)
		if err != nil {
			return res, failuref("remove worktree %s: %s: %w", t.name, ir.folder, err)
		}
	}
	// No repo registers an orphaned checkout, so there is no registration to
	// drop and no branch to settle: only its directory is left.
	for _, folder := range t.orphaned {
		if err := os.RemoveAll(filepath.Join(t.root, folder)); err != nil {
			return res, failuref("remove worktree %s: delete orphaned checkout %s: %w\nits native repo worktrees are already removed; fix the cause, then rerun `mws wt rm %s --force`", t.name, folder, err, t.name)
		}
		res.Orphaned = append(res.Orphaned, folder)
	}
	if err := git.RemoveWorktreeForce(ctx, metaRoot, t.root); err != nil {
		return res, failuref("remove worktree %s: unregister its root from the meta repo: %w\nits native repo worktrees are already removed", t.name, err)
	}
	if err := os.RemoveAll(t.root); err != nil {
		return res, failuref("remove worktree %s: delete %s: %w", t.name, t.root, err)
	}
	return res, nil
}

// settleBranches settles the branch the removed inner repo was on and, when
// the repo had left it (for another branch or a detached HEAD), the worktree's
// own branch (ownBranch, <prefix><name>) if the copy's checkout still has it.
// It returns the outcomes reached before any error.
func settleBranches(ctx context.Context, ownBranch string, ir innerRepo, keep bool) ([]BranchOutcome, error) {
	var branches []string
	if ir.branch != "" {
		branches = append(branches, ir.branch)
	}
	if ir.branch != ownBranch {
		exists, err := git.BranchExists(ctx, ir.src, ownBranch)
		if err != nil {
			return nil, fmt.Errorf("look up branch %s: %w", ownBranch, err)
		}
		if exists {
			branches = append(branches, ownBranch)
		}
	}
	out := make([]BranchOutcome, 0, len(branches))
	for _, branch := range branches {
		o, err := settleBranch(ctx, ownBranch, ir, branch, keep)
		if err != nil {
			return out, err
		}
		out = append(out, o)
	}
	return out, nil
}

// settleBranch deletes branch in the inner repo's source checkout when mws
// owns it (it is the worktree's own branch, ownBranch) and no commit on it
// would be lost.
func settleBranch(ctx context.Context, ownBranch string, ir innerRepo, branch string, keep bool) (BranchOutcome, error) {
	o := BranchOutcome{Folder: ir.folder, Branch: branch}
	n, err := git.UniqueCommits(ctx, ir.src, branch)
	if err != nil {
		return o, fmt.Errorf("count unmerged commits on %s: %w", branch, err)
	}
	o.UniqueCommits = n
	switch {
	case keep:
		o.Reason = "--keep-branch"
	case branch != ownBranch:
		o.Reason = fmt.Sprintf("not named %s, so mws does not own it", ownBranch)
	case n > 0:
		o.Reason = unmergedReason(n)
	default:
		// git refuses to delete a branch a worktree has checked out.
		holder, err := branchHolder(ctx, ir.src, branch, "")
		if err != nil {
			return o, fmt.Errorf("list worktrees: %w", err)
		}
		if holder != "" {
			o.Reason = "checked out at " + holder
			return o, nil
		}
		if err := git.DeleteBranch(ctx, ir.src, branch); err != nil {
			return o, err
		}
		o.Deleted = true
	}
	return o, nil
}
