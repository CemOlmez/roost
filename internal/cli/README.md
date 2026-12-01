# internal/cli/ — cobra commands

See the inventory row in `internal/README.md` for the public API.

## What lives here

- **`root.go`**: `App` (dependencies), `Execute` (exit codes), root command, helpers.
- **`setup.go`**: `init`, `doctor`, `confirm` and the summary output.
- **`ops.go`**: `status`, `attach`, `rc`, `version`.
- **`open.go`**: `open <folder>` (`--continue`, `--list`, `--resume`, `--trust`), what the navigator runs.
- **`power.go`**: `wake` (directly on the waker, or through it over SSH) and `sleep [--off]`.
- **`sync.go`**: `done` (safe to close?), `sync status|pause|resume|off`, hidden `sync nudge` (run by the autowake timer, at most one wake per 10 min), plus hidden `sync id` / `sync join` that the laptop runs on the box over SSH while pairing.
- **`test.go`**: `test reboot` / `power-cut` / `wake` / `wake-from-off` (take the box down, watch it come back) and the `watcher` polling helper. `App.Now`/`App.Sleep` make it testable without waiting.
- **`cli_test.go`**: end-to-end command tests against `hosttest.Fake`.

## Naming

`<area>.go`; command tests all live in `cli_test.go`.

## Read first if

You're adding or changing a command or flag. Also read `.claude/skills/golang-cli/SKILL.md`.

## Skip / don't read

Test files, unless you're changing behaviour.

## Discipline

- Write to `app.Out`/`app.Err`, never `os.Stdout`. Return errors and never call `os.Exit`.
- "Something needs attention" returns `errUnhealthy` (exit 1, no extra message). A run stopped for a WSL restart returns `errRestart` (exit 3).
- Exit codes (`ExitOK`, `ExitFailed`, `ExitRestart`) are an interface: `install.ps1` re-runs `roost init` on 3. Changing one needs a CHANGELOG entry and an `install.ps1` update.
- Commands stay thin: setup behaviour belongs in a step, not in a command.

## Cross-references

- **Consumes:** `step`, `steps`, `config`, `host`, `tailscale`, `ui`.
- **Feeds:** `cmd/roost`.
