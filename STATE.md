# STATE — Roost

Current snapshot. **Rewrite lines in place when state changes — never append history.**
The journal is `NOTES.md`; git owns commit history.

> **▶ Picking this up fresh?** Read `tasks/handoff.md` first.

## As of 2026-12-01

- **Phase:** v0.1.0 released (public, github.com/CemOlmez/roost); not yet validated on real box hardware
- **Stack:** Go 1.27, cobra, BurntSushi/toml; GoReleaser; GitHub Actions. Linux only (amd64, arm64, armv7).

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

- First real box setup on the home PC (`tasks/backlog.md` MVP); log results in `NOTES.md`

## Known gaps / risks

- Unverified on real hardware: `install.ps1` on a PC without WSL (UAC prompt, restart + RunOnce resume, Ubuntu first-run prompt), RoostKeepAlive keeping WSL alive after reboot, `claude remote-control` running headless under systemd+tmux (first-run prompts?), the elevated script under a real UAC prompt.
- `tailscale up` inside WSL vs Tailscale on Windows: only the WSL variant is supported and tested.
