package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/steps"
	"github.com/cemolmez/roost/internal/ui"
)

func newSyncCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Folders kept in sync between your laptop and the box",
		Long: `roost keeps the folders you chose identical on your laptop and your box, with
Syncthing, directly over your private network. Work on either machine; when one
is off, changes wait and sync as soon as it's back.

Nothing is lost: conflicting edits are kept side by side (name.sync-conflict-…),
and anything sync replaces or deletes stays in .stversions/ for 30 days.
Choose folders with: roost init (or roost init --sync projects,documents).`,
	}
	cmd.AddCommand(newSyncStatusCmd(app), newSyncPauseCmd(app, true), newSyncPauseCmd(app, false),
		newSyncOffCmd(app), newSyncIDCmd(app), newSyncJoinCmd(app), newSyncNudgeCmd(app))
	return cmd
}

func newSyncStatusCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Is everything in sync? Changes waiting, conflicts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			u := ui.New(app.Out, app.In)
			if !ok {
				u.Println("Sync is set up from the laptop: run roost init there.")
				return nil
			}
			if cfg.Role != config.RoleClient {
				return folderOverview(cmd, app, u)
			}
			if len(cfg.Sync) == 0 {
				u.Println("No folders chosen. Choose some with: roost init --sync projects")
				return nil
			}
			env := newEnv(app, cfg, u)
			box := steps.BoxName(cfg)
			st, err := steps.GetSyncState(cmd.Context(), env)
			if err != nil {
				return err
			}
			u.Heading("Sync with " + box)
			for _, f := range cfg.Sync {
				u.Printf("  ~/%s\n", f)
			}
			switch {
			case !st.Connected && st.RelayHasAll():
				u.OK(fmt.Sprintf("%s is offline, but everything from here is on %s, which passes it on when %s is back", box, st.Relay, box))
			case !st.Connected:
				u.Warn(fmt.Sprintf("%s is offline: %d changes from here are waiting and sync when it's back", box, st.Waiting))
			case st.Waiting+st.Incoming > 0:
				u.Warn(fmt.Sprintf("syncing: %d to send, %d to receive", st.Waiting, st.Incoming))
			default:
				u.OK("in sync with " + box)
			}
			if st.Relay != "" {
				switch {
				case !st.RelayConnected:
					u.Warn(st.Relay + " (keeps a copy) is offline")
				case st.RelayWaiting > 0:
					u.Warn(fmt.Sprintf("%s (keeps a copy): %d changes still to send", st.Relay, st.RelayWaiting))
				default:
					u.OK(st.Relay + " (keeps a copy) has everything from here")
				}
			}
			for _, c := range st.Conflicts {
				u.Warn("conflict copy to review: ~/" + c)
			}
			return nil
		},
	}
}

func newSyncPauseCmd(app *App, pause bool) *cobra.Command {
	use, short := "resume", "Resume syncing"
	if pause {
		use, short = "pause", "Pause syncing on this machine (nothing is lost; changes wait)"
	}
	var folders []string
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := steps.SetPaused(cmd.Context(), app.Host, pause, folders); err != nil {
				return err
			}
			ui.New(app.Out, app.In).OK("sync " + map[bool]string{true: "paused", false: "running"}[pause])
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&folders, "folder", nil, "only this folder (home-relative); default: all")
	return cmd
}

func newSyncOffCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "off",
		Short: "Stop syncing on this machine. Files stay exactly where they are",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := ui.New(app.Out, app.In)
			if !u.Confirm("Stop syncing on this machine? (No files are deleted on either side.)", false) {
				return nil
			}
			ids, err := steps.StopSharing(cmd.Context(), app.Host)
			if err != nil {
				return err
			}
			if cfg, ok, _ := loadConfig(app); ok && cfg.Role == config.RoleClient {
				cfg.Sync = []string{}
				if err := config.Save(app.Host, cfg); err != nil {
					return err
				}
			}
			u.OK(fmt.Sprintf("stopped syncing %d folders; every file is still there", len(ids)))
			return nil
		},
	}
}

