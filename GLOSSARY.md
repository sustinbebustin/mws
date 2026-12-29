# mws

A Go CLI (`mws`) that manages "meta workspaces" -- a directory layout for spinning up an AI-harness layer around one or more native git repos, with cheap parallel working copies that share the harness via symlinks.

## Language

**Meta workspace**:
A git-versioned directory containing the **Harness dir**, the **mws config**, and (as untracked children) any **Working copies**. Named after the project (e.g. `my-project/`). Its working tree is allowlist-gitignored so only the harness and config are tracked; working copies are intentionally invisible to its git.
_Avoid_: meta repo (overloaded), workspace (generic), meta dir.

**Harness dir**:
The fan-out source inside a **Meta workspace**, at `.mws/`. Every top-level entry here is symlinked into every **Working copy** -- no exclusions. Holds the AI harness (`.claude/`, `.workspace/`), shared project docs (`CLAUDE.md`, `justfile`), and anything else that should appear in every copy.
_Avoid_: shared dir, mws dir (collides with the CLI name).

**Working copy**:
A non-git directory living inside its **Meta workspace**, containing **Native repo** clones and symlinks to every entry in the meta's **Harness dir**. Where you actually edit code and run agents.
_Avoid_: project root, checkout.

**Promote**:
Moving a file or directory created in a **Working copy** into the meta's **Harness dir** and replacing it with a symlink, so the item becomes shared across peers and versioned by the meta's git. The `mws promote <path>` subcommand does this and backfills the symlink into every existing peer.
_Avoid_: share, sync (overloaded), publish.

**Native repo**:
An independent git repository (e.g., `frontend/`, `backend/`) cloned inside a **Working copy**. Has its own `.git/`; never a submodule, never sharing storage with peers in a way that affects refs/index.
_Avoid_: subrepo, nested repo (implies submodule), child repo.

**Optional repo**:
A **Native repo** registered in the **mws config** under `[[optional_repos]]` that mws does *not* clone into every **Working copy**. Instead it is pulled into a specific copy on demand: chosen at `mws clone` time (the multiselect prompt or `--with <folder>`) or added later with `mws include <folder>`. Shares the **Native repo** shape (folder, URL, **Env staging** mappings, **Setup commands**); once cloned into a copy it is an ordinary **Native repo**. The "optional" qualifier names the clone *policy*, not the repo's nature. Registered with `mws add-repo --optional`.
_Avoid_: extra repo, addon, side repo.

**Worktree**:
A child of a **Working copy**, at `<copy>/<worktrees dir>/<name>/` (default `.wt`), created by `mws worktree`. Holds one `git worktree` per **Native repo** on branch `<prefix><name>` (default `wt/<name>`), shares the **Harness dir** by symlink, and gets copies of the working copy's per-copy state (root files, **Env staging** targets). Its root is a detached, sparse linked worktree of the **Meta workspace** repo, marked by `.mws-worktree.toml`. For short-lived parallel work inside one copy; a separate line of work is a **Peer working copy**.
_Avoid_: clone, peer, sub-copy, branch (overloaded).

**Orphaned checkout**:
A folder in a **Worktree** that holds a `.git` entry but that no **Native repo** of the **Working copy** registers as a `git worktree`: the repo it was made from was deleted from the copy, or deleted and cloned again. Its branches and commits went with that repo and git reports nothing about its files, so `mws wt ls` marks it, and `mws wt rm` refuses it unless `--force`, which deletes it with the worktree.
_Avoid_: orphan (a worktree registration whose directory is gone), stale repo, dangling worktree.

**Peer working copies**:
Multiple **Working copies** living side-by-side inside the same **Meta workspace**, all symlinking the same **Harness dir**. Created via `mws clone` for parallel work.
_Avoid_: duplicates, branches (overloaded with git).

