# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.10.3] - 2026-12-29

### Changed
- Speed up `mws clone` and `mws include` in a meta workspace that already has a working copy: a new native repo reuses the git objects the same repo in the other copies holds and downloads only the rest. Its branches and commits still come from the configured URL alone, so it holds nothing a peer has not pushed and does not depend on the peer afterwards. If reusing a peer's objects fails, mws warns and clones from the remote alone.
- Clone the repos of one `mws clone` at once, at most four at a time. Each prints one `cloned` line, and git's own output shows only for a repo that fails; a single repo still shows git's progress.
- Run the `[[repos.setup]]` commands of different repos side by side, at most four repos at a time, in `mws clone` and `mws wt new`. Each repo's commands keep their order and stop at its first failure, and root `[[setup]]` and `[[worktrees.setup]]` still run after every repo. With several repos, each output line starts with `<folder> | ` and the commands print without colours or progress bars. A command that relied on another repo's setup having finished belongs under root `[[setup]]`.
- Ask whether to run setup commands before `mws clone` or `mws include` creates anything, not after cloning, so a run needs no attention after its prompts.

## [0.10.2] - 2026-12-29

### Fixed
- Creating several worktrees at once in one meta workspace no longer fails some of them with git's `could not lock config file <meta>/.git/config: File exists`, which Claude Code agents launched together with `isolation: "worktree"` ran into. Concurrent `mws wt new` and `mws wt hook create` runs now wait for each other at the one step that writes to the meta workspace repo, and a create no longer rewrites that repo's git config once the setting is there.

## [0.10.1] - 2026-12-14

### Fixed
- A worktree can be listed and removed again after a native repo it was created from left the working copy, deleted by hand or deleted and cloned again. `mws wt ls`, `wt rm`, `wt rm --force`, `wt prune`, a repeated `wt new` and `mws rm <copy>` all used to fail on git's `not a git repository`, and no mws command could remove the worktree. The checkout left behind is now an orphaned checkout: `wt ls` shows it as `folder:(orphaned)` (`orphaned: true` under `--json`), `wt rm` refuses it (exit `3`) with the way out, because git cannot check it for unsaved work, and `wt rm --force` deletes it with the worktree, lists it under `orphaned`, and removes the other repos' worktrees and branches as usual. `wt prune` keeps such a worktree and says why.

## [0.10.0] - 2026-12-12

