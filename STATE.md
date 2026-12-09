# STATE — Roost

Current snapshot. **Rewrite lines in place when state changes — never append history.**
The journal is `NOTES.md`; git owns commit history.

> **▶ Picking this up fresh?** Read `tasks/handoff.md` first.

## As of 2026-12-09

- **Phase:** v0.2.0 released 2026-12-06. **First real setup is running:** the home PC is `devbox` (17/17 checks; Remote Control from the phone works), the laptop is the client (14/14), and the first laptop → devbox sync is in progress (~70 GB, direct over the home LAN at ~11 MB/s). Both machines run a `v0.2.0-1-g65659ab` dev build with two fixes; v0.2.1 is not tagged yet.
- **2026-12-09:** the Pi waker is live (wake from sleep through the Pi works; wake from off not yet retested). **Waker relay built** (`roost init --relay`, unreleased on `main`): unit-tested and verified with three real Syncthing instances; not yet installed on the real Pi. Install order: devbox first (needs the additive `sync join --add`), then `roost init --relay` on the Pi, then `roost init` on the laptop.
- **Plan (old):** 2026-12-07 full sync (add `JokerSoftWorkSpace/archive` if wanted; `roost test reboot` / `power-cut`); 2026-12-08 the Raspberry Pi waker (`roost init` as waker, then `roost init --waker pi` on the laptop, `roost test wake`). Then the author uses it daily and gives feedback.
- **Stack:** Go 1.27, cobra, BurntSushi/toml; GoReleaser; GitHub Actions. Linux only (amd64, arm64, armv7).
- **PC setup log:** claude.ai artifact XV6fDERK4deTtCmEQtxmTX. **Briefing:** claude.ai artifact QLn7fbv3n84ksDYSteRtNL.

## What exists (built + verified)

- `roost init` / `doctor` / `status` / `attach` / `rc` / `confirm` / `version`, plus shell completion
- 13 setup steps (see `internal/steps/README.md`), every one unit-tested with `hosttest.Fake`; a `-tags live` test for the Windows bridge
- `doctor` and `status` verified on the author's laptop (WSL, client role, and box role via temp config)
- Navigator + `roost open` (on `main`, in the v0.2.0 changelog): unit-tested; screen texts and chat listing verified live on the laptop; not yet on the real box
- Auto-wake for sync, `roost done`, folder choice with sizes/skips, `--login-server` (on `main`, in the v0.2.0 changelog; released once tagged): unit-tested; folder measuring verified live on the laptop
- Waker role + `roost wake` / `sleep` / `test wake` (on `main`, in the v0.2.0 changelog; released once tagged): unit-tested; not yet run with a real Pi
- Two-way laptop ↔ box sync (on `main`, in the v0.2.0 changelog; released once tagged): unit-tested; merge/conflict/versioning/offline behaviour verified on real Syncthing 1.27 with roost's own code (`-tags live`); not yet run between two real machines
- Live verification (on `main`, in the v0.2.0 changelog; released once tagged): `remote-control-connected` (box; answers the first-run trust question with consent), `box-reachable` + `box-healthy` (client), `roost test reboot|power-cut`; unit-tested, client checks run live on the laptop
- `roost init` waits at manual steps (links → Enter → re-check) and runs the Claude login itself (on `main`, in the v0.2.0 changelog; released once tagged); unit-tested, Claude login check verified live
- `install.ps1` (Windows starting point, unreleased on `main`): dry run verified on the author's laptop; quoting, `$HOME`, exit-code passthrough and a real `install.sh` download through `wsl.exe --exec` verified. Fresh WSL/Ubuntu install and the RunOnce resume not yet run on a real machine.
- `install.sh` verified end-to-end against a local build (incl. checksum-tamper refusal) and against the real v0.1.0 release; provenance attestation confirmed
- CI: tests (race), golangci-lint, shellcheck, goreleaser snapshot, govulncheck, CodeQL, Dependabot; actions pinned by SHA; release has provenance attestation
- Pre-release audit findings fixed (see NOTES 2026-11-13)

## What's next

- Finish the first sync, then the bugs found on 2026-12-06 (`tasks/backlog.md` MVP, items dated 26-12-06) and tag v0.2.1

## Known gaps / risks

- Unverified on real hardware: `install.ps1` on a PC without WSL (UAC prompt, restart + RunOnce resume, Ubuntu first-run prompt), RoostKeepAlive keeping WSL alive after reboot, `claude remote-control` running headless under systemd+tmux (first-run prompts?), the elevated script under a real UAC prompt.
- `tailscale up` inside WSL vs Tailscale on Windows: only the WSL variant is supported and tested.
