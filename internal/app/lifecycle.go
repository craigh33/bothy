package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/craigh33/bothy/internal/workspace"
)

// Transition runs a confirmed action in a private process. A dev session
// reports startup through the reply pipe and outlives the client.
func (c Client) Transition(change workspace.Transition) error {
	if !filepath.IsAbs(c.Binary) {
		return errors.New("expected an absolute path to the Bothy executable")
	}
	change.ReviewID = change.State.ReviewID
	request, err := json.Marshal(change)
	if err != nil {
		return err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	// #nosec G204 -- The host sets Binary at startup, independent of form input and project settings.
	cmd := exec.CommandContext(context.Background(), c.Binary, "_workspace")
	if c.Home != "" {
		cmd.Env = append(cmd.Environ(), "BOTHY_HOME="+c.Home)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = bytes.NewReader(request)
	cmd.ExtraFiles = []*os.File{writer}
	err = cmd.Start()
	_ = writer.Close()
	if err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	var message string
	if err = json.NewDecoder(reader).Decode(&message); err != nil {
		return errors.New("workspace command exited without reporting its status")
	}
	if message != "" {
		return errors.New(message)
	}
	return nil
}
