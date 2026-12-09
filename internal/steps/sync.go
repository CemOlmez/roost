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
		Roles: syncers,
		When:  relayOn,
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
		Roles: syncers,
		When:  relayOn,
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
	// Folders are the home-relative folders roost already syncs here (asked
	// for with `roost sync id --shared`, by a waker that keeps a copy).
	Folders []string `json:"folders,omitempty"`
}

// SharedFolders returns the home-relative paths of the folders roost syncs on
// this machine, in Syncthing's order.
func SharedFolders(ctx context.Context, h host.Host) ([]string, error) {
	c, err := syncthing.Open(h)
	if err != nil {
		return nil, err
	}
	fs, err := c.Folders(ctx)
	if err != nil {
		return nil, err
	}
	home := h.HomeDir() + "/"
	var out []string
	for _, f := range fs {
		if !strings.HasPrefix(f.ID, "roost-") || !strings.HasPrefix(f.Path, home) {
			continue
		}
		if rel := strings.TrimPrefix(f.Path, home); config.SyncPath(rel) == nil {
			out = append(out, rel)
		}
	}
	return out, nil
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
	// Old versions are kept per machine and never sent.
	args = append(args, "--exclude=.stversions")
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

// Share sets up this side of a sync pair: the peer, then each folder, plus a
// .stignore for rebuildable folders (only if the folder has none). A new
// folder starts paused with versioning on (start it with Resume once both
// sides are ready). A folder that already exists only gets the peer added to
// its devices: it keeps its other devices, its settings and whether it runs,
// so a third device (the waker's copy) never cuts off the first two.
func Share(ctx context.Context, h host.Host, peer Peer, folders, skip []string) error {
	c, err := syncthing.Open(h)
	if err != nil {
		return err
	}
	me, err := c.MyID(ctx)
	if err != nil {
		return err
	}
	existing, err := c.Folders(ctx)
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
			if err := h.WriteFile(ignore, []byte(ignoreFile(rel, skip)), 0o644); err != nil {
				return err
			}
		}
		id := syncthing.FolderID(rel)
		if i := slices.IndexFunc(existing, func(f syncthing.Folder) bool { return f.ID == id }); i >= 0 {
			devs := existing[i].Devices
			if slices.ContainsFunc(devs, func(d syncthing.FolderDevice) bool { return d.DeviceID == peer.DeviceID }) {
				continue
			}
			if err := c.SetFolderDevices(ctx, id, append(slices.Clone(devs), syncthing.FolderDevice{DeviceID: peer.DeviceID})); err != nil {
				return err
			}
			continue
		}
		if err := c.PutFolder(ctx, syncthing.SafeFolder(id, rel, path, me, peer.DeviceID)); err != nil {
			return err
		}
	}
	return nil
}

