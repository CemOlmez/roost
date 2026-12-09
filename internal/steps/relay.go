package steps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/syncthing"
)

// A relay is a waker that keeps a copy of the box's synced folders. Syncthing
// on the waker becomes a third device on those folders, so a laptop and a box
// that are never on at the same time still exchange changes through it (see
// docs/decisions/26-12-09_waker-relay.md). The same safety rules apply on
// all three devices: versioning on, every conflict copy kept.

// relayOn: the machine runs Syncthing (every box and client, and a waker
// only when it keeps a copy).
func relayOn(env *step.Env) bool {
	return env.Config.Role != config.RoleWaker || env.Config.Relay
}

// relayFree is the share of the waker's free space a copy may fill, leaving
// room for old versions (.stversions) and the system.
const relayFree = 0.9

// freeBytes returns the free space on the filesystem holding home.
func freeBytes(ctx context.Context, h host.Host) (int64, error) {
	out, err := h.Run(ctx, "df", "-B1", "--output=avail", h.HomeDir())
	if err != nil {
		return 0, err
	}
	f := strings.Fields(out)
	if len(f) == 0 {
		return 0, errors.New("couldn't read free space (df)")
	}
	return strconv.ParseInt(f[len(f)-1], 10, 64)
}

// relayMissing lists the folders the waker should carry that aren't running
// here, shared with the given device.
func relayMissing(ctx context.Context, c *syncthing.Client, folders []string, deviceID string) ([]string, error) {
	fs, err := c.Folders(ctx)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, rel := range folders {
		i := slices.IndexFunc(fs, func(f syncthing.Folder) bool { return f.ID == syncthing.FolderID(rel) })
		if i < 0 || fs[i].Paused || deviceID == "" ||
			!slices.ContainsFunc(fs[i].Devices, func(d syncthing.FolderDevice) bool { return d.DeviceID == deviceID }) {
			missing = append(missing, rel)
		}
	}
	return missing, nil
}

// RelayFolders: the waker keeps a copy of every folder the box syncs.
func RelayFolders() step.Step {
	return step.Step{
		ID: "relay-folders",
		Title: func(env *step.Env) string {
			return "Keeps a copy of " + BoxName(env.Config) + "'s synced folders, so changes pass through when it's off"
		},
		Roles: wakerOnly,
		When:  func(env *step.Env) bool { return env.Config.Relay },
		Check: func(ctx context.Context, env *step.Env) step.Result {
			if env.Config.Sync == nil {
				return step.Failf("not set up yet")
			}
			c, err := syncthing.Open(env.Host)
			if err != nil {
				return step.Failf(err.Error())
			}
			box, err := c.DeviceIDByName(ctx, BoxName(env.Config))
			if err != nil {
				return step.Failf(err.Error())
			}
			missing, err := relayMissing(ctx, c, env.Config.Sync, box)
			if err != nil {
				return step.Failf(err.Error())
			}
			if len(missing) > 0 {
				return step.Failf("not keeping a copy yet: " + strings.Join(missing, ", "))
			}
			return step.Pass()
		},
		Fix: startRelay,
	}
}

