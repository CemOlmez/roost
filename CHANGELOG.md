# Changelog

All notable user-visible changes. Format: [Keep a Changelog](https://keepachangelog.com), versions: [SemVer](https://semver.org).

## [Unreleased]

## [0.3.1] - 2026-12-09

### Fixed
- Relay: folders already on the waker no longer count against its free space, so more can be added later (`roost init --relay --sync <all the folders>`). Choosing too many asks again instead of failing, and the message names the limit.
- Folder sizes no longer include `.stversions/` (old versions stay on each machine and are never sent).

## [0.3.0] - 2026-12-09

### Added
- **The waker can be a sync relay:** `roost init --relay` on the Pi makes it keep a copy of the box's synced folders (all by default; it shows the sizes against its free space and refuses above 90%). The laptop then also syncs with the Pi (`roost init` there again), so changes pass through the Pi when the laptop and box aren't on together. `roost done` says "Safe to close" once the Pi has everything, and auto-wake doesn't wake the box for changes the Pi holds. `roost sync status` on the box or Pi lists each folder with how much of it is there. New steps `relay-folders` (waker) and `sync-relay` (laptop); new flags `roost sync id --shared`, `roost sync join --add`.

### Changed
- Sharing a folder with another device now adds that device to the folder instead of replacing the folder's settings (needed for a third device). Update the box before setting up a relay: an older box refuses `sync join --add`.

### Fixed
- The laptop said the box was offline when Tailscale reached it through a relay instead of directly (`tailscale ping` exits 1 then); relayed answers now count.
- Windows checks failed when run over SSH (the laptop's `box-healthy`, `roost test`), because Tailscale SSH sessions don't get the Windows folders on PATH; roost now falls back to PowerShell's full path.

## [0.2.0] - 2026-12-01

### Added
- The laptop can be set up before the box: the folder choice is saved, and sync starts on the next `roost init` once the box is reachable. README rewritten as a guide: how it works, the tools and why, setup order, every day.
- **Work in project folders from the phone:** Remote Control on the box now starts in a **navigator** folder (`~/.local/share/roost/navigator`, with instructions) instead of your home folder. Ask it to "open JokerSoftWorkSpace" or to "continue my last chat in X", and it runs **`roost open`**, which starts Claude *inside* that folder (its `CLAUDE.md` and chats apply) with Remote Control, in a hidden tmux window. `--continue`, `--list` (from Claude's own session index) and `--resume <id>`. Claude's first-run "trust this folder?" is answered only with `--trust`, after you agree. New step `rc-navigator`.
- **Auto-wake for sync:** with a waker, the laptop asks it to wake the box when your changes are waiting and the box is asleep (a user timer checks every minute; at most one wake per 10 minutes). New step `sync-autowake`; `roost init --waker <name>|none`.
- **`roost done`:** before closing the laptop, it rescans, wakes the box if needed, waits until everything is on it, and says "Safe to close". Otherwise it says what's still only on the laptop.
- **Better folder choice for sync:** home folders listed with sizes; tool folders (`go`, `Android`, …) marked; loose files in home flagged; big subfolders can be left out (`sync_skip`, written into `.stignore` on both machines).
- **Your own coordination server:** `roost init --login-server https://…` (Headscale). It's checked against Tailscale's `ControlURL`, and Roost never logs a machine out by itself.
- **Two-way laptop ↔ box sync** (Syncthing over Tailscale). `roost init` on the laptop asks which folders to sync, plus optionally Claude chat history. It shows the first merge with sizes on both machines and starts after you confirm. Lossless by design: folders start paused with versioning on, every conflict copy is kept, and replaced or deleted files stay in `.stversions/` for 30 days. New steps: `syncthing-running`, `syncthing-private` (tailnet only, no relays or discovery), `sync-folders`, `sync-healthy` (also lists conflict copies). New commands: `roost sync status|pause|resume|off` and `roost init --sync`. Syncthing joins the base packages.
- `install.ps1`, a Windows starting point (`irm …/install.ps1 | iex` in PowerShell, no admin): checks the Windows build, CPU virtualization and Ethernet; installs WSL (one UAC prompt, resumes after the restart) and Ubuntu when missing; lets you pick which WSL distro roost uses; then installs roost inside it and runs `roost init`, restarting WSL itself when a step asks for it. `ROOST_DRY_RUN=1` explains without changing anything.

- `roost init` no longer stops at steps only you can do. It shows direct links (app downloads, account sign-up), waits for you to press Enter, checks again and carries on. Type `s` to skip. For the BIOS step it asks "Done this already?".
- The Claude login is now a step roost runs for you (`claude auth login`), and the check uses `claude auth status`, which also catches an API-key login. Remote Control needs a subscription.

- Setup is now tested, not only configured: a new box step, `remote-control-connected`, checks that Remote Control is really connected. It also catches its first-run **"Trust this folder?"** question, which would otherwise leave the service waiting forever, and answers it once you agree. New laptop steps, `box-reachable` and `box-healthy`, ping the box, log in over SSH and run the box's own `doctor`.
- `roost test reboot` and `roost test power-cut` (on the laptop): take the box down and watch it come back by itself, stage by stage, with timings and a likely cause when a stage fails. A passed power-cut test confirms the BIOS step.
- Manual steps now also show why their check failed.

- **Waker role** for a Raspberry Pi (or any always-on Linux device) at home: `roost init` → waker installs `wakeonlan` and fetches the box's wired network card from the box. `roost wake` turns the box on (on the waker, or from the laptop through it; from the phone with Termius → `pi`). `roost sleep [--off]` puts it to sleep or shuts it down. `roost test wake` / `wake-from-off` prove it end to end. `roost status --json` on a box reports `wake_mac`.

### Changed
- `roost init` exits with code **3** when it stopped because WSL must be restarted (was 1), so scripts can restart and re-run it.

## [0.1.0] - 2026-11-13

### Added
- `roost init`: interactive setup of a **box** (always-on dev machine) or **client** (laptop), safe to re-run.
- `roost doctor` (`--json`): read-only health check, exits 1 when something needs attention.
- `roost status` (`--json`), `roost attach`, `roost rc attach|logs|start|stop|restart`, `roost confirm bios`.
- Setup steps: WSL systemd, base packages, Tailscale (SSH, hostname, operator), Claude Code install + login check, systemd linger, Claude Remote Control as a user service in tmux, Windows `.wslconfig` idle timeout, Windows keep-alive task + power + wake-on-LAN (one UAC prompt), auto-login and BIOS guidance, phone check.
- `install.sh`: downloads the release for linux amd64/arm64/armv7 over HTTPS and verifies its checksum.

### Security
- The elevated Windows setup script is passed to PowerShell in memory (`-EncodedCommand`); nothing is written to `%TEMP%`.
- Remote Control runs in its own tmux server, isolated from your terminals.
- Root-owned files are staged in exclusively created temp files and installed as root:root.
- Paths written into the systemd unit are validated; Tailscale no longer grants `--operator`.
- Releases: actions pinned to commit SHAs, credentials not persisted, build-provenance attestations.