// newSyncIDCmd prints this machine's sync identity as JSON. The laptop runs it
// on the box over SSH while pairing.
func newSyncIDCmd(app *App) *cobra.Command {
	var (
		folders []string
		shared  bool
		noSizes bool
	)
	cmd := &cobra.Command{
		Use:    "id",
		Short:  "Print this machine's sync identity (used by roost init on the laptop)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, f := range folders {
				if err := config.SyncPath(f); err != nil {
					return err
				}
			}
			var all []string
			if shared {
				var err error
				if all, err = steps.SharedFolders(cmd.Context(), app.Host); err != nil {
					return err
				}
				if !noSizes {
					folders = append(folders, all...)
				}
			}
			id, err := steps.LocalIdentity(cmd.Context(), app.Host, folders)
			if err != nil {
				return err
			}
			id.Folders = all
			return json.NewEncoder(app.Out).Encode(id)
		},
	}
	cmd.Flags().StringSliceVar(&folders, "folder", nil, "home-relative folder to measure")
	cmd.Flags().BoolVar(&shared, "shared", false, "also list (and measure) every folder roost syncs here")
	cmd.Flags().BoolVar(&noSizes, "no-sizes", false, "with --shared: list the folders without measuring them")
	return cmd
}

// newSyncJoinCmd sets up the box's side of a pair (paused). The laptop runs it
// on the box over SSH, then `roost sync resume`.
func newSyncJoinCmd(app *App) *cobra.Command {
	var (
		peer          steps.Peer
		folders, skip []string
		add           bool
	)
	cmd := &cobra.Command{
		Use:    "join",
		Short:  "Share folders with a peer, paused (used by roost init on the laptop)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if peer.DeviceID == "" || peer.TailscaleIP == "" || peer.Name == "" || len(folders) == 0 {
				return errors.New("join needs --peer-name, --peer-id, --peer-ip and at least one --folder")
			}
			if strings.ContainsAny(peer.Name+peer.DeviceID+peer.TailscaleIP, " \t\n/") {
				return errors.New("invalid peer details")
			}
			for _, s := range append(slices.Clone(folders), skip...) {
				if err := config.SyncPath(s); err != nil {
					return err
				}
			}
			if err := steps.Share(cmd.Context(), app.Host, peer, folders, skip); err != nil {
				return err
			}
			ui.New(app.Out, app.In).OK(fmt.Sprintf("sharing %d folders with %s (paused until resumed)", len(folders), peer.Name))
			return nil
		},
	}
	cmd.Flags().StringVar(&peer.Name, "peer-name", "", "the peer's tailnet name")
	cmd.Flags().StringVar(&peer.DeviceID, "peer-id", "", "the peer's Syncthing device ID")
	cmd.Flags().StringVar(&peer.TailscaleIP, "peer-ip", "", "the peer's Tailscale IP")
	cmd.Flags().StringSliceVar(&folders, "folder", nil, "home-relative folder to share (repeatable)")
	cmd.Flags().StringSliceVar(&skip, "skip", nil, "home-relative subfolder to leave out (repeatable)")
	// --add changes nothing here (sharing always adds); it makes roost older
	// than 0.3, whose join replaced a folder's devices, refuse instead.
	cmd.Flags().BoolVar(&add, "add", false, "add the peer to folders that already sync with others (roost 0.3+)")
	return cmd
}

// autowakeEvery limits how often `sync nudge` asks the waker.
const autowakeEvery = 10 * time.Minute

func autowakeStamp(app *App) string { return filepath.Join(config.Dir(app.Host), "last-autowake") }

// newSyncNudgeCmd is what the laptop's roost-autowake timer runs every
// minute: if changes are waiting for a sleeping box (and the waker doesn't
// already hold them), ask the waker to wake it.
func newSyncNudgeCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:    "nudge",
		Short:  "Wake the box if synced changes are waiting for it (run by the autowake timer)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			cfg, ok, err := loadConfig(app)
			if err != nil || !ok || cfg.Role != config.RoleClient || len(cfg.Sync) == 0 || !hasWaker(cfg) {
				return err
			}
			st, err := steps.GetSyncState(ctx, newEnv(app, cfg, ui.New(app.Out, app.In)))
			// The waker keeps a copy and has everything: it passes it on, so
			// the box can stay asleep.
			if err != nil || st.Connected || st.Waiting == 0 || st.RelayHasAll() {
				return err
			}
			now := app.watcher().now()
			if b, err := app.Host.ReadFile(autowakeStamp(app)); err == nil {
				if last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b))); err == nil && now.Sub(last) < autowakeEvery {
					return nil
				}
			}
			if err := app.Host.WriteFile(autowakeStamp(app), []byte(now.Format(time.RFC3339)+"\n"), 0o600); err != nil {
				return err
			}
			if err := wakeBox(ctx, app, cfg); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(app.Out, "%d changes waiting; asked %s to wake %s\n", st.Waiting, wakerName(cfg), steps.BoxName(cfg))
			return nil
		},
	}
}