// startRelay asks the box which folders it syncs, checks they fit here,
// and shares them between this waker and the box.
func startRelay(ctx context.Context, env *step.Env) error {
	u, h, box := env.UI, env.Host, BoxName(env.Config)
	if !PingBox(ctx, h, box) {
		return fmt.Errorf("%s isn't reachable; switch it on (roost wake) and run roost init again", box)
	}
	u.Hint("Asking " + box + " which folders it syncs, and measuring them (big folders take a minute)...")
	out, err := SSHBox(ctx, h, box, remoteRoost+" sync id --shared")
	var remote Identity
	if jerr := json.Unmarshal([]byte(out), &remote); jerr != nil || remote.DeviceID == "" {
		if err == nil {
			err = jerr
		}
		return fmt.Errorf("couldn't get %s's folders (is roost on it 0.3 or newer? update it, then run roost init again): %w", box, err)
	}
	if len(remote.Folders) == 0 {
		return fmt.Errorf("%s doesn't sync any folders yet; set up sync on your laptop first (roost init there)", box)
	}
	// Folders already here (e.g. added on an earlier run) need no new room.
	c, err := syncthing.Open(h)
	if err != nil {
		return err
	}
	existing, err := c.Folders(ctx)
	if err != nil {
		return err
	}
	here := func(f string) bool {
		return slices.ContainsFunc(existing, func(x syncthing.Folder) bool { return x.ID == syncthing.FolderID(f) })
	}
	free, err := freeBytes(ctx, h)
	if err != nil {
		return err
	}
	limit := int64(float64(free) * relayFree)
	var total int64
	u.Println("  The folders " + box + " syncs:")
	for _, f := range remote.Folders {
		mark := ""
		if here(f) {
			mark = "   (already here)"
		} else {
			total += max(remote.Sizes[f], 0)
		}
		u.Printf("      ~/%-26s %10s%s\n", f, human(remote.Sizes[f]), mark)
	}
	u.Printf("      %-28s %10s   (free here: %s; at most %s fits with room to spare)\n", "still to copy", human(total), human(free), human(limit))
	needFor := func(folders []string) int64 {
		var n int64
		for _, f := range folders {
			if !here(f) {
				n += max(remote.Sizes[f], 0)
			}
		}
		return n
	}
	tooBig := func(need int64) error {
		return fmt.Errorf("those folders need %s more, but at most %s fits here (90%% of the %s free); choose fewer or add a bigger disk",
			human(need), human(limit), human(free))
	}

	folders := env.Config.Sync
	if folders == nil {
		if total > limit {
			u.Warn("they don't all fit here with room to spare; leave some out (big, rarely changed folders), or add a bigger disk")
		}
		for attempt := 1; ; attempt++ {
			ans := u.Ask("Folders to keep a copy of, separated by commas?", strings.Join(remote.Folders, ","))
			folders = nil
			for _, f := range strings.Split(ans, ",") {
				f = strings.Trim(strings.TrimSpace(f), "/")
				if f == "" || slices.Contains(folders, f) {
					continue
				}
				if !slices.Contains(remote.Folders, f) {
					return fmt.Errorf("%s doesn't sync %q (it syncs: %s)", box, f, strings.Join(remote.Folders, ", "))
				}
				folders = append(folders, f)
			}
			if len(folders) == 0 {
				return errors.New("no folders chosen; run roost init again to choose")
			}
			need := needFor(folders)
			if need <= limit {
				break
			}
			if attempt == 3 {
				return tooBig(need)
			}
			u.Warn(tooBig(need).Error())
		}
	}
	need := needFor(folders)
	if need > limit {
		return tooBig(need)
	}
	u.Hint(fmt.Sprintf("%s copies %s here; on a Raspberry Pi that takes hours. Nothing changes on %s or your laptop.", box, human(need), box))
	if !u.Confirm("Start keeping a copy here?", true) {
		return errors.New("not started; run roost init again when you're ready")
	}
	env.Config.Sync = folders
	if err := config.Save(h, env.Config); err != nil {
		return err
	}

	local, err := LocalIdentity(ctx, h, nil)
	if err != nil {
		return err
	}
	// This side first (new folders start paused), then the box adds this
	// waker to folders that keep syncing with the laptop (--add: an older
	// roost refuses instead of replacing their devices), then start here.
	if err := Share(ctx, h, Peer{Name: box, DeviceID: remote.DeviceID, TailscaleIP: remote.TailscaleIP}, folders, nil); err != nil {
		return err
	}
	join := []string{remoteRoost, "sync", "join", "--add", "--peer-name", env.Config.Name,
		"--peer-id", local.DeviceID, "--peer-ip", local.TailscaleIP}
	for _, f := range folders {
		join = append(join, "--folder", f)
	}
	if _, err := SSHBox(ctx, h, box, strings.Join(join, " ")); err != nil {
		return fmt.Errorf("setting up %s's side (is roost on it 0.3 or newer?): %w", box, err)
	}
	return SetPaused(ctx, h, false, folders)
}

