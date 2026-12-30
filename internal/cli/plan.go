package cli

import (
	"io"

	"github.com/craigh33/bothy/internal/cli/output"
	"github.com/craigh33/bothy/internal/workspace"
)

func (cmd *invocation) plan(home, namespace string, out io.Writer) error {
	plan, err := workspace.Preview(home, cmd.environment, namespace, cmd.opt, cmd.target)
	if err != nil {
		return err
	}
	return output.Plan(out, cmd.asJSON, plan)
}
