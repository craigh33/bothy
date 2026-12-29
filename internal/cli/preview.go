package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/config"
)

func (cmd *invocation) preview(project string, out io.Writer) error {
	p, err := app.ReadPreview(cmd.opt.File, project)
	if err != nil {
		return err
	}
	now := time.Now()
	if cmd.asJSON {
		var expired *bool
		if p.ExpiresAt != "" {
			isExpired := p.Expired(now)
			expired = &isExpired
		}
		return json.NewEncoder(out).Encode(struct {
			config.Preview

			SchemaVersion int    `json:"schemaVersion"`
			Project       string `json:"project"`
			Source        string `json:"source"`
			Verified      bool   `json:"verified"`
			Expired       *bool  `json:"expired"`
		}{Preview: p, SchemaVersion: 1, Project: project, Source: "configuration", Expired: expired})
	}
	_, err = fmt.Fprintln(out, strings.Join(app.PreviewLines(p, now, fmt.Sprintf), "\n"))
	return err
}
