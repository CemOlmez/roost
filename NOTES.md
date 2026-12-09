# NOTES — Roost

Running journal. Newest first. One dated entry per meaningful session: what shipped,
decisions and why, deviations from plan, real-hardware test logs. `STATE.md` says what is
true; this says how it got that way.

---

## 2026-12-09 — The Pi as a sync relay

**Why:** the author closed the laptop, the PC was off, and he continued from the phone on the PC (booted remotely through the Pi). The laptop's changes had never reached the PC: two-way sync needs both on at once. The Pi is always on. Decision: `docs/decisions/26-12-09_waker-relay.md` (opt-in `--relay`, all folders by default, additive pairing).

- **`Share` was destructive for a third device:** it `PUT` the whole folder with only the new peer, which would have dropped the laptop from the box's folders. It now `PATCH`es the device list (union) for existing folders. `sync join --add` makes an old box refuse.
- **"The box" was "the first other device"** in `GetSyncState`; with a Pi that could be the Pi. Now the device named after `box`, falling back to the old rule.
- New `step.Step.When`: role alone wasn't enough (a waker gets Syncthing, linger and packages only with `relay`).
- **Verified live:** three real Syncthing 1.27 instances in scratch homes (`TestLiveRelayPassesChangesThrough`, 88 s): laptop → pi while the box is paused, then pi → box while the laptop is paused. PASS.
- Sizes for the author: ~96 GiB synced (projects 48, JokerSoftWorkSpace 37, archives 9, chats 5, …) against ~110 GB free on the Pi's SD card, which fits the 90% guard with little room. A USB SSD later is the better home (backlog).

## 2026-12-06 — First real setup: PC as devbox, laptop as client

PC side (log: claude.ai artifact XV6fDERK4deTtCmEQtxmTX): `install.ps1` → Ubuntu 26.04, `roost init` as box → 17/17 checks; Remote Control from the phone works. Five bugs found there (backlog item [box · 26-12-06]).

Laptop side, found live:
- **`box-reachable` said "offline" while devbox answered.** The laptop reached devbox only through a DERP relay (Nuremberg, ~120 ms). `tailscale ping --c 1` then prints the pong but exits 1 with "direct connection not established". Fixed with `--until-direct=false`.
- **Tailscale SSH "check" mode.** The default tailnet policy asks for a browser re-login before SSH; with BatchMode the ssh just hangs. The author switched the rule to `accept` in the admin console. Backlog item [ssh · 26-12-06] for detecting it.
- **Windows checks over SSH:** answered the open MVP question. Interop works over Tailscale SSH, but PATH lacks the Windows folders, so `powershell.exe` wasn't found and three Windows steps (incl. autologon) falsely failed. Fixed: `host.PowerShell` falls back to `/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe`. Verified: the fixed build's doctor over SSH on devbox → "All set. 17 checks passed."
- **Relay at home:** both machines sit on one LAN, but devbox's WSL used NAT (172.28.x), so Tailscale went through DERP (~120 ms, pings timing out). The author added `networkingMode=mirrored` to the PC's `.wslconfig` and restarted WSL. After that: direct `192.168.1.110:41641`, 2 ms. Roost should set this itself (backlog [net · 26-12-06]).
- **Folder choice:** the first answer was the leave-out list typed at the wrong prompt; the second came through garbled (stray Escape, `download`, four folders lost). Fixed by hand in `config.toml`. ffbe wasn't offered for skipping because `homeSizes` under-reported `projects` (32.9 GB vs 51 GB), so it syncs too. Chosen: JokerSoftWorkSpace (minus `archive`), archives, documents, downloads, nermoWorkSpace, projects, scripts, tools, `.claude/projects`.
- **First sync started** at ~11 MB/s over the LAN (laptop on Wi-Fi). Init then said "in sync, no conflicts" while `roost sync status` showed 153,239 files to send: a false pass (backlog).
- `remote-control-connected` is verified on the real box (Claude Code 2.1.337): "Connected · navigator · devbox", and a phone session answered from the PC. Its backlog item is closed.

## 2026-12-01 — Navigator + `roost open`: sessions live in the project folder

**Why:** the author works by `cd`-ing into a project (e.g. JokerSoftWorkSpace) and running `claude` there, so the project's CLAUDE.md applies and `/resume` shows that folder's chats. Remote Control on the box started every phone session in `$HOME`. His idea: the home session *navigates*. He tells it which folder, and it starts the real session there.

