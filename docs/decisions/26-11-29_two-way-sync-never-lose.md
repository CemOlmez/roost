# Two-way sync that never loses a file (replaces the "one primary" lease)

**Date:** 2026-11-29 · **Status:** accepted · **Supersedes:** the "one primary / `roost here` lease" model in `docs/DESIGN.md` § Concepts

## Context

The design assumed one *primary* machine at a time and a `roost here` command to move a lease. The author's real workflow breaks that. He works on the laptop on the go (often with the box off), works on the box from the phone, and expects both to be the same whenever they're both online, with no ceremony. His hard requirement: **nothing may ever be lost**, for example by treating one side as "the real copy" and overwriting the other.

## Decision

- **Two-way, always-on sync with Syncthing** (`sendreceive` on both sides), directly over the tailnet: listening only on the Tailscale IP, with discovery, relays and NAT off.
- **Never lose data, by construction:**
  1. A folder is added **paused** on both sides. Versioning is configured *before* it ever runs.
  2. **Staggered versioning, 30 days**: anything sync replaces or deletes is kept in `.stversions/`.
  3. **`maxConflicts = -1`**: every conflict copy is kept, never pruned.
  4. The first sync is a **merge**, explained with sizes on both sides, and starts only after the user agrees. Never under `--yes` alone; it needs an explicit `--sync`.
  5. `.stignore` is written only if the folder has none, so a user's own rules are never overwritten.
  6. `roost sync off` removes folders from Syncthing and **never touches files**.
- **Never synced:** hidden folders (keys, logins, app state), except Claude's chat history `~/.claude/projects` (opt-in). Also rebuildable folders: `node_modules`, `.next`, `.venv`, `__pycache__` and similar. `build/`, `dist/` and `target/` *are* synced, because they sometimes hold real source.
- **Configured through Syncthing's REST API**, not `syncthing cli`: in 1.27 the CLI panics on list values (device addresses).

## Verified

On real Syncthing 1.27 instances (scratch homes, `go test -tags live`, roost's own `Share`/`SetPaused`):
- files only on one side end up on both;
- the same file edited on both sides keeps both versions, the newer as the file and the other as `name.sync-conflict-…`;
- `node_modules` isn't transferred;
- a deletion lands in the other side's `.stversions/`;
- changes made while the peer is off are reported as waiting, and sync within about 5 s of it returning.

## Alternatives

- **Primary lease (`roost here`):** no conflicts by design, but it forbids working on the laptop while the box is off and expects people to remember a command. Rejected by the author.
- **Send-only / receive-only pairs:** a one-way mirror can't support working on both.
- **git-only sync (auto-commit/push):** misses untracked files and Claude history, and conflicts become merge commits on every save.

## Consequences

- Editing the *same file* on both machines while they're apart produces a conflict copy to resolve. `sync-healthy` lists them so they're never silent.
- Running git commands in the *same repo on both machines at once* can confuse git. Documented; sequential use is fine.
- The laptop syncs while its Ubuntu (WSL) is running. When it's closed, its changes wait.
- Same username/home path on every machine stays a rule (paths in Claude history).
