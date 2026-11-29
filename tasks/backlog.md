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
- [ ] **[verify · 26-11-29] Do Windows checks work in a doctor run over Tailscale SSH?** `box-healthy` and `roost test` run the box's doctor through SSH. If WSL interop (`powershell.exe`) isn't available in that session, the Windows steps would falsely report broken. **Trigger:** first `roost init` on the laptop after the box. **Pointer:** `internal/steps/verify.go` `BoxDoctor`. **Ripple:** if broken, skip WSLOnly steps remotely, or run doctor through `tmux -L roost-rc` on the box.

- [ ] **[install · 26-11-29] Run `install.ps1` on a PC without WSL.** The UAC prompt, the restart, RunOnce reopening the installer after logon, the Ubuntu first-run username prompt, and returning to the installer after `exit`. **Trigger:** first box setup (if the home PC already has WSL, use a fresh Windows VM or a friend's PC). **Pointer:** `install.ps1` § 2–3. **Ripple:** fixes in `install.ps1`; README Setup step 1.

- [ ] **[sync · 26-11-29] First real laptop ↔ PC sync.** 49 GB in `~/projects` plus the workspaces. Watch the merge prompt sizes (du time), first-sync duration (Syncthing hashes everything once), CPU on the laptop, conflicts, and how long `sync-healthy`'s conflict scan (`find`) takes on 49 GB. Then: work offline on the laptop, the PC comes on, it catches up. **Trigger:** box and laptop both on v0.2. **Pointer:** `internal/steps/sync.go` `startSync`. **Ripple:** maybe ignore defaults, maybe a progress view.

- [ ] **[wake · 26-11-29] First real Pi wake.** Things to learn: does `roost sleep` work over SSH (WSL interop in a Tailscale SSH session; same question as `box-healthy`)? Does the PC use S3 sleep or Modern Standby (S0ix, where WoL is often unreliable)? Does wake from shutdown need ErP off? Pi and PC on the same LAN segment? **Trigger:** Pi set up. **Pointer:** `internal/steps/waker.go`, `internal/cli/power.go`. **Ripple:** maybe use powercfg to detect Modern Standby and warn.

## Core — the product's identity, not ship-blocking

- [ ] **[vault · 26-11-13] Encrypted off-site vault (restic) + `roost restore` / `leave --wipe`.** Covers the "everything is down, friend's laptop" scenario. **Trigger:** sync shipped. **Pointer:** `docs/DESIGN.md` § Scenario 3. **Ripple:** secrets handling, bucket setup docs.

## Later — refinements, ideas, and things that are not problems yet

- [ ] **[client · 26-11-13] `box_user` config key.** `roost attach` assumes the same username on laptop and box (README says so). **Trigger:** a user with different usernames (e.g. VPS `ubuntu`). **Pointer:** `internal/cli/ops.go` attach, `internal/config`. **Ripple:** init prompt, Termius hint in the phone step.
- [ ] **[security · 26-11-13] Warn when the tailnet's SSH policy is broader than `autogroup:self`/nonroot.** Tailscale SSH access is governed by the tailnet policy, which roost doesn't read. **Trigger:** a Tailscale API/CLI way to read the effective SSH policy without admin keys. **Pointer:** `SECURITY.md`, `internal/steps/network.go`. **Ripple:** new check step.
- [ ] **[security · 26-11-13] Consider defaulting `rc_dir` to a projects folder instead of `$HOME`.** `$HOME` holds `~/.ssh` and credentials. **Trigger:** user feedback on where sessions should start. **Pointer:** `internal/steps/claude.go` rcDir. **Ripple:** init prompt, README.

- [ ] **[install · 26-11-29] Lint `install.ps1` locally in `make ci`.** CI runs PSScriptAnalyzer, but `make ci` can't: there's no `pwsh` on the dev box, and installing the module into Windows PowerShell changes the user's profile. **Trigger:** `pwsh` available in the dev environment. **Pointer:** `Makefile`, `.github/workflows/ci.yml` job `powershell`. **Ripple:** `.github/workflows/README.md` discipline ("keep make ci and ci.yml the same").
- [ ] **[install · 26-11-29] Create a sudo user for root-default distros.** `install.ps1` stops with instructions when a distro logs in as root (e.g. an imported tarball). **Trigger:** a user report. **Pointer:** `install.ps1` § 3, the `$distro.Uid -eq 0` branch. **Ripple:** must leave the password prompt to `adduser` in the terminal.
- [ ] **[sync · 26-11-29] Show sync in `roost status`** (one line: in sync / N waiting / conflicts). `roost sync status` has it now. **Trigger:** after the first real use. **Pointer:** `internal/cli/ops.go` `gatherStatus`. **Ripple:** status JSON gains `sync`.
- [ ] **[sync · 26-11-29] Add or remove one synced folder later** (`roost sync add <folder>`). Today: edit `sync` in the config, then `roost init`. **Trigger:** user asks. **Pointer:** `internal/steps/sync.go`. **Ripple:** README.
- [ ] **[wake · 26-11-29] Wake from the Claude app, not only Termius.** Option: run Remote Control on the waker too, so "wake devbox" works from the Claude app. **Trigger:** after the first real use. **Pointer:** `internal/steps/claude.go`. **Ripple:** waker needs Claude Code and a subscription login.
- [ ] **[ux · 26-11-13] Undo command (`roost uninstall`).** README lists manual undo steps; automate them. **Trigger:** user request. **Pointer:** README § What Roost changes. **Ripple:** each step gains an optional Undo func.
- [ ] **[ux · 26-11-13] macOS client.** Laptop role on a Mac (no WSL steps apply). **Trigger:** a Mac user asks. **Pointer:** `.goreleaser.yaml` goos, `install.sh` OS check. **Ripple:** darwin builds; tmux/tailscale install differs.
- [ ] **[dash · 26-11-13] Web dashboard + browser terminal over the tailnet.** **Trigger:** v0.4. **Pointer:** `docs/DESIGN.md`. **Ripple:** new `roost serve`, auth model.
- [ ] **[docs · 26-11-13] Per-motherboard BIOS menu paths.** Collect from users; show in the BIOS step. **Trigger:** 3+ reports. **Pointer:** `internal/steps/windows.go` BIOS. **Ripple:** a data table.
