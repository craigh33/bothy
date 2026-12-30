package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/craigh33/bothy/internal/app/sharing"
	"github.com/craigh33/bothy/internal/project/config"
)

type previewReport struct {
	config.Preview

	SchemaVersion int             `json:"schemaVersion"`
	Project       string          `json:"project"`
	Source        string          `json:"source"`
	Verified      bool            `json:"verified"`
	Expired       *bool           `json:"expired"`
	Actions       sharing.Actions `json:"actions"`
	Outcome       string          `json:"outcome"`
}

func (cmd *invocation) preview(project string, out io.Writer) error {
	if cmd.sharePreview {
		broker := sharing.Platform()
		if !cmd.asJSON &&
			(!term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd()))) {
			return errors.New("sharing requires an interactive terminal, use --share --json for review only")
		}
		return cmd.share(context.Background(), broker, project, os.Stdin, out)
	}
	p, err := sharing.Read(cmd.opt.File, project)
	now := time.Now()
	report := previewReport{
		Preview:       p,
		SchemaVersion: 1,
		Project:       project,
		Source:        "configuration",
		Actions:       sharing.ActionsFor(p, now),
		Outcome:       "configured",
	}
	if p.ExpiresAt != "" {
		expired := p.Expired(now)
		report.Expired = &expired
	}
	if err != nil {
		report.Outcome = "unavailable"
		if !errors.Is(err, sharing.ErrMissing) {
			report.Actions.Share = false
			report.Actions.ShareReason = "invalid_project"
		}
	}
	if cmd.asJSON {
		return errors.Join(err, json.NewEncoder(out).Encode(report))
	}
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintln(out, strings.Join(sharing.Lines(p, now, fmt.Sprintf), "\n")); err != nil {
		return err
	}
	if !cmd.openPreview {
		return nil
	}
	if !report.Actions.Open {
		return errors.New("this team preview has expired")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("--open requires an interactive terminal")
	}
	if err = confirmPreview(os.Stdin, out); err != nil {
		return err
	}
	return sharing.Open(context.Background(), cmd.opt.File, project, p)
}

func confirmPreview(in io.Reader, out io.Writer) error {
	if _, err := fmt.Fprint(out, "Open this team preview in your browser? [y/N] "); err != nil {
		return err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil || !strings.EqualFold(strings.TrimSpace(answer), "y") {
		return errors.New("open cancelled")
	}
	return nil
}

func (cmd *invocation) share(
	ctx context.Context,
	broker sharing.Broker,
	project string,
	in io.Reader,
	out io.Writer,
) error {
	intent, err := broker.Request(ctx, cmd.opt.File, project)
	if cmd.asJSON {
		report := struct {
			sharing.ShareDetails

			SchemaVersion        int             `json:"schemaVersion"`
			Source               string          `json:"source"`
			Outcome              string          `json:"outcome"`
			ConfirmationRequired bool            `json:"confirmationRequired"`
			Published            bool            `json:"published"`
			Actions              sharing.Actions `json:"actions"`
		}{SchemaVersion: 1, Source: "platform", Outcome: "denied"}
		report.Project = project
		switch {
		case err == nil:
			report.ShareDetails = intent.Details()
			report.Outcome = "review"
			report.Actions.Share = true
			report.ConfirmationRequired = true
		case errors.Is(err, sharing.ErrCancelled):
			report.Outcome = "cancelled"
		case !broker.Enabled():
			report.Actions.ShareReason = "platform_unavailable"
		default:
			report.Actions.ShareReason = "denied"
		}
		return errors.Join(err, json.NewEncoder(out).Encode(report))
	}
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintln(out, strings.Join(intent.Lines(fmt.Sprintf), "\n")); err != nil {
		return err
	}
	token := "share " + project
	if _, err = fmt.Fprintf(out, "Type %q to publish this temporary preview: ", token); err != nil {
		return err
	}
	answer, readErr := bufio.NewReader(in).ReadString('\n')
	address, err := intent.Confirm(ctx, readErr == nil && strings.TrimSpace(answer) == token)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Published", address)
	return err
}
