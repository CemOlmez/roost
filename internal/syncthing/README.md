# internal/syncthing/ — the local Syncthing's REST API

See the inventory row in `internal/README.md` for the public API.

## What lives here

- **`syncthing.go`**: `Open` (reads the API address and key from `config.xml`), `Client` (options, devices, folders, pause, connections, completion, status), `PrivateOptions` (tailnet-only), `SafeFolder` (paused, versioned 30 days, unlimited conflict copies), `FolderID`, `Ignores`.

## Naming

`<area>.go`; behaviour is tested from `internal/steps/sync_test.go` (scripted HTTP) and `sync_live_test.go` (`-tags live`, real Syncthing).

## Read first if

You're changing how sync is configured. Read `docs/decisions/26-11-29_two-way-sync-never-lose.md` first.

## Skip / don't read

Everything else, for non-sync work.

## Discipline

- **REST API only.** `syncthing cli config …` panics on list values in 1.27.
- **`SafeFolder`'s guarantees are the product's promise** (paused first, versioning, `MaxConflicts: -1`). Weakening one needs a new decision record.
- All requests go through `host.Host.HTTP`, to 127.0.0.1 only.

## Cross-references

- **Consumes:** `host`.
- **Feeds:** `steps` (sync steps, `Share`), `cli sync`.
