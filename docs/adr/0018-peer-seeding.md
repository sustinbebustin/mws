# Native repo clones are seeded from peers

`mws clone` and `mws include` fill each new **Native repo** by **Peer seeding**. The clone names the same folder in every live **Peer working copy** as a source of objects, downloads from the remote only what none of them holds, then copies what it took into its own object store and drops the link. Refs, tags and the checked-out default branch come from the remote, as before.

The steps are separate git commands:

1. `git clone --no-checkout --reference-if-able <peer>/<folder> ... <url> <dst>`
2. `git repack -a -d` in the new repo
3. delete its `objects/info/alternates`
4. `git checkout`

When no peer holds the repo, the clone is a plain one from the remote. When any step fails, mws removes the partial repo, warns once, and clones from the remote alone.

The repos of one run are cloned concurrently, at most four at a time, and each reports when it is done.

This replaces the 2026-05-19 update of [ADR-0003](./0003-independent-native-repos.md), which cloned from the remote only. The invariant of that ADR stands: every working copy has its own independent `.git/` per native repo.

## Why

Cloning from the remote was most of the time `mws clone` took. On a meta workspace of two repos (16 MiB and 115 MiB of packed history), the clones took 23s from the remote and 2.2s seeded and concurrent.

ADR-0003's update removed `git clone --local` because the new repo inherited the donor's `.git/` state: its branches, and whatever stale or shallow history it had. Peer seeding inherits none of it. Objects are addressed by content, so one taken from a peer is the object the remote would have sent, and the refs that decide which objects matter come from the remote. Checked against a plain remote clone: the refs and the reachable objects were identical, a peer's unpushed branch and stash were absent, and the new repo passed `git fsck` after the peer was deleted.

## Considered options

- **One `git clone --reference --dissociate` command.** Rejected. git 2.43 fails at checkout with `unable to parse commit` when the peer has a commit-graph and already holds the remote's HEAD commit, which is the usual state of an up-to-date peer. Separate commands do not share the process state that goes stale.
- **Keep the link to the peer (no repack).** Rejected. It halves the time and saves the disk, but the new repo then breaks when the peer is removed and its trash is emptied.
- **An object cache owned by mws** (a bare mirror per repo, in the meta workspace or the user's cache directory). Rejected. It is state to create, refresh and clean up, where the **mws config** and **mws markers** are otherwise all mws keeps. Peers already hold the objects, and a stale peer costs only a larger download, so nothing needs refreshing first.
- **A blobless partial clone.** Rejected. Every repo would fetch blobs later, so blame, older branches and offline work reach for the network.
- **Seed from one chosen peer.** Rejected. It needs a rule for the best peer. git skips a peer it cannot use (shallow, or not a repository) and loses nothing by being offered several.
- **A flag to turn seeding off.** Rejected. The result is the repo a remote clone gives, and the fallback is automatic.

## Consequences

- The first copy of a meta workspace, and the first clone of a newly registered repo, download everything.
- Disk use is unchanged: each native repo holds a full copy of its objects.
- Trashed copies and **Worktrees** are not seeded from.
- Concurrent git progress would interleave, so when several repos are cloned git's own output is shown only for one that fails. A repo cloned alone still shows git's progress.
- Setup commands follow the same shape ([ADR-0006](./0006-post-clone-setup-commands.md), update of 2026-12-29): repos run side by side. On an idle machine that took the same workspace's setup from 8.8s to 4.9s; on a loaded one the gain varied from run to run.
- `mws clone` and `mws include` ask whether to run setup commands before they create anything, so a run needs no attention after its prompts.
