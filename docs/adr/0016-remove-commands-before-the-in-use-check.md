# Remove commands run between the work checks and the in-use check

`[[worktrees.remove]]` in the **mws config** lists **Remove commands**: shell strings run via `sh -c` in a **Worktree**'s root, with the environment **Setup commands** get, before mws removes it. `mws wt rm`, `mws wt prune`, `mws wt hook remove` and `mws wt hook subagent-stop` run them. A removal goes through three steps in a fixed order:

1. **Work checks**, which no running process can change: marked and registered, native repos clean, no unreachable detached commits, root files unchanged, and fully merged for `prune` and `subagent-stop`.
2. **Remove commands**, in config order.
3. **In-use check** (a process outside mws's own tree with its cwd in the worktree), then the removal.

## Why

A worktree can own something outside its directory: a per-worktree database stack, a dev server, a container. When that thing is a process running out of the worktree, the in-use check refused every removal, `ls` showed the worktree as live so `prune` skipped it, and the stop hook kept every agent worktree that had touched it. A wrapper script around `mws wt rm` cannot fix this: it has to run before mws's checks, so a worktree that mws then refuses for uncommitted files has already lost its database, and it covers neither `prune` nor the hooks.

Placing the commands after the work checks means a refused worktree keeps its resources. Placing them before the in-use check lets them stop the processes that check looks for, and keeps the check meaningful: whatever still runs there afterwards is something the commands do not own, such as an agent.

## Considered options

- **Run them before every check, or after the removal.** Rejected. Before: a refusal destroys resources of a worktree that stays. After: the commands have no directory to run in and cannot unblock the in-use check.
- **Skip the in-use check when remove commands are configured.** Rejected. The check protects processes the commands know nothing about.
- **Keep "check every name, then remove" for `wt rm a b`.** Rejected. It would run every worktree's commands before knowing whether any of them is still in use, leaving kept worktrees without their resources. Instead the work checks run for every name first, and then each worktree gets its commands, its in-use check and its removal in turn. The first that fails stops `rm`; earlier ones are removed and reported, later ones are untouched.
- **A remove-command failure as a refusal (exit 3).** Rejected. Exit 3 means a safety invariant held; a failing project script is a failure (exit 1) whose fix is in the script.
- **`--force` skipping the commands.** Rejected. The resource should not outlive the directory, so `--force` runs every command and only stops a failure from blocking the removal. `--no-remove-commands` is the opt-out, as `--no-setup` is for `wt new`.
- **Stopping `prune` at the first failing command.** Rejected. One worktree with a broken command would block every worktree sorted after it. `prune` keeps that worktree, reports it, prunes the rest and exits 1.
- **Prompting, as setup commands do.** Rejected. Every `mws wt` command is non-interactive (ADR-0012), and the hooks have no terminal.

## Consequences

- `prune` no longer treats a running process as a reason to skip a worktree. It picks clean, fully merged worktrees, runs their commands, and keeps the ones still in use, reporting them as before.
- `--dry-run` runs nothing, so it cannot know whether the commands would stop a worktree's processes. It prints `would run <cmd>` per command per worktree, refuses a worktree in use (`prune`: keeps it) only when no command would run, and otherwise warns and lists it.
- The in-use refusal of `wt rm` names one worktree and no longer says "nothing was removed", which stopped being true for a later name.
- `--json` lists the commands run under `commands` for each removed worktree, and under `failed_commands` the ones a forced removal went ahead after.
- The hook adapters take no opt-out. `subagent-stop` still always exits 0 and says on stderr why a worktree was kept.
- `mws rm <copy>` does not run remove commands for the copy's worktrees; it still refuses while one of them has a live process. Remove the worktrees first.