// ignoreFile is the .stignore for a folder: the rebuildable folders plus the
// subfolders the user chose to leave out, anchored to the folder ("/archive").
func ignoreFile(folder string, skip []string) string {
	lines := slices.Clone(syncthing.Ignores)
	for _, s := range skip {
		if strings.HasPrefix(s, folder+"/") {
			lines = append(lines, "/"+strings.TrimPrefix(s, folder+"/"))
		}
	}
	return strings.Join(lines, "\n") + "\n"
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

// toolDirs are home folders that hold installed tools or download caches,
// not work: each machine installs its own (see `roost tools`, planned).
var toolDirs = map[string]string{
	"go": "Go's download cache", "Android": "the Android SDK", "snap": "snap apps",
	"Library": "app data", "miniconda3": "a Python install", "anaconda3": "a Python install",
}

// bigSkipSize is the size above which a subfolder is offered for skipping.
const bigSkipSize = 5 << 30

// homeSizes measures the top-level folders in home and their sub-folders two
// levels down (without rebuildable folders), in one du pass.
func homeSizes(ctx context.Context, h host.Host, dirs []string) map[string]int64 {
	home := h.HomeDir()
	args := []string{"-b", "-d", "2"}
	for _, ig := range syncthing.Ignores {
		if !strings.HasPrefix(ig, "//") && !strings.HasPrefix(ig, "(") {
			args = append(args, "--exclude="+ig)
		}
	}
	// Old versions are kept per machine and never sent.
	args = append(args, "--exclude=.stversions")
	for _, d := range dirs {
		args = append(args, filepath.Join(home, d))
	}
	out, _ := h.Run(ctx, "du", args...) // exits 1 on unreadable files but still prints
	sizes := map[string]int64{}
	for _, line := range strings.Split(out, "\n") {
		size, path, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if n, err := strconv.ParseInt(size, 10, 64); ok && err == nil {
			sizes[strings.TrimPrefix(path, home+"/")] = n
		}
	}
	return sizes
}

// chooseSyncFolders shows the home folders with their sizes, asks which to
// sync and which big sub-folders to leave out, and saves the answer.
func chooseSyncFolders(ctx context.Context, env *step.Env) error {
	u, h := env.UI, env.Host
	if u.Yes {
		return errors.New("choose the folders to sync: roost init --sync projects,documents (or --sync none)")
	}
	home := h.HomeDir()
	out, _ := h.Run(ctx, "find", home, "-mindepth", "1", "-maxdepth", "1", "-not", "-name", ".*", "-printf", `%y %s %f\n`)
	var dirs, loose []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), " ", 3)
		if len(f) < 3 {
			continue
		}
		switch {
		case f[0] == "d" && config.SyncPath(f[2]) == nil:
			dirs = append(dirs, f[2])
		case f[0] == "f":
			loose = append(loose, f[2])
		}
	}
	slices.Sort(dirs)
	slices.Sort(loose)

	u.Println("  Which folders should be the same on this laptop and " + BoxName(env.Config) + "?")
	u.Hint("Measuring your folders (big ones take a minute)...")
	sizes := homeSizes(ctx, h, dirs)
	var work []string
	for _, d := range dirs {
		note := ""
		if why, ok := toolDirs[d]; ok {
			note = "  (" + why + ": each machine installs its own; not recommended)"
		} else {
			work = append(work, d)
		}
		u.Printf("      %-24s %10s%s\n", d, human(sizes[d]), note)
	}
	if len(loose) > 0 {
		u.Hint("Files directly in your home folder aren't synced, only folders: " + strings.Join(loose, ", "))
		u.Hint("To sync them, move them into a folder, e.g.  mv ~/" + loose[0] + " ~/documents/")
	}
	u.Hint("Nothing is deleted or overwritten without a copy; you'll see exactly what happens before it starts.")
	def := "none"
	if len(work) > 0 {
		def = strings.Join(work, ",")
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

	// Offer to leave out big sub-folders (old archives, datasets).
	var big []string
	for p, n := range sizes {
		if n >= bigSkipSize && config.SyncRoot(chosen, p) != "" && config.SyncPath(p) == nil {
			big = append(big, p)
		}
	}
	slices.SortFunc(big, func(a, b string) int { return int((sizes[b] - sizes[a]) >> 20) })
	if len(big) > 8 {
		big = big[:8]
	}
	skip := []string{}
	if len(big) > 0 {
		u.Println("  Big folders inside those. Leave any out of sync? (They stay where they are.)")
		for i, p := range big {
			u.Printf("      %d) ~/%-38s %10s\n", i+1, p, human(sizes[p]))
		}
		ans := u.Ask("Numbers to leave out, separated by commas (or none)?", "none")
		for _, f := range strings.Split(ans, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil && n >= 1 && n <= len(big) && !slices.Contains(skip, big[n-1]) {
				skip = append(skip, big[n-1])
			}
		}
	}

	if len(chosen) > 0 && h.Exists(filepath.Join(home, config.ClaudeHistory)) &&
		u.Confirm("Also sync your Claude chat history, so you can resume chats on either machine?", true) {
		chosen = append(chosen, config.ClaudeHistory)
	}
	env.Config.Sync, env.Config.SyncSkip = chosen, skip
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

	if !PingBox(ctx, h, box) {
		// Setting up the laptop before the box is fine: the choice is saved.
		return fmt.Errorf("your folders are chosen and saved, but %s isn't reachable yet (not set up, or off). "+
			"Sync starts when you run roost init here again once %s is ready", box, box)
	}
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
	for _, s := range env.Config.SyncSkip {
		join = append(join, "--skip", s)
	}
	if _, err := SSHBox(ctx, h, box, strings.Join(join, " ")); err != nil {
		return fmt.Errorf("setting up %s's side: %w", box, err)
	}
	peer := Peer{Name: box, DeviceID: remote.DeviceID, TailscaleIP: remote.TailscaleIP}
	if err := Share(ctx, h, peer, folders, env.Config.SyncSkip); err != nil {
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

// boxDeviceID finds the box among roost's devices: the device named after
// it, or (setups from before the waker could keep a copy) the one other
// device on roost's folders.
func boxDeviceID(ctx context.Context, c *syncthing.Client, box string) string {
	if id, err := c.DeviceIDByName(ctx, box); err == nil && id != "" {
		return id
	}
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
// many changes are waiting, and conflict copies to review. When the waker
// keeps a copy of every synced folder (relay), it also says whether
// everything has reached the waker.
type SyncState struct {
	Connected bool
	Waiting   int      // items the box still needs from this laptop
	Incoming  int      // items this laptop still needs
	Conflicts []string // home-relative paths of conflict copies (first few)

	Relay          string // the waker's name, when it keeps a copy of every synced folder
	RelayConnected bool
	RelayWaiting   int // items the waker still needs from this laptop
}

// RelayHasAll reports whether every change from this laptop is on the waker,
// which passes it on to the box when the box is on.
func (s SyncState) RelayHasAll() bool {
	return s.Relay != "" && s.RelayConnected && s.RelayWaiting == 0
}

// GetSyncState reads the state of the configured folders.
func GetSyncState(ctx context.Context, env *step.Env) (SyncState, error) {
	var st SyncState
	c, err := syncthing.Open(env.Host)
	if err != nil {
		return st, err
	}
	peer := boxDeviceID(ctx, c, BoxName(env.Config))
	if peer == "" {
		return st, errors.New("not paired with the box yet")
	}
	if st.Connected, err = c.Connected(ctx, peer); err != nil {
		return st, err
	}
	relay := relayDeviceID(ctx, c, env.Config)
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
		if relay != "" {
			rc, err := c.PeerCompletion(ctx, id, relay)
			if err != nil {
				return st, err
			}
			st.RelayWaiting += rc.NeedItems + rc.NeedDeletes
		}
	}
	if relay != "" {
		st.Relay = env.Config.Waker
		if st.RelayConnected, err = c.Connected(ctx, relay); err != nil {
			return st, err
		}
	}
	st.Conflicts = findConflicts(ctx, env.Host, env.Config.Sync)
	return st, nil
}

// relayDeviceID is the waker's device ID when it shares every synced folder
// with this laptop, else "".
func relayDeviceID(ctx context.Context, c *syncthing.Client, cfg config.Config) string {
	if cfg.Waker == "" || cfg.Waker == NoWaker || len(cfg.Sync) == 0 {
		return ""
	}
	id, err := c.DeviceIDByName(ctx, cfg.Waker)
	if err != nil || id == "" {
		return ""
	}
	fs, err := c.Folders(ctx)
	if err != nil {
		return ""
	}
	for _, rel := range cfg.Sync {
		i := slices.IndexFunc(fs, func(f syncthing.Folder) bool { return f.ID == syncthing.FolderID(rel) })
		if i < 0 || !slices.ContainsFunc(fs[i].Devices, func(d syncthing.FolderDevice) bool { return d.DeviceID == id }) {
			return ""
		}
	}
	return id
}

// ScanNow makes Syncthing pick up the latest changes in the synced folders.
func ScanNow(ctx context.Context, env *step.Env) error {
	c, err := syncthing.Open(env.Host)
	if err != nil {
		return err
	}
	for _, rel := range env.Config.Sync {
		if err := c.Scan(ctx, syncthing.FolderID(rel)); err != nil {
			return err
		}
	}
	return nil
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

// DeviceState is a sync partner and whether it's connected now.
type DeviceState struct {
	Name      string
	Connected bool
}

// FolderRow is one synced folder as seen from this machine.
type FolderRow struct {
	Folder  string // home-relative
	Have    string // e.g. "12.0 of 48.1 GB here (25%)", "paused"
	Done    bool
	Devices []DeviceState // the other devices it syncs with
}

// Overview lists roost's folders on this machine, how much of each is here,
// and the devices they sync with (for `roost sync status` on a box or waker).
func Overview(ctx context.Context, h host.Host) ([]FolderRow, error) {
	c, err := syncthing.Open(h)
	if err != nil {
		return nil, err
	}
	fs, err := c.Folders(ctx)
	if err != nil {
		return nil, err
	}
	devs, err := c.Devices(ctx)
	if err != nil {
		return nil, err
	}
	me, err := c.MyID(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range devs {
		names[d.DeviceID] = d.Name
	}
	connected := map[string]bool{}
	home := h.HomeDir() + "/"
	var rows []FolderRow
	for _, f := range fs {
		if !strings.HasPrefix(f.ID, "roost-") {
			continue
		}
		r := FolderRow{Folder: strings.TrimPrefix(f.Path, home)}
		if f.Paused {
			r.Have = "paused"
		} else {
			s, err := c.Status(ctx, f.ID)
			if err != nil {
				return nil, err
			}
			have := s.GlobalBytes - s.NeedBytes
			pct := 100.0
			if s.GlobalBytes > 0 {
				pct = 100 * float64(have) / float64(s.GlobalBytes)
			}
			r.Done = s.NeedFiles == 0 && s.NeedBytes == 0
			r.Have = fmt.Sprintf("%s of %s here (%.0f%%)", human(have), human(s.GlobalBytes), pct)
		}
		for _, d := range f.Devices {
			if d.DeviceID == me {
				continue
			}
			if _, ok := connected[d.DeviceID]; !ok {
				if connected[d.DeviceID], err = c.Connected(ctx, d.DeviceID); err != nil {
					return nil, err
				}
			}
			r.Devices = append(r.Devices, DeviceState{Name: names[d.DeviceID], Connected: connected[d.DeviceID]})
		}
		rows = append(rows, r)
	}
	return rows, nil
}
