package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/steps"
	"github.com/cemolmez/roost/internal/ui"
)

func newOpenCmd(app *App) *cobra.Command {
	var (
		o    steps.OpenOptions
		list bool
	)
	cmd := &cobra.Command{
		Use:   "open <folder>",
		Short: "Start Claude inside a project folder, with Remote Control (on the box)",
		Long: `Starts a Claude session that lives inside the folder, so that project's
CLAUDE.md, settings and chat history apply, and makes it appear in your Claude
app (Code → the session named after the folder). A missing folder is created.

From your phone you don't type this: ask the navigator session in the Claude
app ("open JokerSoftWorkSpace", "continue my last chat in nermoWorkSpace") and
it runs roost open for you.

  roost open ~/JokerSoftWorkSpace             new session there
  roost open ~/JokerSoftWorkSpace --continue  pick up the last chat there
  roost open ~/JokerSoftWorkSpace --list      that folder's recent chats
  roost open ~/JokerSoftWorkSpace --resume ID resume one of them`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			if ok && cfg.Role != config.RoleBox {
				return errors.New("roost open runs on the box. From your phone, ask the navigator in the Claude app")
			}
			if o.Continue && o.Resume != "" {
				return errors.New("use --continue or --resume, not both")
			}
			dir, err := steps.ResolveFolder(app.Host, args[0])
			if err != nil {
				return err
			}
			u := ui.New(app.Out, app.In)
			env := newEnv(app, cfg, u)
			shown := steps.UnderHome(app.Host, dir)

			if list {
				sessions, err := steps.FolderSessions(cmd.Context(), env, dir, 10)
				if err != nil {
					return err
				}
				if len(sessions) == 0 {
					u.Println("No chats in " + shown + " yet.")
					return nil
				}
				u.Println("Recent chats in " + shown + " (resume with: roost open " + shown + " --resume <id>):")
				now := app.watcher().now()
				for _, s := range sessions {
					u.Printf("  %s  %-12s %q\n", s.ID, when(now, s.Updated), s.First)
				}
				return nil
			}

			name, err := steps.OpenSession(cmd.Context(), env, dir, o)
			switch {
			case errors.Is(err, steps.ErrNotTrusted):
				u.Warn("Claude hasn't opened " + shown + " before, so it asks whether to trust it.")
				u.Hint("Sessions there can read, edit and run files. If you trust it, run again with --trust.")
				return errUnhealthy
			case errors.Is(err, steps.ErrOpenExited) && o.Continue:
				return fmt.Errorf("there's no earlier chat in %s to continue; start a new one without --continue", shown)
			case errors.Is(err, steps.ErrOpenExited):
				return fmt.Errorf("claude stopped right away in %s; see: roost rc attach", shown)
			case err != nil:
				return err
			}
			u.OK("Claude is running in " + shown + " with Remote Control.")
			u.Hint("In the Claude app: Code → open the session \"" + name + "\" (it appears within a few seconds).")
			return nil
		},
	}
	cmd.Flags().BoolVar(&o.Continue, "continue", false, "continue the most recent chat in the folder")
	cmd.Flags().StringVar(&o.Resume, "resume", "", "resume this chat (IDs from --list)")
	cmd.Flags().BoolVar(&list, "list", false, "list the folder's recent chats instead of starting one")
	cmd.Flags().BoolVar(&o.Trust, "trust", false, "answer Claude's first-time \"trust this folder?\" with yes (only after the user agreed)")
	return cmd
}

// when formats a chat's last change relative to now.
func when(now, t time.Time) string {
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return "today " + t.Format("15:04")
	case now.Sub(t) < 48*time.Hour && now.AddDate(0, 0, -1).Day() == d2:
		return "yesterday"
	}
	return t.Format("Jan 2")
}
