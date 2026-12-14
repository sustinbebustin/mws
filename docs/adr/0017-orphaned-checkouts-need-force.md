# An orphaned checkout is reported, and removed only with `--force`

A **Worktree** holds one `git worktree` of every **Native repo** its **Working copy** held when it was created, whether or not the **mws config** lists that repo ([ADR-0011](./0011-worktrees-are-children-of-a-working-copy.md)). When such a repo later leaves the copy, its checkout in the worktree stays behind as an **Orphaned checkout**: a folder with a `.git` entry that no native repo of the copy registers as a worktree. mws decides this by asking the copy's repo of the same folder name for its `git worktree list`; a folder that list does not hold is orphaned, as is one whose repo is gone.

- `mws wt ls` lists it as `folder:(orphaned)` (`orphaned: true` under `--json`) and reads the other repos as usual.
- `mws wt rm` refuses the worktree (exit 3), naming the orphaned checkouts. With `--force` it deletes them with the worktree, lists them under `orphaned`, and removes the other repos' worktrees and settles their branches as usual.
- `mws wt prune` and the hook adapters, which never force, keep the worktree and say why.
- `mws wt new` on the existing worktree reuses it and warns; the orphaned checkout is left out of the reported repos.
- `mws rm` and `mws restore` of the copy carry it along as plain files.

## Why

Every reader of a worktree ran git in each folder with a `.git` entry and stopped at the first failure. Once a repo had left the copy, `ls`, `rm`, `rm --force`, `prune`, the idempotent `new` and `mws rm <copy>` all failed on git's `not a git repository`, and no mws command could remove the worktree.

Deleting the repo is nothing mws can prevent: it is a plain directory in the copy, and a repo the config lists can be deleted by hand as easily as one it does not.

## Considered options

- **Remove an orphaned checkout without `--force`.** Rejected. Removal never loses work ([ADR-0011](./0011-worktrees-are-children-of-a-working-copy.md)), and here mws cannot tell: git reports nothing about the checkout, so its files may be the only copy of edits made there, and of the repo's code if it was never pushed. `--force` is already how a caller accepts that loss, and the refusal names it.
- **Leave repos the config does not list out of `wt new`.** Rejected. A worktree is useful because it mirrors the copy, including repos cloned by hand and optional repos, and a listed repo deleted by hand strands a worktree the same way.
- **Detect it from git's `not a git repository` error, or by following the checkout's gitfile.** Rejected. A repo deleted and cloned again names its first worktree as the old clone did, so the stale gitfile resolves into the new clone: git then answers for another worktree's branch and index, and `git worktree remove` fails halfway through the removal. Only the repo's own worktree list says whether the checkout is its.
- **Settle `<prefix><name>` in a repo that was cloned again.** Rejected. That clone never made the branch; one of that name there belongs to something else.

## Consequences

- A full clone made by hand inside a worktree is no worktree of the copy's repo either, so it is reported and handled as an orphaned checkout.
- A forced removal still runs the `[[worktrees.remove]]` commands first ([ADR-0016](./0016-remove-commands-before-the-in-use-check.md)).
- After a working copy moved, mws repairs a checkout only against a repo that exists in the copy. One whose repo is gone is skipped; one whose repo was cloned again still fails the repair with git's error, since both sides hold stale paths until the repair and the worktree list cannot answer.
