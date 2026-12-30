package cli

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/craigh33/bothy/internal/workspace/approval"
)

func (cmd *invocation) trustArgs(args []string) error {
	if len(args) != 1 || !slices.Contains([]string{actionStatus, "grant", "revoke"}, args[0]) ||
		cmd.asJSON && args[0] != actionStatus {
		return errors.New("usage: bothy trust status [--json] | grant | revoke")
	}
	return nil
}

func (cmd *invocation) trust(home, namespace, action string) error {
	records, err := approval.Local()
	if err != nil {
		return err
	}
	if action == "revoke" {
		source, _, sourceErr := approval.Identify(cmd.opt.File)
		if sourceErr != nil {
			return sourceErr
		}
		if err = records.Revoke(source); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "Approval revoked for this project and its linked worktrees.")
		return nil
	}
	review, err := records.Inspect(home, cmd.environment, namespace, cmd.opt, cmd.target)
	if err != nil {
		return err
	}
	if cmd.asJSON {
		return json.NewEncoder(os.Stdout).Encode(review)
	}
	if action == actionStatus {
		if review.Previous != nil {
			fmt.Fprintln(os.Stdout, "Previous approval\n"+review.Previous.Describe())
		}
		fmt.Fprintln(os.Stdout, "Current request\n"+review.Current.Describe())
		if review.Approved {
			fmt.Fprintln(os.Stdout, "Approved")
		} else {
			fmt.Fprintln(os.Stdout, "Review required:", review.Reason)
		}
		return nil
	}
	if err = review.Current.Eligible(); err != nil {
		return err
	}
	if err = confirmTrust(review.Current); err != nil {
		return err
	}
	again, err := records.Inspect(home, cmd.environment, namespace, cmd.opt, cmd.target)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(again.Current, review.Current) {
		return errors.New("request changed during review, inspect the project again")
	}
	if err = records.Grant(review.Current); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Approved for this source and matching worktrees.")
	return nil
}

func confirmTrust(req approval.Request) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("grant requires a developer terminal without redirection")
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return errors.New("grant requires a controlling terminal")
	}
	defer func() { _ = tty.Close() }()
	fmt.Fprintln(tty, req.Describe())
	fmt.Fprintln(tty, "Approval covers matching worktrees. Builds and hooks can execute project code.")
	const length = 6
	code := rand.Text()[:length]
	fmt.Fprintf(tty, "Type %s to approve: ", code)
	line, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != code {
		return errors.New("approval cancelled")
	}
	return nil
}