**Peer seeding**:
Filling a new **Native repo** clone's object store from the same repo in **Peer working copies**, so only what no peer holds is downloaded. Branches, tags and the checked-out commit always come from the remote, and the new repo keeps no link to its peers: it is the repo a clone from the remote alone would give.
_Avoid_: donor clone, local clone (both name the removed behaviour that inherited a peer's branches), cache, reference (overloaded with git refs).

**Skeleton**:
The template content embedded in the `mws` binary via `//go:embed`. Rendered into a fresh **Meta workspace** on `mws init`.
_Avoid_: template (overloaded with go templates and GitHub template repos), boilerplate.

**mws config**:
A single TOML file at the root of the **Meta workspace** (e.g. `.mws.toml`). Holds project name, description, the list of **Native repos** (folder + URL), per-repo **Env staging** mappings and **Setup commands**, and the tables behind **Port slots**: `[ports]`, `[vars]`, `[[renders]]` and root `[[setup]]`. Discovered by walking up from cwd. Not symlinked into working copies.
_Avoid_: manifest, project file.

**Env staging**:
A dedicated directory inside the **Meta workspace** (`.envs/`, organized per **Native repo**) holding canonical env files. Per-repo entries in the **mws config** map staged files to target paths inside each clone's native repo. Files are **copied** into a **Working copy** on `mws clone` (not symlinked), so peers can diverge freely (different ports, different external service keys, etc.). The copy is a **Render**: `${VAR}` placeholders for the copy's **Port lease** are substituted on the way in. `mws env sync [copy]` re-renders from staging to reset a copy to the staged defaults; `mws env stage [copy]` captures a copy's files back into staging; `mws env diff` shows which copies differ from staging. Not tracked by the meta's git.
_Avoid_: env vault (sounds like secrets management), env dir (ambiguous).

**Setup commands**:
Shell commands listed in the **mws config**, run via `sh -c` with the **Port lease** in their environment. Per-**Native repo** ones (`[[repos.setup]]`, cwd = the repo) run when the repo is cloned by `mws clone`, `mws include` or `mws worktree new`. Root-level ones (`[[setup]]`, cwd = the **Working copy** root; `[[worktrees.setup]]` for a **Worktree**) run after every **Render**: clone, include, `env sync`, `ports claim`, `ports release`. Opt-in: the user is prompted before execution and can override the prompt with `--setup` / `--no-setup`; without a terminal one of the two is required.
_Avoid_: hooks (implies a broader lifecycle that does not exist), scripts (overloaded with package.json's name-keyed semantics).

**Remove commands**:
Shell commands listed in the **mws config** under `[[worktrees.remove]]`, run via `sh -c` in a **Worktree**'s root with the same environment as **Setup commands**, to release what the worktree owns outside its directory (a database, a background process) before mws removes it. They run once the worktree has passed every check on its work and before the check for processes running in it; a non-zero exit keeps the worktree. Not prompted for; `--no-remove-commands` skips them.
_Avoid_: teardown hooks, cleanup scripts.

**Port slot**:
A small integer `k >= 1` a **Working copy** may claim with `mws ports claim` (or `mws clone --ports`), giving it port `base + k * stride` for every port named under `[ports]` in the **mws config**. A copy with no slot is on the **default ports** (slot 0, the `base` values), which is a legitimate state and the one every copy starts in. Slots are never shared by live copies; a **Worktree** shares its copy's slot.
_Avoid_: port block, offset, registry entry.

**Port lease**:
The record of a **Working copy**'s **Port slot**: an **mws marker** at `<copy>/.mws-ports.env`, a generated dotenv file exporting the slot, every port, the builtins (`MWS_SLOT`, `MWS_COPY`, `MWS_COPY_SLUG`, `MWS_META`) and the derived `[vars]`. The lease is the only record; `mws ports ls` finds slots by reading live copies' leases. `mws ports release` and `mws rm` remove it.
_Avoid_: registry, ports file, allocation.

**Render**:
Producing a per-copy file from a staged source by substituting `${VAR}` for every variable the copy's **Port lease** exports (slot 0 values when it has none) and passing every other byte through. Env materialisation on `mws clone`, `mws include`, `mws env sync`, `mws restore`, `mws ports claim|release` is a render, and so is writing a per-copy harness file (such as `.mcp.json`) from a `.render` source under the **Harness dir**, mapped by `[[renders]]` in the **mws config**. A render is a pure function of (source, slot); it never reads the previous output.
_Avoid_: rewrite, sed, remap, substitute (as a noun), template (reserved for Go `text/template`, which the **Skeleton** uses once at `mws init`).

**mws marker**:
A dot-prefixed file named `.mws-*` that mws writes at a **Working copy** or **Worktree** root and owns outright: `.mws-worktree.toml` and the **Port lease** `.mws-ports.env`. Never hand-edited, never promoted, carried into a worktree as per-copy state. Together with the **mws config** these are the only state mws keeps.
_Avoid_: state file, metadata file, dotfile (too broad).

## Relationships

- A **Meta workspace** is a git repository at its root, containing the **Harness dir** and **mws config** as tracked content, and zero or more **Working copies** as untracked children.
- A **Working copy** symlinks every top-level entry of its parent meta's **Harness dir**. New entries in the harness are picked up by subsequent `mws clone` runs (and `mws relink` for existing copies).
- A **Working copy** contains zero or more **Native repos**, each an independent git clone.
- An **Optional repo** is registered in the **mws config** but cloned only into the **Working copies** that ask for it (via the `mws clone` prompt/`--with` or `mws include`), unlike a default **Native repo** which lands in every copy.
- A **Working copy** has zero or more **Worktrees**. A **Worktree** belongs to exactly one copy, moves with it on `mws rm` / `mws restore`, is never listed as a working copy (only counted), and shares that copy's ports and stack by copy.
- **Peer working copies** share one **Harness dir** but each has its own **Native repo** clones.
- **Peer seeding** takes objects only. A new **Native repo** never receives a peer's branches, stashes or unpushed commits, and removing a peer afterwards does not affect it.
- The **mws config** is reachable from any **Working copy** by walking up to the **Meta workspace** root.
- **Env staging** is owned by the **Meta workspace** and copied into a **Working copy**'s **Native repos** on `mws clone` per the mappings in the **mws config**. Env files in a working copy are independent of staging after the copy -- edits do not flow back.
- **Setup commands** are owned per **Native repo** in the **mws config** and executed by `mws clone` against the new **Working copy** after clone and env-copy complete. They are the last step of clone; intra-repo commands are sequential and stop at the first failure, but a failure in one repo does not block other repos.

## Example dialogue

> **User:** "Can I run a refactor in `my-project/main/` while a bug fix is happening in `my-project/bug-fix/`?"
> **Me:** "Yes -- they're peer working copies inside the same meta workspace. The native repos (`frontend`, `backend`) are independent clones in each copy, so the agents don't conflict on git ops."
> **User:** "What about experiments in `.workspace/lab/`?"
> **Me:** "Those write through the symlink into the harness dir, so both copies see the same files. Last-write-wins on simultaneous edits, but in practice peers work on different scopes."
> **User:** "And `cd my-project/main && git status`?"
> **Me:** "Working copies aren't git repos at the top level. `cd my-project && git status` shows the meta's git state. The native repos still respond to `git status` from inside `my-project/main/frontend/`."
> **User:** "What if I create `RUNBOOK.md` directly in `my-project/main/`?"
> **Me:** "It lives only in that working copy until you `mws promote RUNBOOK.md`, which moves it into the harness dir and replaces it with a symlink. After promotion it's visible to every peer."

## Flagged ambiguities

- "meta repo" was used loosely early in the design conversation; resolved as **Meta workspace**. The meta workspace *is* a git repo at its root, but the term **Meta workspace** captures the broader role (container for harness, config, and working copies) and avoids confusion with this CLI's own source repository.
- "clone" is overloaded: a git operation vs. a working copy as a unit. Resolved: we say **Working copy** for the directory and reserve "clone" for git operations (or the `mws clone` subcommand, which creates a working copy via git clone operations).
- "template" was used early for both the GitHub-template-repo distribution model and the embedded **Skeleton**. Resolved: we use **Skeleton** for the embedded content; "template" only appears in references to Go's `text/template` or external GitHub template repos.
- "meta dir" was used loosely for both the **Meta workspace** as a whole and `.mws/`. Resolved: the workspace is the **Meta workspace**; the inner `.mws/` is the **Harness dir**.
- The path `.mws/` shares a name with the `mws` CLI. Resolved by separating the concept (**Harness dir**) from the path; the CLI's own state lives in the **mws config** file at the meta root and in **mws markers** at copy and worktree roots, never in `.mws/`.
- "sync" was used for three different things: pushing env files into a copy, claiming a port slot (a sed-based `sync-ports` script), and promoting. Resolved: `mws env sync` is the only command that carries the word, and it means "re-render from staging"; a slot is **claimed** and **released**; a file is **promoted**.
- "meta" as a `--prefer` value for the harness side of a diverged file. Resolved: `--prefer copy|harness|skip`, matching **Working copy** and **Harness dir**.
