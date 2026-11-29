package steps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/syncthing"
	"github.com/cemolmez/roost/internal/tailscale"
)

// Sync keeps folders identical on a laptop and its box with Syncthing,
// directly over the tailnet. Safety rules (see docs/decisions): folders start
// paused and only start once versioning is on; every conflict copy is kept;
// replaced and deleted files stay in .stversions for 30 days; nothing is
// ever deleted to "make room" for the other side's copy.

// syncStartWait is how long a fresh Syncthing gets to start answering.
var syncStartWait = 30 * time.Second

// SyncthingRunning: Syncthing runs as this user's background service.
func SyncthingRunning() step.Step {
	return step.Step{
		ID:    "syncthing-running",
		Title: title("Syncthing running in the background (keeps folders in sync)"),
		Roles: both,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			if _, err := env.Host.Run(ctx, "systemctl", "--user", "is-active", "--quiet", "syncthing"); err != nil {
				return step.Failf("the syncthing user service isn't running")
			}
			if _, err := syncthing.Open(env.Host); err != nil {
				return step.Failf(err.Error())
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			if env.Host.LookPath("syncthing") == "" {
				return errors.New("syncthing isn't installed yet (the packages step installs it)")
			}
			if _, err := syncthing.Open(env.Host); errors.Is(err, syncthing.ErrNoConfig) {
				// Create keys and config without Syncthing's sample ~/Sync folder.
				if _, err := env.Host.Run(ctx, "syncthing", "generate", "--no-default-folder"); err != nil {
					return err
				}
			}
			if _, err := env.Host.Run(ctx, "systemctl", "--user", "enable", "--now", "syncthing"); err != nil {
				return err
			}
			return waitForSyncthing(ctx, env.Host)
		},
	}
}

