# Backlog — Roost

Undone work only. **Every item sits in exactly one tier**, and the tier is a judgement
about what the product *is*, not about effort or urgency.

| Tier | Test |
|---|---|
| **MVP** | Does v1's core loop break without it? *(install → init → close laptop → keep working from phone → box survives reboot)* |
| **Core** | Is it part of roost's identity: an always-reachable, never-lost dev box? |
| **Later** | Is it an improvement rather than a change of nature? |

**Item shape:** what · why · **trigger** · **pointer** · **ripple**.
**Capture is immediate.** **On completion:** NOTES entry → extract deferrals → delete the item.

---

## MVP — v1 is not done without these

- [ ] **[box · 26-11-13] Validate on a real Windows home PC.** Run the home-PC checklist in `NOTES.md`. **Trigger:** author at home with the PC. **Pointer:** `NOTES.md` § Test checklist. **Ripple:** every failure becomes a fix + test in `internal/steps/`.
- [ ] **[rc · 26-11-29] Verify `remote-control-connected` on the real box.** Detection reads the tmux screen (`claude.ai/code?environment=`, the `Trust …? [y/N]` question), learned from a run on the laptop with Claude Code 2.1.332. Screen text can change between releases. **Trigger:** first box setup. **Pointer:** `internal/steps/claude.go` `rcState`. **Ripple:** if it's brittle, ask Anthropic for a status command, or use `--debug-file`.

