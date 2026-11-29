package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
		newSyncOffCmd(app), newSyncIDCmd(app), newSyncJoinCmd(app))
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
			if !ok || cfg.Role != config.RoleClient {
				u.Println("Sync is set up from the laptop: run roost init there.")
				return nil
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
			case !st.Connected:
				u.Warn(fmt.Sprintf("%s is offline: %d changes from here are waiting and sync when it's back", box, st.Waiting))
			case st.Waiting+st.Incoming > 0:
				u.Warn(fmt.Sprintf("syncing: %d to send, %d to receive", st.Waiting, st.Incoming))
			default:
				u.OK("in sync with " + box)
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
	var folders []string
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
			id, err := steps.LocalIdentity(cmd.Context(), app.Host, folders)
			if err != nil {
				return err
			}
			return json.NewEncoder(app.Out).Encode(id)
		},
	}
	cmd.Flags().StringSliceVar(&folders, "folder", nil, "home-relative folder to measure")
	return cmd
}

// newSyncJoinCmd sets up the box's side of a pair (paused). The laptop runs it
// on the box over SSH, then `roost sync resume`.
func newSyncJoinCmd(app *App) *cobra.Command {
	var (
		peer    steps.Peer
		folders []string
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
			if err := steps.Share(cmd.Context(), app.Host, peer, folders); err != nil {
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
	return cmd
}