**Facts, verified live on the laptop (Claude Code 2.1.333; isolated tmux, scratch folder, probe named roost-probe, killed after):**
- `claude --remote-control [name]` starts an interactive session with Remote Control on, and combines with `--continue` / `--resume <id>`.
- A never-opened folder shows "Accessing workspace … ❯ No, exit / Yes, I trust this folder". **The default is "No, exit"**, so accepting means Down then Enter.
- Once connected, the screen shows `/remote-control is active`.
- `~/.claude/projects/<path with non-alphanumerics → ->/` holds `<id>.jsonl` plus `sessions-index.json` (`sessionId`, `summary`, `firstPrompt`, `isSidechain`). Some logs contain no user message at all; those are skipped.

**Archive compression (author's laptop, same day):** `tar | pigz -6` (22 cores) on `JokerSoftWorkSpace/archive`: 36 GB → **8.52 GB** in 432 s. `pigz -t` OK. The file list matches the originals exactly: 539,578 files + 59 symlinks, 0 differences. The original is untouched; the copy is in `~/archives/` (not synced unless chosen). Inputs for the vault design.

**Shipped:** `rc-navigator` (embedded CLAUDE.md; Remote Control's default dir moves from `$HOME` to `~/.local/share/roost/navigator`, which also resolves the old "don't start sessions in $HOME next to ~/.ssh" backlog item). `roost open` runs `tmux -L roost-rc new-window -d … claude --remote-control <name> [--continue|--resume]`, then polls the pane. On the trust screen *without* `--trust` it kills the window and exits 1 with a message; the navigator then asks the user. Listing uses the index first, the log second. Live: `--list` on `~/projects` shows real chats, newest first.

---

## 2026-12-01 — Auto-wake, `roost done`, folder choice, own server

**Why:** the author pointed out the real gap. He works on the laptop with the PC asleep, closes the laptop, then wakes the PC from the phone, and the PC would have the *old* copy, because sync needs both machines on at once. He suggested the Pi as a relay holding only changes. Rejected: holding just the changes means writing our own sync engine (deletes, renames, concurrent edits), which is where data gets lost. Chosen instead: the Pi *wakes the PC*, so changes go straight laptop → PC. The full-copy-on-Pi option stays possible later.

**Shipped:**
- `sync-autowake`: a laptop user timer → `roost sync nudge` once a minute. If a sync folder has items waiting and the box isn't connected, it asks the waker (SSH, `roost wake --no-wait`), rate-limited by `~/.config/roost/last-autowake` (10 min). The waker is chosen once (`pi` suggested when it's on the tailnet) or `none`.
- `roost done`: `POST /rest/db/scan` per folder, then if not connected wake through the waker, then wait (5 min) until connected and nothing is waiting. Exit 1 with the count if the work is still only on the laptop.
- Folder choice: one `du -b -d 2` pass (excluding rebuildable folders). **Live on the author's laptop: 26 s for ~75 GB.** Found big subfolders: `JokerSoftWorkSpace/archive` 30.8 GB and `projects/game-ref/ffbe` 27.1 GB. The chosen skips go into `sync_skip` and become anchored lines in `.stignore` on both machines.
- `login_server` (Headscale): `up --login-server=…` when down. If up on another server, the check explains how to log out, but **never logs out automatically**, because over SSH that would cut the session.
- Direction recorded: `docs/decisions/26-12-01_network-independence-later.md` (Tailscale now, own server option, a Roost network/app only as a later deliberate project).

**Deferred to backlog (with notes):** `roost tools`, shared settings, the vault (archive ≈ 36 GB → ~8–10 GB compressed; JSON measured at 10×), Linux-PC power parts, phone control panel.

---

## 2026-11-29 — Waker role (Raspberry Pi) + wake/sleep

**Why:** the author is setting up a Pi to turn the PC on and off from the phone.

**Shipped:**
- Role `waker` (config `box` + `box_mac`). Steps: Tailscale (now `everyone`), `wakeonlan-installed`, `box-reachable`, `box-mac-known` (SSH → box `roost status --json` → `wake_mac`).
- Box: `WakeMAC` reads the **Windows** Ethernet adapter via PowerShell (`NdisPhysicalMedium` 14; WSL's eth0 mirrors Wi-Fi in mirrored mode), or `ip -j link` on plain Linux.
- `roost wake` (waker: `wakeonlan <mac>`; client: SSH to the waker with `--no-wait`, then the client watches the box come online itself), `roost sleep [--off]` (rundll32 SetSuspendState, detached so SSH returns; `shutdown.exe /s`), `roost test wake | wake-from-off` (the recovery-test watcher gains `revive`).

**Decisions:**
- **The waker runs roost too**, rather than a hand-written script. Same install, same doctor, and the laptop/phone only need SSH to it.
- **Phone path = Termius → `pi` → `roost wake`.** Remote Control on the waker is a backlog idea.
- **MAC is fetched, never typed.** Validated with a strict regex, and passed to `wakeonlan` as an argument.

**Verified:** unit tests (wake on waker, through waker, timeout hint, sleep confirm, full `test wake-from-off` cycle, status JSON). Live `WakeMAC` on the laptop correctly reports "no wired card" (Wi-Fi only).

---

## 2026-11-29 — Two-way sync, laptop ↔ box

**Why:** the author works on the laptop on the go (box possibly off), and on the box from the phone. He wants both to match whenever both are up, and **nothing ever lost**. Decision record: `docs/decisions/26-11-29_two-way-sync-never-lose.md`. It supersedes the "one primary" lease; `roost here` is dropped.

**Shipped:** `internal/syncthing` (REST client), `Host.HTTP`, the steps `syncthing-running`, `syncthing-private`, `sync-folders` and `sync-healthy`, the commands `roost sync …` and `init --sync`. The laptop drives pairing: it asks the box over SSH (`roost sync id`, `roost sync join`, `roost sync resume`), so both sides use the same code.

**Findings on the way:**
- `syncthing cli config devices add --addresses …` **panics** in 1.27 (recli, slice values). So: REST API.
- Ubuntu's 1.27 package keeps config in `~/.local/state/syncthing`. A first `serve` would create a sample `~/Sync` folder, so we use `syncthing generate --no-default-folder` before enabling the unit.
- Two instances dialing each other at the same moment race ("already connected"). It resolves itself within about a minute.
- MagicDNS works inside WSL (resolv.conf → 100.100.100.100), but Syncthing addresses use the peer's Tailscale IP anyway.
- `.stignore` is per device, never synced, so roost writes it on both sides.

**Verified with real Syncthing (scratch homes, nothing of the author's touched):**
- Manual run: merge (only-A, only-B, identical, edited on both → newer + `sync-conflict` copy); `node_modules` ignored; a delete on A lands in B's `.stversions`; B off → A reports 2 waiting → B back → synced in about 5 s.
- `go test -tags live -run TestLiveSyncMergeNeverLoses` (roost's own `Share`/`SetPaused` against two instances): PASS.

---

## 2026-11-29 — Setup is tested, not just configured

**Why:** the author asked that every setup item be automatic and then *proven*: pings, logins, the PC actually coming back on.

**Finding (resolves the old MVP question "does Remote Control run headless?"):** it doesn't, as-is. On the first run in a folder, `claude remote-control` asks `Trust <dir>? [y/N]` and waits, so under systemd it would have sat there forever and never connected. Seen live on the laptop: a probe in a separate tmux socket and a scratch folder, named `roost-probe`, about 20 s, then killed. Once answered, the screen shows `✔ Connected` and `…claude.ai/code?environment=…`.

**Shipped:**
- `remote-control-connected` (box): reads the tmux pane. Its Fix waits up to 45 s and answers the trust question with `send-keys y Enter`, **only after asking the user**, because it grants sessions read/write/exec there.
- `box-reachable`, `box-healthy` (client): `tailscale ping`, then `ssh -o BatchMode=yes … roost doctor --json` on the box. BatchMode means a check fails instead of hanging on a prompt.
- `roost test reboot | power-cut` (client): healthy first, then take it down (remote `shutdown.exe /r` via interop, or the user pulls the plug), then watch offline → online (15 min) → remote doctor healthy (10 min), with timings and a likely cause per failed stage. A power-cut pass runs `roost confirm bios` on the box, so the BIOS step is proven rather than taken on trust.
- Fake host: `OnSeq` for changing results. App `Now`/`Sleep` for a fake clock.

**Decisions:**
- **Live checks are ordinary steps** at the end of the checklist, not a separate command. `init` then ends with proof, and the wait loop (previous entry) covers "switch the box on, press Enter".
- **Disruptive tests are explicit commands**, never part of init/doctor. The reboot test defaults to No.
- **Wake from the phone stays blocked on the waker choice** (smart plug vs Pi). With a smart plug, `test power-cut` already proves it.

**Live run on the laptop:** `doctor` shows `box-reachable` and `box-healthy` as needing action, with reasons (no devbox yet). It takes about 12 s, mostly the SSH timeout.

---

## 2026-11-29 — init waits for you instead of stopping

**Why:** the author asked that account and login steps work like a guided flow. Roost gives the link (including where to sign up), you do it, come back, press a key, Roost checks and moves on. Before, init printed instructions and you had to re-run it.

**Shipped:**
- Engine: in `init`, a manual step prints its instructions, then loops on "Press Enter when done to check again, or type s to skip" until `Check` passes. Steps whose state can't be detected (BIOS) have `Step.MarkDone` instead of the old `Confirmable` flag; init asks "Done this already?" and records it. Never waits in `doctor`, with `--yes`, or on closed input (`ui.Prompt` returns ok=false, so there's no infinite loop).
- `claude-login` is now auto-fixed with `claude auth login --claudeai` and checked with `claude auth status --json` (`loggedIn` + `authMethod == "claude.ai"`). This catches API-key logins, which can't use Remote Control. It falls back to the credentials file for older Claude Code. Verified live on the laptop: `claude-login ok`.
- Links: Tailscale/Claude/Termius download pages, claude.ai/upgrade, and Tailscale's free signup via the login page.

**Not changed:** the BIOS still needs a reboot, so the user can't do it mid-run. It stays "do it later, then `roost confirm bios`" unless it's already done.

---

## 2026-11-29 — Windows starting point (`install.ps1`)

**Why:** the README's "Before you start" made users install WSL and Ubuntu by hand before roost could help. The author asked that roost itself say what's missing and install it.

**Shipped (on `main`, not yet released):**
- `install.ps1`, run via `irm … | iex` as the normal user. It checks the Windows build (≥19041), CPU virtualization (`HypervisorPresent` or `VirtualizationFirmwareEnabled`) and Ethernet (`NdisPhysicalMedium` 14; skipped on laptops, `PCSystemType` 2). It installs WSL with one fixed elevated command and resumes after the restart through an HKCU `RunOnce` entry. It installs Ubuntu if there's no distro, or lets you pick one if there are several, which covers the "make this WSL the main one" wish. It refuses root-default distros, then runs `install.sh` inside the distro and loops on exit code 3.
- `roost init` exits **3** when stopped for a restart (`cli.ExitRestart`).

**Decisions:**
- **Distros are read from the registry (`HKCU\…\Lxss`), not `wsl -l`.** The latter is UTF-16 and localized.
- **`wsl.exe --exec sh -c`, and no double quotes in the passed scripts.** `wsl -- …` goes through the login shell, which expands `$VARS` too early. PowerShell 5.1 passes embedded `"` to native programs unescaped. Verified live: `$HOME`, `$ID`, exit code 3 and a curl pipe all survive.
- **The script body is inside `& { }` and ends with `return`, never `exit`.** Under `iex`, `exit` would close the user's PowerShell window and leak variables into their session.
- **The installer is not elevated as a whole.** Only `wsl --install --no-distribution` runs as admin, keeping rule 7 (no elevated code from disk or with user inputs).
- **Root-default distros get instructions, not automation.** Creating a user means choosing a password; roost doesn't handle passwords.

**Verified:** dry run on the laptop (Windows 26300, Ubuntu): every check passes, and the caller's window survives. Quoting probe: `ubuntu debian`, `/home/cem`, `exit=3`, real v0.1.0 download into a temp dir with exit 0.

---

## 2026-11-13 — Pre-release audit: correctness, security, docs

Three independent reviews before going public. Fixed:

**Correctness**
- Remote Control shared tmux's default socket with the user's terminals. That could kill the service right after start, and `rc restart` could kill the user's `main` terminal (same cgroup). → dedicated socket `tmux -L roost-rc`.
- `Restart=on-failure` never fires (the tmux server exits 0 when Claude dies), and `is-active` could pass with Claude gone. → `Restart=always` + `tmux has-session` in Check; dropped the meaningless `After=network-online.target` in a user unit.
- Unit PATH missed nvm/npm installs; `CLAUDE_CONFIG_DIR` wasn't passed. → claude's own dir first in PATH; env passed through.
- `tailscale up --flags` refuses when the node has other non-default prefs. → `tailscale set`, then a bare `up` only if down.
- A duplicate tailnet name (`devbox-1`) passed the check. → compare the MagicDNS label.
- Keep-alive task opened a console window (closing it killed the keep-alive), and ran as the UAC admin, not the user. → hidden PowerShell window, explicit principal = invoking user.
- Invalid config → doctor said "All set. 0 checks passed." → `Load` validates; an empty report is unhealthy.
- `roost confirm phone` "worked" but nothing read it. → `Confirmable` flag.
- Mixed UTF-8/UTF-16 log from Windows PowerShell 5.1. → no log file at all (see below).

**Security**
- The elevated script sat in `%TEMP%` while UAC waited, so it was swappable. → passed in memory via `-EncodedCommand`, inputs bound as escaped PS literals, distro name validated. Verified live (`go test -tags live`): apostrophes survive, 7.5k chars encoded.
- SECURITY.md claimed tailnet-only access; Remote Control is a second path via the Claude account. → documented both paths, recommended SSH policy, kill switch.
- `--operator=$USER` let any user process (incl. a prompt-injected agent) reconfigure Tailscale. → removed; reads don't need it.
- `rc_dir`/paths flowed unescaped into the unit. → `config.SafePath` everywhere.
- Fixed-name staging file before `sudo install`. → `CreateTemp` + `install -T -o root -g root` + remove.
- Supply chain: actions pinned by SHA, `persist-credentials: false`, exact GoReleaser version, no `go mod tidy` hook at release, tests in a read-only job, build-provenance attestation.
- install.sh: HTTPS-only curl, BusyBox-compatible checksum, real TTY test, never writes a custom `ROOST_BIN_DIR` into shell rc files.

**Docs:** first-run expectations, WSL basics, PATH reopen note, VS Code caveat, same-username rule, complete "what changes" + undo, update/uninstall, DESIGN marked planned vs built.

**Deferred → backlog:** `box_user`, tailnet SSH-policy warning, `rc_dir` default.

---

## 2026-11-13 — v0.1.0: rewrite as a Go CLI, repo published

**Shipped:** Go rewrite of the Bash prototype: `cmd/roost`, `internal/{cli,step,steps,host,config,tailscale,ini,ui}`, 13 steps, unit tests on fakes, CI/security/release workflows, GoReleaser, checksum-verifying `install.sh`, docs, project structure (CLAUDE.md, folder READMEs, trackers).

**Decisions:**
- **Go single binary** over Bash/Python/C#. See `docs/decisions/26-11-13_go-single-binary.md`.
- **cobra, no viper.** Config is four keys in one TOML file; viper's layering isn't worth the dependency.
- **Steps as data (struct with Check/Fix/Manual funcs)**, not an interface per step: less boilerplate, the whole checklist reads top to bottom in `steps.All()`.
- **Tailscale SSH instead of OpenSSH server.** No sshd to harden or expose; auth is the tailnet identity. (An `--operator` grant was later removed in the audit.)
- **Remote Control runs as `claude remote-control` (server mode) inside tmux under a systemd user service.** tmux gives it a TTY and lets `roost rc attach` show the QR code; systemd restarts it and starts it on boot (linger).
- **WSL keep-alive = Windows scheduled task at logon running `wsl.exe -d <distro> --exec sleep infinity`**, plus `.wslconfig vmIdleTimeout=-1`. Unverified; see the test log below.
- **Windows checks read the registry and hex powercfg values only**, because the author's Windows display language isn't English.
- **BIOS can't be detected**, so the user runs `roost confirm bios`.

**Prototype lesson (Bash version, same day):** `roost doctor` on the laptop showed Claude sessions running directly in terminals, not tmux, so they die with the lid. That's the core problem roost exists for.

### Test log — laptop (HP, WSL Ubuntu 24.04), 2026-11-13

- doctor as client: 6/7 ✓. ✗ tailnet name is the old device name (want "laptop"), Tailscale SSH off. Expected; init fixes it.
- doctor as box: Windows checks parse correctly (hibernate on, no task, STANDBY_AC=0), motherboard detected via WMI.

### Test checklist — home PC (box), TODO

- [ ] `roost init` from a clean `curl | sh` install
- [ ] UAC prompt appears; `roost-windows.ps1` log shows OK lines
- [ ] after a Windows reboot (no window opened): `devbox` shows in the Claude app; `roost status` on the laptop shows it online
- [ ] does `claude remote-control` need an interactive first run (trust prompt) before the service works? If yes → make `roost rc attach` part of init
- [ ] pull power → PC boots itself (BIOS) → auto-login → box back online
- [ ] laptop: `roost attach` lands in the box's tmux; VS Code Remote-SSH to `devbox` works with Tailscale SSH
