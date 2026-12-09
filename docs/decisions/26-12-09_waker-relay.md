# The waker can keep a copy and pass changes through (sync relay)

**Date:** 2026-12-09 · **Status:** accepted · **Extends:** `26-11-29_two-way-sync-never-lose.md`

## Context

Two-way sync needs the laptop and the box online at the same time. In practice they often aren't: the author closes the laptop, the box is off, and he continues from the phone (which works on the box). Auto-wake covers a sleeping box, but not one that's off, has no power, or is shutting down for a Windows update. The Pi waker is always on, sits on the home LAN, and its 128 GB SD card has ~110 GB free.

## Decision

- **Opt-in:** `roost init --relay` on the waker (`relay = true` in its config). A waker without it is unchanged, with no Syncthing and no disk use.
- **The waker becomes a third Syncthing device** with the same safety settings as the others: paused first, staggered 30-day versioning, every conflict kept, tailnet-only, no relays or discovery. Syncthing is a mesh, so no new protocol is needed. Whatever any device has, it passes on to the others when they meet.
- **All the box's folders by default.** `relay-folders` asks the box which folders it syncs (`roost sync id --shared`, with sizes), shows them against free space, and refuses if they don't fit in 90% of it. Fewer folders can be picked.
- **Additive pairing.** `Share` used to `PUT` whole folders, which would have dropped existing devices. It now `PATCH`es the device list of an existing folder (union) and leaves its paused state and settings alone. `roost sync join --add` exists so an older box (pre-0.3) refuses instead of silently doing the old thing.
- **The laptop pairs with the waker itself** (`sync-relay`), only for the folders both carry. A waker that keeps no copy, or runs an older roost, is detected and skipped.
- **`roost done` and auto-wake count the waker.** When the waker has every change, the laptop is safe to close and the box isn't woken.
- **The box is found by name** (the device named after `box`), no longer as "the first other device", now that there are three.

## Consequences

- The first fill is the whole synced data (~96 GB for the author) over the LAN to an SD card; that takes hours. Progress: `roost sync status` on the waker.
- A full SD card is the main new risk. The 90% guard covers setup; growth afterwards is not watched yet (backlog).
- `roost sync off` on the waker removes the folders from Syncthing and keeps the files, as everywhere.

## Verified

`go test -tags live -run TestLiveRelayPassesChangesThrough`: three real Syncthing 1.27 instances, paired with roost's own code in the order init uses. A file made on the laptop while the box was paused reached the pi. With the laptop then paused and the box back, the file reached the box, from the pi.
