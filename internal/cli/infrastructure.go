package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/project/config"
)

func (cmd *invocation) infrastructure(args []string, out io.Writer) error {
	var file string
	if len(args) == 2 {
		file = args[1]
	}
	review, err := config.ReviewInfrastructure(cmd.opt.File, file, cmd.apply)
	if err != nil {
		return err
	}
	if cmd.asJSON {
		return json.NewEncoder(out).Encode(review)
	}
	fmt.Fprintln(out, app.DescribeInfrastructure(review, fmt.Sprintf))
	if review.ReviewID != "" && !review.Applied {
		fmt.Fprintln(out, "Review the changes, then repeat with --apply", review.ReviewID)
	}
	return nil
}