### Added
- `[[worktrees.remove]]` commands in `.mws.toml`, the counterpart of `[[worktrees.setup]]`: `mws wt rm`, `mws wt prune`, `mws wt hook remove` and `mws wt hook subagent-stop` run them in the worktree root (`sh -c`, the working copy's exports, output on stderr) before removing it, so a worktree can release a database or stop a background process it owns. They run only after every check on the worktree's work has passed and before the check for running processes. A command that exits non-zero keeps the worktree and exits `1` (`subagent-stop` still exits `0`); `--force` removes anyway. `--no-remove-commands` on `rm` and `prune` skips them, `--dry-run` prints a `would run <cmd>` line for each, and `--json` lists them under `commands` for each removed worktree.

### Changed
- `mws wt rm a b` no longer checks every worktree for running processes before removing any. It still checks the work in every named worktree first, then handles one worktree at a time: remove commands, in-use check, removal. The first worktree that fails stops it, with the earlier ones removed and reported. The in-use refusal now reads `worktree <name> is in use by process(es) ...; it was not removed`.
- `mws wt prune` picks clean, fully merged worktrees without regard to running processes and checks for them after the remove commands. A worktree still in use is kept and reported as before. A worktree whose remove command fails is kept and reported, the rest are pruned, and prune exits `1` with the full result (`--json` adds `error`).

### Security
- Built with Go 1.27.5, which fixes GO-2026-7038 in `encoding/json`.

## [0.9.1] - 2026-11-24

### Fixed
- `mws wt rm` settles the worktree's own branch (`<prefix><name>`) in a native repo whose worktree was switched to a detached HEAD or to another branch. It used to leave that branch behind unreported, and the next `mws wt new <name>` reused it. A branch another worktree has checked out is kept and reported instead of failing the removal partway.

## [0.9.0] - 2026-11-13

### Added
- `mws init` writes an untracked `.claude/settings.local.json` at the meta root that adds the harness dir to Claude Code's `permissions.additionalDirectories`, so editing files through harness symlinks no longer prompts for each one.
- The skeleton ships `.claude/file-suggestion.sh`, wired as Claude Code's `fileSuggestion` command: the `@`-mention picker lists a working copy's files with copy-relative paths, including the native repos and the symlinked harness, honoring `.gitignore` at every level. Needs `jq`; uses `rg` when present.
- The skeleton's `git-repo-reminder` hook denies `git worktree add` anywhere, pointing to `mws wt new` or an `isolation: "worktree"` Agent; other `git worktree` subcommands stay allowed.

### Changed
- `git-repo-reminder` judges the directory git would run in rather than `CLAUDE_PROJECT_DIR`, so it also covers worktree roots and follows `cd` within a command (`cd web && git diff` is allowed). Its denial names the copy's native repos.

### Fixed
- `mws init` makes the skeleton's prebuilt hook binaries executable. They were written `0644`, so the `enforce-root` and `git-repo-reminder` hooks failed to run in new meta workspaces.
- `mws init` writes the Go source of the skeleton's hooks (`main.go`, `go.mod`, `go.sum`) next to their prebuilt `-bin` files. Previously only the binaries shipped.

## [0.8.1] - 2026-10-19

### Fixed
- A new worktree's root no longer shows `CLAUDE.md` as changed in `git status` when the meta repo tracks its own `CLAUDE.md`: `mws wt new` sets `sparse.expectFilesOutsideOfPatterns` in the meta repo so git ignores the harness link there.

## [0.8.0] - 2026-10-16

### Added
- Per-copy port slots, so parallel working copies can run their stacks side by side. `.mws.toml` gains `[ports]` (named base ports, stride, slot cap), `[vars]` (derived values such as URLs) and `[[renders]]` (harness `.render` sources rendered into each copy). Env files and render sources substitute `${VAR}` placeholders at the copy's slot; slot 0 keeps the base ports.
- `mws ports [copy]` shows a copy's slot and exported variables (`--export` for shell use); `mws ports claim|release [copy]` moves a copy onto its own slot or back to the defaults (`--slot N` picks one); `mws ports ls` lists every copy's slot, conflicts and the next free slot; `mws ports check` reports which of the copy's ports are listening. The slot is recorded in a `.mws-ports.env` lease inside the copy, which `just` and direnv can read.
- `mws clone --ports` claims the lowest free slot after cloning. Without it, a workspace with `[ports]` ends the clone with a `[WARN]` that the copy shares the default ports.
- `mws ls` shows each copy's ports (`default` or `slot N`).
- Root `[[setup]]` commands run once per copy after `clone`, `include`, `env sync` and `ports claim|release` (`--setup`/`--no-setup`), and every setup command sees the copy's port and variable exports.
- Every render re-renders the copy's worktrees' carried files that are still untouched, and warns about edited ones instead of overwriting them.
- `mws clone`, `mws rm` and `mws restore` take `--json`; `mws path [copy]` prints a working copy's absolute path, with `--json`.
- `mws env diff [copy|--all]` reports each env file as `same`, `differs`, `missing in copy` or `missing in staging`, exiting `0` only when all are the same.
- `mws shell-init --install` adds the line that loads the shell wrapper to your rc file, once; `mws shell-init --status` says whether the wrapper is active in this shell. The shell argument defaults to the one `$SHELL` names.

### Changed
- **BREAKING:** `mws sync-env` and `mws stage-env` are replaced by `mws env sync [copy] [--all] [--dry-run]` and `mws env stage [copy] [--dry-run] [--force]` (the old names exit `2`). Both cover the optional repos present in a copy; `env stage` skips files holding placeholders unless `--force`, and refuses inside a worktree.
- **BREAKING:** `ls` is the only list spelling: `mws ls`, `mws trash ls`, `mws wt ls`.
- **BREAKING:** `mws ls --json` keys each working copy as `copy` instead of `name`.
- **BREAKING:** `mws relink --prefer` takes `copy|harness|skip` instead of `peer|meta|skip`.
- `mws rm` releases the copy's slot before trashing it, so `mws restore` brings it back on the default ports; `--dry-run`, `--json` and the confirmation name the slot given back.
- `mws clone`, `mws include` and `mws restore` render env files through the same path as `mws env sync`; `restore` resets a restored copy's env files to staging.
- A command that targets a working copy exits `2` when none is named outside a copy or the name is invalid, and `4` when no working copy has that name.
- `mws promote` refuses (exit `3`) mws markers (`.mws-*`) and `[[renders]]` targets, and links the promoted entry into every copy's worktrees.
- Every `--dry-run` prints only `would <verb> <object>` lines on stdout; notes go to stderr.
- `mws trash prune` and `mws trash empty` honour `--json`.
- The shell wrapper cds into the copy after `mws restore` as well as `mws clone`.

### Removed
- `mws migrate`, the sibling-meta to meta-at-root converter.

### Fixed
- `mws add-repo` appends to `.mws.toml` instead of rewriting it, so comments, layout and unknown keys survive.
- `mws init` commits the rendered skeleton, so `mws wt new` works in a fresh workspace; it fails early when no git identity is configured.
- `mws promote` refuses native repo folders and the worktrees dir instead of moving them into the harness.

## [0.7.0] - 2026-10-14

### Added
- Grouped `mws --help`: commands are listed under Workspace, Working copies, Env files, Worktrees, and Shell and info.
- A step that takes a second or more (a clone, a setup command) shows its duration on its `[OK]` line.

### Changed
- Colour follows each stream on its own: progress on stderr and results on stdout are coloured when that stream is a terminal and plain otherwise, with the same text either way. `cd "$(mws clone ...)"` keeps its colours, and `NO_COLOR` turns them off. Colours are the terminal's own, so they follow its theme. See ADR 0013.
- Prompts share one theme, and leaving one with ctrl-c prints `Cancelled.` and exits `1` instead of `user aborted`.
- The final error message starts with `[FAIL]`, matching the progress lines.
- `mws wt ls` with no worktrees prints `no worktrees in <copy>` (`--all`: `no worktrees in any working copy`) to stderr instead of nothing. Stdout stays empty, `--json` and the exit code are unchanged.

## [0.6.0] - 2026-10-14

### Added
- Worktrees. `mws worktree` (alias `mws wt`) creates a worktree of a working copy at `<copy>/.wt/<name>/`: a `git worktree` of every native repo on `wt/<name>` (started at the launching checkout's HEAD), the harness symlinks, the copy's root files and env targets copied in, and setup run. Subcommands: `new`, `ls [--all]`, `path`, `exec`, `rm [--force] [--keep-branch]` and `prune [--dry-run]`; all non-interactive, with `--json` and exit codes `0` ok, `1` failure, `2` usage, `3` refused by a safety check. `rm` never discards uncommitted work or an unmerged branch, and never removes a worktree a foreign process runs in. See ADR 0011.
- Optional `[worktrees]` table in `.mws.toml`: `dir` (default `.wt`), `branch_prefix` (default `wt/`), `repo_setup` (default `true`) and `[[worktrees.setup]]` commands. A config that omits the table round-trips unchanged.
- Hidden `mws wt hook create|remove|subagent-stop` adapt Claude Code's `WorktreeCreate`, `WorktreeRemove` and `SubagentStop` hooks, so `claude -w`, `EnterWorktree` and `isolation: "worktree"` subagents use the same layout; a finished subagent's worktree is removed when it holds no work. `mws init` now writes the three hook entries into the skeleton's `.claude/settings.json`; existing workspaces add them by hand.
- Every command runs headless. Without a terminal on stdin mws never prompts: a missing input fails with exit `2` and the invocation that supplies it, and a confirmation needs `--yes`. New flags: `mws init --description --copies-dir --parent --repo --yes`, `mws clone --no-optional`, `mws relink --prefer peer|meta|skip`. See ADR 0012.
- `--dry-run` on `mws rm`, `mws trash prune`, `mws trash empty`, `mws migrate`, `mws relink` and `mws wt rm`. `--json` on `mws list` and `mws trash list`. Aliases `mws ls`, `mws trash ls` and `mws wt list`. Every command's `--help` shows examples.

### Changed
- Results go to stdout and progress to stderr for every command. `mws init` and `mws clone` print the new working copy's path as the last stdout line; the `Next: cd <path>` hint is gone.
- One exit-code scheme for the whole CLI: `0` ok, `1` failure, `2` usage (unknown commands, including under `mws wt` and `mws trash`, unknown flags, bad arguments, conflicting flags), `3` refused, `4` not found. `mws rm`, `mws restore`, `mws wt path`, `wt exec` and `wt rm` exit `4` (JSON code `not_found`) for a missing name, instead of `1`; `rm` and `restore` say when an earlier run already removed or restored it.
- Retries finish the job: `clone` of an existing copy clones only the repos it lacks and runs their setup (all setup again with `--setup`), `add-repo` of the same URL fills in copies that lack it, `promote` of a promoted entry succeeds, `wt rm a b` skips names already removed, and `relink` no longer rewrites links that are already correct.
- `mws relink` inspects every copy first and refuses, changing nothing, when a diverged file would need a prompt without a terminal or when `--prefer peer` would overwrite one copy's edit with another's. It exits non-zero when any working copy fails, after relinking the others.
- `mws list` shows `(+N worktrees)` per working copy. `mws rm <copy>` refuses while one of its worktrees has a live process and lists its worktrees in the confirmation. `mws restore` repairs the worktrees' git links, `mws relink` refreshes harness links in worktree roots, and `mws trash prune|empty` prune stale meta worktree registrations. `mws sync-env` still updates only the working copy.

## [0.5.0] - 2026-08-11

### Added
- Soft-delete for working copies. `mws rm` now moves a working copy into `<meta>/.trash/` instead of deleting it, so an accidental removal no longer costs uncommitted work or staged env files. The move is a single rename -- instant, and file modes and symlinks are preserved exactly. See ADR 0010.
- `mws restore [name]` brings a trashed working copy back and repairs its harness symlinks. `--as <newname>` restores under a different name; restore never overwrites an existing copy. With no name, it prompts with the contents of the trash.
- `mws trash` (alias `mws trash list`) shows what is in the trash and when each entry expires. `mws trash prune` purges entries past their retention window; `mws trash empty` purges everything.
- Optional `[trash]` table in `.mws.toml`: `retention_days` (default `7`, `0` means keep forever) and `disabled` (`true` restores the old delete-outright behaviour). A config that omits the table round-trips unchanged.

### Changed
- `mws rm` gained `--purge` to delete a working copy outright, skipping the trash. Its confirmation prompt now states which of the two it is about to do.
- Trashed entries are purged opportunistically, when `mws rm`, `mws restore`, or `mws trash` runs -- there is no background timer, so an entry outlives its retention until mws is next run in that workspace. `mws trash prune` forces a sweep.

## [0.4.2] - 2026-08-04

### Changed
- Homebrew formula now publishes to the shared tap `sustinbebustin/homebrew-tap` instead of the project-specific `sustinbebustin/homebrew-mws`. Install with `brew install sustinbebustin/tap/mws`. GitHub redirects the old tap name, so existing installs keep working until they re-tap.

## [0.4.1] - 2026-08-04

### Changed
- The `mws clone` optional-repos prompt now shows the keybinding help footer (space to select, enter to confirm, none to skip) and labels each repo by folder name only, dropping the URL.

## [0.4.0] - 2026-06-12

### Added
- Optional repos: register native repos under `[[optional_repos]]` in `.mws.toml` that are not cloned into every working copy. Pull one into a copy on demand -- at `mws clone` time via a multiselect prompt or `--with <folder>` (repeatable), or into an existing copy with the new `mws include <folder> [copy]`. Register them with `mws add-repo --optional <url> [folder]`, which appends without cloning into existing copies. Optional repos reuse the repo shape, so `[[optional_repos.envs]]` and `[[optional_repos.setup]]` work as for `[[repos]]`. See ADR 0009.
- `mws shell-init <zsh|bash|fish>` prints a shell function that wraps `mws` and auto-cds the parent shell into the new working copy after a successful `mws clone`. Opt-in via `eval "$(mws shell-init zsh)"` (or the equivalent for bash/fish). Without the wrapper, `mws clone` prints a copy-pasteable `Next: cd <path>` hint instead. The handoff uses `MWS_CD_FILE` -- a documented contract any IDE or script can also use. See ADR 0008.

## [0.3.0] - 2026-05-19

### Changed
- **Breaking.** `mws clone <name>` now always runs a fresh `git clone <url> <dst>` for every registered native repo. The `git clone --local` optimisation from a sibling working copy (with post-clone `origin` retarget) has been removed, so the new copy never inherits divergent `.git/` state from a donor. `repo.url` is strictly required at clone time; a missing URL is a per-repo error (`"<folder>: no remote URL configured in .mws.toml"`).

### Removed
- Internal helpers `git.CloneLocal` and `git.SetRemoteURL`, and the donor-selection logic in `mws clone`, are gone with the `--local` optimisation. Recorded as an inline update on ADR 0003.

## [0.2.0] - 2026-05-19

### Added
- Optional `working_copies_dir` top-level key in `.mws.toml`. When set, `mws clone` and `mws init` place working copies at `<meta>/<working_copies_dir>/<name>/` instead of directly under the meta root; every other working-copy-aware subcommand (`list`, `rm`, `relink`, `add-repo`, `promote`, `sync-env`, `stage-env`) honors the same root. Default empty preserves prior behavior.
- `mws init` now prompts for the working-copies subdirectory (optional) alongside the project name, description, and parent directory.

### Changed
- `mws list`, `mws relink`, and `mws rm` now surface a clear parse error when `.mws.toml` is malformed instead of silently scanning the meta root with default values.

## [0.1.2] - 2026-05-19

### Fixed
- `mws clone` now retargets the new working copy's `origin` to the URL declared in `.mws.toml` after a `git clone --local` from a sibling. Previously the new clone's `origin` pointed at the local sibling directory, so `git push`/`pull`/`fetch` missed the canonical remote.

### Added
- Root `.gitignore` covering goreleaser output, the root-level `mws` binary, test/coverage artifacts, per-user agent dirs, and editor/OS cruft.

## [0.1.1] - 2026-05-17

### Changed
- Homebrew formula now lives at the canonical `Formula/mws.rb` path in the tap. Existing `brew install sustinbebustin/mws/mws` continues to work unchanged.

## [0.1.0] - 2026-05-17

### Added
- MIT license.
- `mws version` subcommand prints the version, commit SHA, and build date (populated at release time).
- GitHub Actions CI runs `go build`, `go test`, `golangci-lint`, and `govulncheck` on Linux and macOS for every pull request and push to `main`.
- Tag-driven release pipeline: pushing a `v*` tag publishes darwin and linux binaries (amd64 and arm64) to GitHub Releases via goreleaser, with checksums and a conventional-commit-grouped changelog.
- Homebrew tap: every release pushes a formula to `sustinbebustin/homebrew-mws`, enabling `brew install sustinbebustin/mws/mws`.

[Unreleased]: https://github.com/sustinbebustin/mws/compare/v0.10.3...HEAD
[0.10.3]: https://github.com/sustinbebustin/mws/compare/v0.10.2...v0.10.3
[0.10.2]: https://github.com/sustinbebustin/mws/compare/v0.10.1...v0.10.2
[0.10.1]: https://github.com/sustinbebustin/mws/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/sustinbebustin/mws/compare/v0.9.1...v0.10.0
[0.9.1]: https://github.com/sustinbebustin/mws/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/sustinbebustin/mws/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/sustinbebustin/mws/releases/tag/v0.8.1
[0.8.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.8.0
[0.7.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.7.0
[0.6.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.6.0
[0.5.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.5.0
[0.4.2]: https://github.com/sustinbebustin/mws/releases/tag/v0.4.2
[0.4.1]: https://github.com/sustinbebustin/mws/releases/tag/v0.4.1
[0.4.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.4.0
[0.3.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.3.0
[0.2.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.2.0
[0.1.2]: https://github.com/sustinbebustin/mws/releases/tag/v0.1.2
[0.1.1]: https://github.com/sustinbebustin/mws/releases/tag/v0.1.1
[0.1.0]: https://github.com/sustinbebustin/mws/releases/tag/v0.1.0
