# internal/steps/ — the setup checklist

Everything `roost init` sets up and `roost doctor` checks. The engine that runs these is `internal/step/`; this folder is the *what*. How to add one: `docs/ARCHITECTURE.md` § Adding a step.

## What lives here

- **`steps.go`**: `All()` (run order), `ByID`, `Confirm`, embedded `Asset`, shared helpers (`sudo`, `sudoWriteFile`, `shell`, `readText`).
- **`encode_live_test.go`**: `-tags live` test against the real Windows host (read-only).
- **`linux.go`**: WSL systemd, packages, linger. **`network.go`**: Tailscale, phone. **`claude.go`**: Claude Code + Remote Control service + connected check. **`sync.go`**: Syncthing service, privacy, folder pairing (`Share`), sync health. **`open.go`**: the navigator (`rc-navigator`) and `roost open`: `ResolveFolder`, `FolderSessions` (Claude's `sessions-index.json`, falling back to the chat log), `OpenSession` (tmux window + trust handling). **`autowake.go`**: the laptop timer that wakes the box through the waker when synced changes are waiting. **`waker.go`**: the waker role (wakeonlan, box MAC) plus `WakeMAC`, `SendWake`, `SleepCommand`. **`verify.go`**: live checks a client runs against its box (ping, SSH + remote doctor), also used by `roost test`. **`windows.go`**: everything on the Windows host.
- **`assets/`**: embedded files. See `assets/README.md`.

## Inventory

Run order = table order. B = box, C = client. **Fix**: auto = roost fixes it; manual = the user acts.

| ID | Ensures | Roles | WSL only | Fix | How it checks |
|---|---|---|---|---|---|
| `wsl-systemd` | systemd is PID 1 in WSL | B C | ✓ | auto (sudo; needs `wsl --shutdown`) | `/proc/1/comm`, `/etc/wsl.conf` |
| `packages` | tmux, git, curl, syncthing | B C | | auto (apt) | `LookPath` |
| `tailscale-installed` | tailscale CLI | B C W | | auto (official script) | `LookPath` |
| `tailscale-connected` | connected, reachable as `name` (detects `name-1` duplicates), Tailscale SSH on, on `login_server` if set | B C W | | auto (`tailscale set`, then bare `up` if down) | `status --json` DNSName, `debug prefs` |
| `claude-installed` | Claude Code CLI | B C | | auto (official script) | `LookPath`, `~/.local/bin/claude` |
| `claude-login` | subscription login (not an API key) | B C | | auto (`claude auth login --claudeai`, prints the link + signup URL) | `claude auth status --json` (`loggedIn`, `authMethod == claude.ai`); falls back to `$CLAUDE_CONFIG_DIR/.credentials.json` on older Claude Code |
| `linger` | user services run without a session | B | | auto (`loginctl`) | `loginctl show-user` |
| `syncthing-running` | Syncthing user service up, API answering | B C | | auto (`syncthing generate --no-default-folder` if no config, `systemctl --user enable --now syncthing`, wait for API) | `is-active`, config.xml readable |
| `syncthing-private` | listens on the Tailscale IP only; discovery, relays, NAT, usage reports off | B C | | auto (REST `PATCH /rest/config/options`) | `GET /rest/config/options` vs `PrivateOptions(tailscale IP)` |
| `rc-navigator` | `~/.local/share/roost/navigator/CLAUDE.md` = embedded `roost-navigator.md` (only when `rc_dir` is unset) | B | | auto (write file) | file content |
| `remote-control` | `roost-rc` user service running Claude in tmux socket `roost-rc`, unit up to date | B | | auto (unit + systemctl) | rendered template == file, `is-active`, `tmux -L roost-rc has-session` |
| `remote-control-connected` | Remote Control is connected to the Claude account (box listed in the app) | B | | auto: waits up to 45 s; answers the first-run "Trust <dir>? [y/N]" with `tmux send-keys` **only after the user says yes** | `tmux -L roost-rc capture-pane`: `claude.ai/code?environment=` on screen, or the trust question |
| `wslconfig` | `.wslconfig` `vmIdleTimeout=-1` | B | ✓ | auto (backup + edit) | `ini.Get` on Windows profile |
| `windows-host` | RoostKeepAlive task for *this* user, no AC sleep, hibernate off; WoL best effort | B | ✓ | auto (UAC, `roost-windows.ps1` via `-EncodedCommand`) | task principal + registry + hex powercfg |
| `windows-autologon` | Windows logs in by itself | B | ✓ | manual (Sysinternals Autologon); init waits and re-checks | Winlogon `AutoAdminLogon` |
| `bios` | power on after AC loss, WoL | B | ✓ | manual, `MarkDone` (init asks "Done this already?", or later `roost confirm bios`) | marker file |
| `phone` | a phone on the tailnet | B C | | manual (app download links); init waits and re-checks | tailnet peer OS android/iOS |
| `box-reachable` | the box answers over Tailscale | C W | | manual (set up / switch on the box); init waits | `tailscale ping --c 1 --timeout 3s --until-direct=false <box>` (relayed pongs count); status says offline vs. unknown |
| `sync-folders` | chosen folders shared laptop ↔ box | C | | auto: lists home folders with sizes (tool folders marked, loose files flagged), asks which (+ big subfolders to skip → `sync_skip`, + Claude history), explains the merge with sizes on both sides, confirms; box side via SSH `roost sync join` (paused) → laptop `Share` (paused) → `sync resume` on both | local folders exist, unpaused, shared with the box |
| `sync-relay` | the laptop also syncs with a waker that keeps a copy | C | | auto: SSH `roost sync id --shared --no-sizes` on the waker → laptop `Share` (adds the waker to the folders both carry) → SSH `roost sync join --add` on the waker | waker folders shared with this laptop; passes when the waker keeps no copy (or is older than 0.3) |
| `sync-autowake` | laptop wakes the box (via the waker) when changes are waiting | C | | auto: asks the waker's name (suggests `pi` if on the tailnet) or `none`; installs `roost-autowake.{service,timer}` | unit files match, timer active; passes when no folders or `waker = "none"` |
| `sync-healthy` | box connected, nothing waiting, no conflict copies | C | | manual (resolve conflicts; wake the box) | REST connections + completion + db/status; `find … *.sync-conflict-*` |
| `wakeonlan-installed` | the `wakeonlan` tool | W | | auto (apt) | `LookPath` |
| `box-mac-known` | the waker knows the box's wired MAC | W | | auto: SSH `roost status --json` on the box → `wake_mac`, saved as `box_mac` | config `box_mac` set |
| `relay-folders` | the waker keeps a copy of the box's folders (`relay = true` only) | W | | auto: SSH `roost sync id --shared` on the box (folders + sizes), shows them against free space, asks which (all by default), refuses above 90% of free space, confirms; waker `Share` (paused) → SSH `roost sync join --add` on the box → resume here | config `sync` set; each folder running and shared with the box |
| `box-healthy` | SSH to the box works and its own doctor passes | C | | manual (approve SSH once / fix on the box); init waits | `ssh -o BatchMode=yes … <user>@<box> $HOME/.local/bin/roost doctor --json` |

## Naming

Constructor = PascalCase of what it ensures (`TailscaleConnected`). ID = kebab-case, **stable forever** (users type IDs in `roost confirm`).

## Read first if

You're adding, changing or debugging a setup step.

## Skip / don't read

`steps_test.go` unless changing behaviour. `assets/roost-windows.ps1` unless touching Windows.

## Discipline

- Check is read-only. Fix is idempotent and ends where Check passes.
- Every new step: a test with `hosttest.Fake`, an inventory row here, and a row in README "What Roost changes".
- Order matters: a step may assume every earlier step passed (e.g. `remote-control` needs Claude installed).
- Windows: parse values, never localized words.

## Cross-references

- **Consumes:** `step` (types), `host`, `config`, `tailscale`, `ini`.
- **Feeds:** `cli` (`init`, `doctor`, `confirm`). Documented for users in root `README.md`.
