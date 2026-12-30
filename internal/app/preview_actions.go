package app

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
)

// ShareUnavailable is the visible boundary between a supplied link and platform access.
const ShareUnavailable = "Share disabled · Trusted preview platform required"

// PreviewActions describes client affordances. Open requires user confirmation
// and gives no assurance that the remote server will grant the visitor access.
type PreviewActions struct {
	Open        bool   `json:"open"`
	Share       bool   `json:"share"`
	ShareReason string `json:"shareReason,omitempty"`
}

// PreviewActionsFor never uses a project declaration as authority to publish a route.
func PreviewActionsFor(p config.Preview, now time.Time) PreviewActions {
	actions := PreviewActions{Open: p.URL != "" && !p.Expired(now), Share: PlatformPreviews().Enabled()}
	if !actions.Share {
		actions.ShareReason = "platform_unavailable"
	}
	return actions
}

// PreviewUnchanged rechecks the exact URL and metadata after confirmation.
func PreviewUnchanged(file, project string, reviewed config.Preview, now time.Time) bool {
	current, err := ReadPreview(file, project)
	return err == nil && current == reviewed && PreviewActionsFor(current, now).Open
}

// OpenPreview opens a confirmed team link from a terminal. Desktop uses its
// toolkit's browser API after the same check.
func OpenPreview(ctx context.Context, file, project string, reviewed config.Preview) error {
	if !PreviewUnchanged(file, project, reviewed, time.Now()) {
		return errors.New("preview changed or expired, review the link again")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/open")
	case "linux":
		cmd = exec.CommandContext(ctx, "/usr/bin/xdg-open")
	default:
		return errors.New("open the configured HTTPS address in your browser")
	}
	cmd.Args = append(cmd.Args, reviewed.URL)
	return cmd.Run()
}
