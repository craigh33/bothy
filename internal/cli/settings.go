package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) settingsArgs(action string, args []string) error {
	if cmd.flags.Changed("library") && cmd.library == "" {
		return errors.New("provide a library path")
	}
	if cmd.flags.Changed("apply") && cmd.apply == "" {
		return errors.New("provide the reviewed ID with --apply")
	}
	if action == actionInfra {
		if len(args) == 1 && args[0] == workspace.UndoSettings ||
			len(args) == 2 && args[0] == workspace.ImportSettings && args[1] != "" {
			return nil
		}
		return errors.New("usage: bothy infra import FILE | undo")
	}
	if len(args) == 1 && args[0] == workspace.UndoSettings && !cmd.flags.Changed("library") &&
		!cmd.flags.Changed("profile") {
		return nil
	}
	if len(args) != 2 ||
		args[0] != workspace.ExportSettings && (args[0] != workspace.ImportSettings || cmd.flags.Changed("profile")) {
		return errors.New("usage: bothy settings export NAME [--profile NAME] | import NAME | undo")
	}
	return nil
}

func (cmd *invocation) settings(home, namespace string, args []string, out io.Writer) error {
	w := workspace.Workspace{Home: home, File: cmd.opt.File}
	w.State.Environment = cmd.environment
	w.Namespace = namespace
	req := workspace.SettingsRequest{Action: args[0], Profile: cmd.opt.Profile, Library: cmd.library}
	if len(args) == 2 {
		req.Name = args[1]
	}
	review, err := w.Settings(req, cmd.apply)
	if err != nil {
		return err
	}
	if cmd.asJSON {
		return json.NewEncoder(out).Encode(review)
	}
	fmt.Fprintln(out, app.DescribeSettings(review, fmt.Sprintf))
	if len(review.Changes) > 0 && !review.Applied {
		fmt.Fprintln(out, "Review the changes, then repeat with --apply", review.ReviewID)
	}
	return nil
}

func (cmd *invocation) settingsFlags(action string) {
	cmd.flags.StringVar(&cmd.apply, "apply", "", "apply the changes identified by a previous review")
	if action == actionInfra {
		cmd.flags.Usage = func() {
			fmt.Fprintln(os.Stdout, "Usage: bothy infra import FILE | undo [options]")
			cmd.flags.PrintDefaults()
		}
		return
	}
	cmd.flags.Usage = func() {
		fmt.Fprintln(os.Stdout, "Usage: bothy settings export NAME | import NAME | undo [options]")
		fmt.Fprintln(os.Stdout, "Preview offline. Repeat with --apply REVIEW_ID to save.")
		cmd.flags.PrintDefaults()
	}

	cmd.flags.StringVar(
		&cmd.library,
		"library",
		"",
		"workspace library YAML (defaults to the Bothy config directory)",
	)

	cmd.flags.StringVar(&cmd.opt.Profile, "profile", "", "choose a profile for export")
}