func waitForSyncthing(ctx context.Context, h host.Host) error {
	deadline := time.Now().Add(syncStartWait)
	for {
		if c, err := syncthing.Open(h); err == nil {
			if _, err := c.MyID(ctx); err == nil {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("syncthing didn't start within %s; see: journalctl --user -u syncthing", syncStartWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rcPollEvery):
		}
	}
}

// myTailscaleIP returns this machine's tailnet IPv4 address.
func myTailscaleIP(ctx context.Context, h host.Host) (string, error) {
	st, err := tailscale.GetStatus(ctx, h)
	if err != nil {
		return "", err
	}
	if ip := st.Self.IPv4(); ip != "" {
		return ip, nil
	}
	return "", errors.New("this machine has no Tailscale IP yet (is Tailscale connected?)")
}

// SyncthingPrivate: Syncthing only talks over the tailnet.
func SyncthingPrivate() step.Step {
	return step.Step{
		ID:    "syncthing-private",
		Title: title("Syncthing only talks over your private network (no relays, discovery or open ports)"),
		Roles: both,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			c, err := syncthing.Open(env.Host)
			if err != nil {
				return step.Failf(err.Error())
			}
			ip, err := myTailscaleIP(ctx, env.Host)
			if err != nil {
				return step.Failf(err.Error())
			}
			got, err := c.GetOptions(ctx)
			if err != nil {
				return step.Failf(err.Error())
			}
			want := syncthing.PrivateOptions(ip)
			if !slices.Equal(got.ListenAddresses, want.ListenAddresses) || got.GlobalAnnounceEnabled ||
				got.LocalAnnounceEnabled || got.RelaysEnabled || got.NATEnabled || got.URAccepted != want.URAccepted {
				return step.Failf("Syncthing can still reach the internet directly (relays, discovery or listening beyond Tailscale)")
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			c, err := syncthing.Open(env.Host)
			if err != nil {
				return err
			}
			ip, err := myTailscaleIP(ctx, env.Host)
			if err != nil {
				return err
			}
			// Someone may already sync other folders with other devices
			// through public discovery or relays; this would cut them off.
			fs, err := c.Folders(ctx)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(fs, func(f syncthing.Folder) bool { return !strings.HasPrefix(f.ID, "roost-") }) {
				env.UI.Hint("This Syncthing already syncs other folders. Making it tailnet-only turns off discovery and relays,")
				env.UI.Hint("so devices that aren't on your tailnet will stop syncing with it.")
				if !env.UI.Confirm("Make Syncthing tailnet-only anyway?", false) {
					return errors.New("left as is; roost won't set up sync on a Syncthing that talks beyond your tailnet")
				}
			}
			return c.SetOptions(ctx, syncthing.PrivateOptions(ip))
		},
	}
}

// Identity is what a machine tells its sync partner about itself.
type Identity struct {
	DeviceID    string           `json:"device_id"`
	TailscaleIP string           `json:"tailscale_ip"`
	Sizes       map[string]int64 `json:"sizes,omitempty"` // bytes per folder, -1 = doesn't exist
}

// LocalIdentity returns this machine's Syncthing ID, tailnet IP, and the
// size of each folder (home-relative).
func LocalIdentity(ctx context.Context, h host.Host, folders []string) (Identity, error) {
	c, err := syncthing.Open(h)
	if err != nil {
		return Identity{}, fmt.Errorf("syncthing isn't set up here (run: roost init): %w", err)
	}
	id, err := c.MyID(ctx)
	if err != nil {
		return Identity{}, err
	}
	ip, err := myTailscaleIP(ctx, h)
	if err != nil {
		return Identity{}, err
	}
	out := Identity{DeviceID: id, TailscaleIP: ip, Sizes: map[string]int64{}}
	for _, f := range folders {
		out.Sizes[f] = folderSize(ctx, h, filepath.Join(h.HomeDir(), f))
	}
	return out, nil
}

// folderSize is the folder's size in bytes without ignored folders, or -1.
func folderSize(ctx context.Context, h host.Host, path string) int64 {
	if !h.Exists(path) {
		return -1
	}
	args := []string{"-sb"}
	for _, ig := range syncthing.Ignores {
		if !strings.HasPrefix(ig, "//") && !strings.HasPrefix(ig, "(") {
			args = append(args, "--exclude="+ig)
		}
	}
	out, _ := h.Run(ctx, "du", append(args, path)...) // du exits 1 on unreadable files but still prints
	n, err := strconv.ParseInt(strings.Fields(out + " x")[0], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// Peer is the other machine in a sync pair.
type Peer struct {
	Name, DeviceID, TailscaleIP string
	// Port overrides Syncthing's port (0 = syncthing.Port); for tests that
	// run two instances on one machine.
	Port int
}

// Share sets up this side of a sync pair: the peer, then each folder, paused
// and with versioning on, plus a .stignore for rebuildable folders (only if
// the folder has none). Start with Resume once both sides are ready.
func Share(ctx context.Context, h host.Host, peer Peer, folders []string) error {
	c, err := syncthing.Open(h)
	if err != nil {
		return err
	}
	me, err := c.MyID(ctx)
	if err != nil {
		return err
	}
	port := peer.Port
	if port == 0 {
		port = syncthing.Port
	}
	err = c.PutDevice(ctx, syncthing.Device{
		DeviceID:  peer.DeviceID,
		Name:      peer.Name,
		Addresses: []string{fmt.Sprintf("tcp://%s:%d", peer.TailscaleIP, port)},
	})
	if err != nil {
		return err
	}
	for _, rel := range folders {
		if err := config.SyncPath(rel); err != nil {
			return err
		}
		path := filepath.Join(h.HomeDir(), rel)
		if err := h.MkdirAll(path, 0o755); err != nil {
			return err
		}
		ignore := filepath.Join(path, ".stignore")
		if !h.Exists(ignore) {
			if err := h.WriteFile(ignore, []byte(strings.Join(syncthing.Ignores, "\n")+"\n"), 0o644); err != nil {
				return err
			}
		}
		f := syncthing.SafeFolder(syncthing.FolderID(rel), rel, path, me, peer.DeviceID)
		if err := c.PutFolder(ctx, f); err != nil {
			return err
		}
	}
	return nil
}

// SetPaused pauses or resumes roost's folders (all of them when ids is empty).
func SetPaused(ctx context.Context, h host.Host, paused bool, folders []string) error {
	c, err := syncthing.Open(h)
	if err != nil {
		return err
	}
	ids, err := roostFolderIDs(ctx, c, folders)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := c.SetPaused(ctx, id, paused); err != nil {
			return err
		}
	}
	return nil
}

// StopSharing removes roost's folders from Syncthing on this machine. The
// files themselves are never touched.
func StopSharing(ctx context.Context, h host.Host) ([]string, error) {
	c, err := syncthing.Open(h)
	if err != nil {
		return nil, err
	}
	ids, err := roostFolderIDs(ctx, c, nil)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := c.RemoveFolder(ctx, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// roostFolderIDs returns the IDs of folders roost created (optionally only
// those for the given home-relative paths).
func roostFolderIDs(ctx context.Context, c *syncthing.Client, only []string) ([]string, error) {
	fs, err := c.Folders(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, f := range fs {
		if !strings.HasPrefix(f.ID, "roost-") {
			continue
		}
		if len(only) > 0 && !slices.ContainsFunc(only, func(rel string) bool { return syncthing.FolderID(rel) == f.ID }) {
			continue
		}
		ids = append(ids, f.ID)
	}
	return ids, nil
}

// syncTitle names the folders in the step title.
func syncTitle(env *step.Env) string {
	box := BoxName(env.Config)
	switch {
	case env.Config.Sync == nil:
		return "Folders kept in sync with " + box
	case len(env.Config.Sync) == 0:
		return "Folders kept in sync with " + box + ": none chosen"
	}
	return "Folders kept in sync with " + box + ": " + strings.Join(env.Config.Sync, ", ")
}

// SyncFolders: the chosen folders are shared between this laptop and the box.
func SyncFolders() step.Step {
	return step.Step{
		ID:    "sync-folders",
		Title: syncTitle,
		Roles: clientOnly,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			if env.Config.Sync == nil {
				return step.Failf("you haven't chosen which folders to sync yet")
			}
			if len(env.Config.Sync) == 0 {
				return step.Pass()
			}
			c, err := syncthing.Open(env.Host)
			if err != nil {
				return step.Failf(err.Error())
			}
			fs, err := c.Folders(ctx)
			if err != nil {
				return step.Failf(err.Error())
			}
			var missing []string
			for _, rel := range env.Config.Sync {
				i := slices.IndexFunc(fs, func(f syncthing.Folder) bool { return f.ID == syncthing.FolderID(rel) })
				if i < 0 || fs[i].Paused || len(fs[i].Devices) < 2 {
					missing = append(missing, rel)
				}
			}
			if len(missing) > 0 {
				return step.Failf("not syncing yet: " + strings.Join(missing, ", "))
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			if env.Config.Sync == nil {
				if err := chooseSyncFolders(ctx, env); err != nil {
					return err
				}
				if len(env.Config.Sync) == 0 {
					return nil
				}
			}
			return startSync(ctx, env)
		},
	}
}

// chooseSyncFolders asks which folders to sync and saves the answer.
func chooseSyncFolders(ctx context.Context, env *step.Env) error {
	u := env.UI
	if u.Yes {
		return errors.New("choose the folders to sync: roost init --sync projects,documents (or --sync none)")
	}
	home := env.Host.HomeDir()
	out, _ := env.Host.Run(ctx, "find", home, "-mindepth", "1", "-maxdepth", "1", "-type", "d", "-not", "-name", ".*")
	var dirs []string
	for _, line := range strings.Split(out, "\n") {
		if name := filepath.Base(strings.TrimSpace(line)); line != "" && config.SyncPath(name) == nil {
			dirs = append(dirs, name)
		}
	}
	slices.Sort(dirs)
	u.Println("  Which folders should be the same on this laptop and " + BoxName(env.Config) + "?")
	u.Hint("Your folders: " + strings.Join(dirs, ", "))
	u.Hint("Nothing is deleted or overwritten without a copy; you'll see exactly what happens before it starts.")
	def := "none"
	if slices.Contains(dirs, "projects") {
		def = "projects"
	}
	ans := u.Ask("Folders, separated by commas (or none)?", def)
	chosen := []string{}
	if strings.ToLower(strings.TrimSpace(ans)) != "none" {
		for _, f := range strings.Split(ans, ",") {
			f = strings.Trim(strings.TrimSpace(f), "/")
			f = strings.TrimPrefix(strings.TrimPrefix(f, "~/"), home+"/")
			if f == "" || slices.Contains(chosen, f) {
				continue
			}
			if err := config.SyncPath(f); err != nil {
				return err
			}
			chosen = append(chosen, f)
		}
	}
	if len(chosen) > 0 && env.Host.Exists(filepath.Join(home, config.ClaudeHistory)) &&
		u.Confirm("Also sync your Claude chat history, so you can resume chats on either machine?", true) {
		chosen = append(chosen, config.ClaudeHistory)
	}
	env.Config.Sync = chosen
	return config.Save(env.Host, env.Config)
}

func human(n int64) string {
	switch {
	case n < 0:
		return "not there yet"
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n/1024)
}

// startSync pairs this laptop with the box (both directions, over SSH),
// explains the first merge, and starts syncing once the user agrees.
func startSync(ctx context.Context, env *step.Env) error {
	u, h, box := env.UI, env.Host, BoxName(env.Config)
	folders := env.Config.Sync

	u.Hint("Measuring the folders on both machines (big folders take a minute)...")
	remote, err := boxIdentity(ctx, h, box, folders)
	if err != nil {
		return err
	}
	local, err := LocalIdentity(ctx, h, folders)
	if err != nil {
		return err
	}

	u.Println()
	u.Println(u.Bold("  First sync: the two copies are merged. Nothing is deleted."))
	u.Hint("A file on only one machine is copied to the other.")
	u.Hint("A file that differs: the newer edit wins, and the other is kept next to it as name.sync-conflict-<date>.ext.")
	u.Hint(fmt.Sprintf("From then on, anything replaced or deleted by sync is kept in .stversions/ for %d days.", syncthing.KeepDays))
	u.Hint("Not synced (rebuilt on each machine): node_modules, .next, .venv, __pycache__ and similar.")
	u.Println()
	for _, f := range folders {
		u.Printf("    %-22s this laptop: %-14s %s: %s\n", "~/"+f, human(local.Sizes[f]), box, human(remote.Sizes[f]))
	}
	u.Println()
	if !u.Confirm("Start syncing these folders?", true) {
		return errors.New("not started; run roost init again when you're ready")
	}

	// Both sides add the folders paused, with versioning on, then both resume.
	join := []string{remoteRoost, "sync", "join", "--peer-name", env.Config.Name,
		"--peer-id", local.DeviceID, "--peer-ip", local.TailscaleIP}
	for _, f := range folders {
		join = append(join, "--folder", f)
	}
	if _, err := SSHBox(ctx, h, box, strings.Join(join, " ")); err != nil {
		return fmt.Errorf("setting up %s's side: %w", box, err)
	}
	peer := Peer{Name: box, DeviceID: remote.DeviceID, TailscaleIP: remote.TailscaleIP}
	if err := Share(ctx, h, peer, folders); err != nil {
		return err
	}
	if _, err := SSHBox(ctx, h, box, remoteRoost+" sync resume"); err != nil {
		return fmt.Errorf("starting %s's side: %w", box, err)
	}
	return SetPaused(ctx, h, false, folders)
}

// boxIdentity asks the box (over SSH) for its Syncthing ID and folder sizes.
func boxIdentity(ctx context.Context, h host.Host, box string, folders []string) (Identity, error) {
	cmd := remoteRoost + " sync id"
	for _, f := range folders {
		cmd += " --folder " + f
	}
	out, err := SSHBox(ctx, h, box, cmd)
	var id Identity
	if jerr := json.Unmarshal([]byte(out), &id); jerr != nil || id.DeviceID == "" {
		if err == nil {
			err = jerr
		}
		return id, fmt.Errorf("couldn't get %s's sync details (is roost on it v0.2 or newer, and set up? run roost init there): %w", box, err)
	}
	return id, nil
}

// peerDeviceID finds the box: the other device on roost's folders (a laptop
// pairs with exactly one box).
func peerDeviceID(ctx context.Context, c *syncthing.Client) string {
	fs, err := c.Folders(ctx)
	if err != nil {
		return ""
	}
	me, _ := c.MyID(ctx)
	for _, f := range fs {
		if !strings.HasPrefix(f.ID, "roost-") {
			continue
		}
		for _, d := range f.Devices {
			if d.DeviceID != me {
				return d.DeviceID
			}
		}
	}
	return ""
}

// SyncState summarises sync for a client: whether the box is connected, how
// many changes are waiting, and conflict copies to review.
type SyncState struct {
	Connected bool
	Waiting   int      // items the box still needs from this laptop
	Incoming  int      // items this laptop still needs
	Conflicts []string // home-relative paths of conflict copies (first few)
}

// GetSyncState reads the state of the configured folders.
func GetSyncState(ctx context.Context, env *step.Env) (SyncState, error) {
	var st SyncState
	c, err := syncthing.Open(env.Host)
	if err != nil {
		return st, err
	}
	peer := peerDeviceID(ctx, c)
	if peer == "" {
		return st, errors.New("not paired with the box yet")
	}
	if st.Connected, err = c.Connected(ctx, peer); err != nil {
		return st, err
	}
	for _, rel := range env.Config.Sync {
		id := syncthing.FolderID(rel)
		cp, err := c.PeerCompletion(ctx, id, peer)
		if err != nil {
			return st, err
		}
		st.Waiting += cp.NeedItems + cp.NeedDeletes
		fs, err := c.Status(ctx, id)
		if err != nil {
			return st, err
		}
		st.Incoming += fs.NeedFiles
	}
	st.Conflicts = findConflicts(ctx, env.Host, env.Config.Sync)
	return st, nil
}

// findConflicts lists up to 5 conflict copies in the synced folders.
func findConflicts(ctx context.Context, h host.Host, folders []string) []string {
	home := h.HomeDir()
	var out []string
	for _, rel := range folders {
		args := []string{filepath.Join(home, rel), "(", "-name", "node_modules", "-o", "-name", ".stversions", ")", "-prune",
			"-o", "-name", "*.sync-conflict-*", "-print"}
		res, _ := h.Run(ctx, "find", args...)
		for _, line := range strings.Split(res, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				out = append(out, strings.TrimPrefix(line, home+"/"))
			}
		}
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// SyncHealthy: the laptop and the box are in sync, with no conflicts left.
func SyncHealthy() step.Step {
	return step.Step{
		ID: "sync-healthy",
		Title: func(env *step.Env) string {
			return "This laptop and " + BoxName(env.Config) + " are in sync, no conflicts"
		},
		Roles: clientOnly,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			if len(env.Config.Sync) == 0 {
				return step.Pass()
			}
			st, err := GetSyncState(ctx, env)
			switch {
			case err != nil:
				return step.Failf(err.Error())
			case len(st.Conflicts) > 0:
				return step.Failf(fmt.Sprintf("conflict copies to review: %s", strings.Join(st.Conflicts, ", ")))
			case !st.Connected && st.Waiting > 0:
				return step.Failf(fmt.Sprintf("%s is offline; %d changes from this laptop are waiting and sync as soon as it's back", BoxName(env.Config), st.Waiting))
			case !st.Connected:
				return step.Failf(BoxName(env.Config) + " is offline; nothing is waiting")
			case st.Waiting > 0 || st.Incoming > 0:
				return step.Failf(fmt.Sprintf("syncing now: %d to send, %d to receive", st.Waiting, st.Incoming))
			}
			return step.Pass()
		},
		Manual: func(context.Context, *step.Env) []string {
			return []string{
				"Conflict copy (name.sync-conflict-<date>.ext): open both, keep what you want, delete the conflict file.",
				"Box offline: nothing to do; changes sync when it's back (roost wake, once a waker is set up).",
				"Details any time: roost sync status",
			}
		},
	}
}