// SyncRelay: when the waker keeps a copy, this laptop syncs with it too, so
// changes reach the waker while the box is off.
func SyncRelay() step.Step {
	return step.Step{
		ID: "sync-relay",
		Title: func(env *step.Env) string {
			return "Changes also go to " + env.Config.Waker + ", which passes them on when " + BoxName(env.Config) + " is off"
		},
		Roles: clientOnly,
		When: func(env *step.Env) bool {
			return len(env.Config.Sync) > 0 && env.Config.Waker != "" && env.Config.Waker != NoWaker
		},
		Check: func(ctx context.Context, env *step.Env) step.Result {
			remote, err := relayIdentity(ctx, env)
			if err != nil {
				return step.Failf(err.Error())
			}
			common := commonFolders(env.Config.Sync, remote.Folders)
			if len(common) == 0 {
				return step.Pass() // the waker keeps no copy: nothing to do
			}
			c, err := syncthing.Open(env.Host)
			if err != nil {
				return step.Failf(err.Error())
			}
			missing, err := relayMissing(ctx, c, common, remote.DeviceID)
			if err != nil {
				return step.Failf(err.Error())
			}
			if len(missing) > 0 {
				return step.Failf("not going to " + env.Config.Waker + " yet: " + strings.Join(missing, ", "))
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			h, waker := env.Host, env.Config.Waker
			remote, err := relayIdentity(ctx, env)
			if err != nil {
				return err
			}
			common := commonFolders(env.Config.Sync, remote.Folders)
			if len(common) == 0 {
				return nil
			}
			local, err := LocalIdentity(ctx, h, nil)
			if err != nil {
				return err
			}
			if err := Share(ctx, h, Peer{Name: waker, DeviceID: remote.DeviceID, TailscaleIP: remote.TailscaleIP}, common, env.Config.SyncSkip); err != nil {
				return err
			}
			join := []string{remoteRoost, "sync", "join", "--add", "--peer-name", env.Config.Name,
				"--peer-id", local.DeviceID, "--peer-ip", local.TailscaleIP}
			for _, f := range common {
				join = append(join, "--folder", f)
			}
			if _, err := SSHBox(ctx, h, waker, strings.Join(join, " ")); err != nil {
				return fmt.Errorf("setting up %s's side: %w", waker, err)
			}
			return nil
		},
	}
}

// relayIdentity asks the waker which folders it keeps a copy of. The folders
// are already paired with the box there, so nothing is measured.
func relayIdentity(ctx context.Context, env *step.Env) (Identity, error) {
	waker := env.Config.Waker
	out, err := SSHBox(ctx, env.Host, waker, remoteRoost+" sync id --shared --no-sizes")
	var id Identity
	if jerr := json.Unmarshal([]byte(out), &id); jerr != nil || id.DeviceID == "" {
		// No Syncthing there, or a roost older than 0.3 (which can't keep a
		// copy): the waker keeps no copy, so there's nothing to pair.
		why := out + fmt.Sprint(err)
		for _, none := range []string{"isn't set up here", "has no config", "unknown flag"} {
			if strings.Contains(why, none) {
				return Identity{}, nil
			}
		}
		if err == nil {
			err = jerr
		}
		return id, fmt.Errorf("couldn't ask %s whether it keeps a copy (is it on, with roost 0.3+?): %w", waker, err)
	}
	return id, nil
}

// commonFolders keeps the folders of mine that the waker also carries.
func commonFolders(mine, theirs []string) []string {
	var out []string
	for _, f := range mine {
		if slices.Contains(theirs, f) {
			out = append(out, f)
		}
	}
	return out
}