- [ ] **[install · 26-11-29] Run `install.ps1` on a PC without WSL.** The UAC prompt, the restart, RunOnce reopening the installer after logon, the Ubuntu first-run username prompt, and returning to the installer after `exit`. **Trigger:** first box setup (if the home PC already has WSL, use a fresh Windows VM or a friend's PC). **Pointer:** `install.ps1` § 2–3. **Ripple:** fixes in `install.ps1`; README Setup step 1.

- [ ] **[sync · 26-11-29] First real laptop ↔ PC sync.** 49 GB in `~/projects` plus the workspaces. Watch the merge prompt sizes (du time), first-sync duration (Syncthing hashes everything once), CPU on the laptop, conflicts, and how long `sync-healthy`'s conflict scan (`find`) takes on 49 GB. Then: work offline on the laptop, the PC comes on, it catches up. **Trigger:** box and laptop both on v0.2. **Pointer:** `internal/steps/sync.go` `startSync`. **Ripple:** maybe ignore defaults, maybe a progress view.

- [ ] **[wake · 26-11-29] First real Pi wake.** Things to learn: does `roost sleep` work over SSH (WSL interop in a Tailscale SSH session; same question as `box-healthy`)? Does the PC use S3 sleep or Modern Standby (S0ix, where WoL is often unreliable)? Does wake from shutdown need ErP off? Pi and PC on the same LAN segment? **Trigger:** Pi set up. **Pointer:** `internal/steps/waker.go`, `internal/cli/power.go`. **Ripple:** maybe use powercfg to detect Modern Standby and warn.

- [ ] **[ssh · 26-12-06] Tailscale SSH "check" mode blocks every laptop→box SSH.** Tailscale's default policy sets the SSH rule to `"action": "check"`. Seen on the first real run: `ssh cem@devbox` printed "Tailscale SSH requires an additional check. To authenticate, visit: https://login.tailscale.com/a/…" and hung under BatchMode. Pairing, `box-healthy`, `sleep` and `test` all hang the same way. **Trigger:** now (blocks sync setup). **Pointer:** `internal/steps/verify.go` `SSHBox` (detect the "additional check" text, fail fast, tell the user to set `"action": "accept"` at login.tailscale.com/admin/acls); README Setup. **Ripple:** a new `ssh-no-check` client step; also the waker's SSH.
- [ ] **[box · 26-12-06] Five bugs from the first PC setup.** (1) Tailscale hostname and `--ssh` not applied after the first browser login; (2) autologon fails for a Windows account with no password; (3) Remote Control trust prompt asked twice; (4) WSL stops when idle right after init, until `wsl --shutdown` + `RoostKeepAlive`. This happened again: devbox went offline minutes after setup. (5) `install.ps1` suggests the Windows username instead of the laptop's. **Trigger:** now. **Pointer:** PC setup log doc (claude.ai artifact XV6fDERK4deTtCmEQtxmTX); `internal/steps/network.go`, `claude.go`, `install.ps1`. **Ripple:** a test for each; README undo table for autologon.

## Core — the product's identity, not ship-blocking

- [ ] **[vault · 26-11-13] Encrypted off-site vault (restic) + `roost restore` / `leave --wipe`.** Covers the "everything is down, friend's laptop" scenario. **Trigger:** sync shipped. **Pointer:** `docs/DESIGN.md` § Scenario 3. **Ripple:** secrets handling, bucket setup docs.

## Later — refinements, ideas, and things that are not problems yet

- [ ] **[net · 26-12-01] Roost's own network + phone app (independence from Tailscale).** Direction set in `docs/decisions/26-12-01_network-independence-later.md`. **Trigger:** Headscale option shipped and Roost has users asking. **Pointer:** that decision. **Ripple:** new decision record (servers, keys, relays, app stores).
- [ ] **[ui · 26-12-01] Phone control panel** (wake, sleep, status, sync, conflicts) as a web app on the Pi over the tailnet; native later. Replaces "Termius → roost wake". **Trigger:** after the vault. **Pointer:** README roadmap (dashboard). **Ripple:** `roost serve` on the waker.
- [ ] **[linux-box · 26-12-01] Native Linux PC as a box: power parts.** Everything except power already works. Needed: stop desktop auto-suspend (GNOME/GDM `sleep-inactive-ac-type`, or logind; masking sleep targets would also block `roost sleep`), Wake-on-LAN via NetworkManager `802-3-ethernet.wake-on-lan magic`, the BIOS step on physical non-WSL boxes (`systemd-detect-virt` = none), and `sleep` / `test reboot` / `test wake` via `systemctl suspend|poweroff|reboot`. **Trigger:** a real Linux PC to test on (the author's PC is Windows). **Pointer:** `internal/steps/windows.go` BIOS (WSLOnly), `steps.SleepCommand`, `cli/test.go` rebootTest. **Ripple:** README roles table.
- [ ] **[sync · 26-12-01] Optional: the Pi keeps a full copy (third Syncthing device on a USB SSD).** Covers a box that can't be woken (power cut, Windows update). Auto-wake covers the normal case. **Trigger:** the author hits that case, or users ask. **Pointer:** `internal/steps/sync.go` `Share` (already device-generic). **Ripple:** waker role gains storage; README.
- [ ] **[sync · 26-12-01] Offer to move loose home files into a synced folder** (today the folder question only lists them with an `mv` hint). **Trigger:** user feedback. **Pointer:** `chooseSyncFolders`. **Ripple:** must never move silently.
- [ ] **[open · 26-12-01] Verify `roost open` on the real box.** Detection relies on screen text: "Yes, I trust this folder" (default highlighted "No, exit", so Down+Enter) and "/remote-control is active", learned live on the laptop with Claude Code 2.1.333. Also: does the navigator get a permission prompt before running `roost open` (Bash), and does the new session show in the app under the folder name? **Trigger:** first box setup. **Pointer:** `internal/steps/open.go` `OpenSession`. **Ripple:** navigator CLAUDE.md wording; maybe a `--settings` allowlist for `roost open`.
- [ ] **[open · 26-12-01] Sessions started by `roost open` live in the `roost-rc` tmux server,** so `roost rc restart` (or a service crash) ends them too. Chats are kept on disk and `--continue` picks them up. **Trigger:** if it bites. **Pointer:** `OpenSession`. **Ripple:** a separate tmux server for opened sessions.
- [ ] **[open · 26-12-01] `roost open` from the laptop** (over SSH to the box), and **pinned folders** that always have their own Remote Control environment (`roost rc add <folder>`), shown as places in the app. **Trigger:** user asks. **Pointer:** `internal/cli/open.go`. **Ripple:** systemd template unit per pinned folder.
- [ ] **[tools · 26-12-01] `roost tools`: install the same software on both machines.** Laptop manifest (apt manual, nvm versions, npm -g, uv tools, docker image names) → box installs what's missing (interactive sudo over `ssh -t`). **Trigger:** after auto-wake / done / folder choice ship. **Pointer:** new `internal/steps/tools.go`. **Ripple:** README "what doesn't sync".
- [ ] **[dotfiles · 26-12-01] Shared settings** (.bashrc, .gitconfig, …), never keys or logins. **Trigger:** with `roost tools`. **Pointer:** sync design. **Ripple:** SyncPath allows a dotfiles folder.
- [ ] **[vault · 26-12-01] Vault for cold data (JokerSoftWorkSpace/archive 36 GB → ~8–10 GB compressed; 22 GB of it JSON at ~10×).** restic to the Pi SSD and/or R2/B2. Open: where (author undecided), and passphrase handling vs. "roost never handles secrets" (scheduled backups need the key on the machine). **Trigger:** author picks a target. **Pointer:** the existing vault item, `docs/DESIGN.md` Scenario 3. **Ripple:** decision record on secrets.

- [ ] **[client · 26-11-13] `box_user` config key.** `roost attach` assumes the same username on laptop and box (README says so). **Trigger:** a user with different usernames (e.g. VPS `ubuntu`). **Pointer:** `internal/cli/ops.go` attach, `internal/config`. **Ripple:** init prompt, Termius hint in the phone step.
- [ ] **[security · 26-11-13] Warn when the tailnet's SSH policy is broader than `autogroup:self`/nonroot.** Tailscale SSH access is governed by the tailnet policy, which roost doesn't read. **Trigger:** a Tailscale API/CLI way to read the effective SSH policy without admin keys. **Pointer:** `SECURITY.md`, `internal/steps/network.go`. **Ripple:** new check step.

- [ ] **[install · 26-11-29] Lint `install.ps1` locally in `make ci`.** CI runs PSScriptAnalyzer, but `make ci` can't: there's no `pwsh` on the dev box, and installing the module into Windows PowerShell changes the user's profile. **Trigger:** `pwsh` available in the dev environment. **Pointer:** `Makefile`, `.github/workflows/ci.yml` job `powershell`. **Ripple:** `.github/workflows/README.md` discipline ("keep make ci and ci.yml the same").
- [ ] **[install · 26-11-29] Create a sudo user for root-default distros.** `install.ps1` stops with instructions when a distro logs in as root (e.g. an imported tarball). **Trigger:** a user report. **Pointer:** `install.ps1` § 3, the `$distro.Uid -eq 0` branch. **Ripple:** must leave the password prompt to `adduser` in the terminal.
- [ ] **[sync · 26-11-29] Show sync in `roost status`** (one line: in sync / N waiting / conflicts). `roost sync status` has it now. **Trigger:** after the first real use. **Pointer:** `internal/cli/ops.go` `gatherStatus`. **Ripple:** status JSON gains `sync`.
- [ ] **[sync · 26-11-29] Add or remove one synced folder later** (`roost sync add <folder>`). Today: edit `sync` in the config, then `roost init`. **Trigger:** user asks. **Pointer:** `internal/steps/sync.go`. **Ripple:** README.
- [ ] **[wake · 26-11-29] Wake from the Claude app, not only Termius.** Option: run Remote Control on the waker too, so "wake devbox" works from the Claude app. **Trigger:** after the first real use. **Pointer:** `internal/steps/claude.go`. **Ripple:** waker needs Claude Code and a subscription login.
- [ ] **[ux · 26-11-13] Undo command (`roost uninstall`).** README lists manual undo steps; automate them. **Trigger:** user request. **Pointer:** README § What Roost changes. **Ripple:** each step gains an optional Undo func.
- [ ] **[ux · 26-11-13] macOS client.** Laptop role on a Mac (no WSL steps apply). **Trigger:** a Mac user asks. **Pointer:** `.goreleaser.yaml` goos, `install.sh` OS check. **Ripple:** darwin builds; tmux/tailscale install differs.
- [ ] **[dash · 26-11-13] Web dashboard + browser terminal over the tailnet.** **Trigger:** v0.4. **Pointer:** `docs/DESIGN.md`. **Ripple:** new `roost serve`, auth model.
- [ ] **[docs · 26-11-13] Per-motherboard BIOS menu paths.** Collect from users; show in the BIOS step. **Trigger:** 3+ reports. **Pointer:** `internal/steps/windows.go` BIOS. **Ripple:** a data table.