// doneWait limits how long `roost done` waits for the box and for the sync.
var doneWait = 5 * time.Minute

func newDoneCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "done",
		Short: "Before closing the laptop: make sure your latest work has reached the box",
		Long: `Picks up your latest changes right away, wakes the box if it's asleep (through
your waker), and waits until everything has reached it. Then it says it's safe
to close the laptop. When your waker keeps a copy (roost init --relay on it),
everything having reached the waker is enough: it passes it on to the box. If
neither can be reached, it tells you which changes are still only on this
laptop.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			u := ui.New(app.Out, app.In)
			if !ok || cfg.Role != config.RoleClient || len(cfg.Sync) == 0 {
				u.Println("Nothing to wait for: this machine doesn't sync folders with a box.")
				return nil
			}
			env := newEnv(app, cfg, u)
			box := steps.BoxName(cfg)
			if err := steps.ScanNow(ctx, env); err != nil {
				return err
			}
			w := app.watcher()
			var st steps.SyncState
			check := func() bool {
				s, err := steps.GetSyncState(ctx, env)
				if err != nil {
					return false
				}
				st = s
				return s.Connected && s.Waiting == 0 || s.RelayHasAll()
			}
			safe := func() error {
				if st.Connected && st.Waiting == 0 {
					u.OK("everything is on " + box + ". Safe to close.")
				} else {
					u.OK(fmt.Sprintf("everything is on %s, which passes it on to %s when %s is on. Safe to close.", st.Relay, box, box))
				}
				return reportConflicts(u, st)
			}
			// Give the fresh scan a moment to be counted.
			_ = w.sleep(ctx, 2*time.Second)
			if check() {
				return safe()
			}
			if !st.Connected {
				if !hasWaker(cfg) {
					u.Fail(fmt.Sprintf("%s is offline and there's no waker: %d changes are only on this laptop.", box, st.Waiting))
					return errUnhealthy
				}
				u.Println("  " + box + " is asleep; waking it through " + wakerName(cfg) + "...")
				if err := wakeBox(ctx, app, cfg); err != nil {
					u.Fail(err.Error())
					u.Fail(fmt.Sprintf("%d changes are only on this laptop. Keep it open, or try again later.", st.Waiting))
					return errUnhealthy
				}
			} else {
				u.Println(fmt.Sprintf("  sending %d changes to %s...", st.Waiting, box))
			}
			if !w.until(ctx, doneWait, check) {
				u.Fail(fmt.Sprintf("after %s, %d changes still haven't reached %s. They're safe on this laptop and will sync when both are on.", doneWait, st.Waiting, box))
				return errUnhealthy
			}
			return safe()
		},
	}
}

// folderOverview is `roost sync status` on the box or a waker that keeps a
// copy: each synced folder, how much of it is here, and which devices are
// connected.
func folderOverview(cmd *cobra.Command, app *App, u *ui.UI) error {
	rows, err := steps.Overview(cmd.Context(), app.Host)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		u.Println("No folders sync here yet. Sync is set up from the laptop: run roost init there.")
		return nil
	}
	u.Heading("Synced folders on this machine")
	for _, r := range rows {
		line := fmt.Sprintf("~/%-26s %s", r.Folder, r.Have)
		if r.Done {
			u.OK(line)
		} else {
			u.Warn(line)
		}
	}
	u.Println()
	for _, d := range rows[0].Devices {
		state := "offline"
		if d.Connected {
			state = "connected"
		}
		u.Printf("  %-12s %s\n", d.Name, state)
	}
	return nil
}

func reportConflicts(u *ui.UI, st steps.SyncState) error {
	for _, c := range st.Conflicts {
		u.Warn("conflict copy to review later: ~/" + c)
	}
	return nil
}
