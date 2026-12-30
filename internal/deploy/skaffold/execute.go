package skaffold

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/store"
)

const devAction = "dev"
const deleteAction = "delete"
const teamLabel = "bothy.dev/skaffold-run"

type session struct {
	Scope string `json:"scope"`
	Label string `json:"label"`
}

// Permissions records independent execution choices for a reviewed team pipeline.
type Permissions struct {
	Hooks, Build bool
}

// Execute delegates the selected lifecycle to Skaffold. No workspace launch,
// connection, forward or teardown operation runs for a team pipeline.
func (p *Plan) Execute(
	ctx context.Context,
	runner cluster.Runner,
	home, action string,
	opt cluster.Options,
	allow Permissions,
) error {
	file, data, err := p.target(action, opt, allow)
	if err != nil {
		return err
	}
	if len(p.Builds) > 0 && action != deleteAction {
		if err = p.localBuilder(ctx, runner, file); err != nil {
			return err
		}
	}
	key := sha256.Sum256([]byte(p.Context + "\x00" + p.Namespace))
	dir := filepath.Join(home, "skaffold")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = store.Private(dir, true); err != nil {
		return err
	}
	path := filepath.Join(dir, hex.EncodeToString(key[:]))
	lock, err := store.Lock(path+".lock", true)
	if err != nil {
		return errors.New("another team operation holds this target")
	}
	defer lock.Close()
	scope := fmt.Sprintf("%x:%x:%x", p.digest, sha256.Sum256(data), sha256.Sum256([]byte(p.dir)))
	record, err := sessionFor(path, action, scope)
	if err != nil {
		return err
	}
	if err = p.checkOwnership(ctx, runner, file, record.Label, action); err != nil {
		return err
	}
	snapshot, err := os.MkdirTemp(dir, "session-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(snapshot)
	pipeline, err := p.freeze(snapshot)
	if err != nil {
		return err
	}
	if action == "run" {
		if err = store.Save(path, record); err != nil {
			return err
		}
	}
	command := p.command(ctx, action, file, record.Label, pipeline)
	if err = runner.Run(command); err != nil {
		if action == devAction && errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	if action == deleteAction {
		return os.Remove(path)
	}
	return nil
}

// Freeze the reviewed pipeline while Skaffold watches source and manifest files.
func (p *Plan) freeze(snapshot string) (string, error) {
	if len(p.Builds) > 0 {
		// Keep user-wide registry remapping and cluster overrides out of no-push builds.
		if err := os.WriteFile(filepath.Join(snapshot, "config"), []byte("{}\n"), 0600); err != nil {
			return "", err
		}
	}
	pipeline := filepath.Join(snapshot, "skaffold.yaml")
	return pipeline, os.WriteFile(pipeline, p.raw, 0600)
}

func sessionFor(path, action, scope string) (session, error) {
	err := store.Private(path, false)
	if action != deleteAction {
		if !errors.Is(err, os.ErrNotExist) {
			return session{}, errors.New("team target already recorded, clean up the previous run first")
		}
		return session{Scope: scope, Label: rand.Text()}, nil
	}
	if err != nil {
		return session{}, errors.New("no recorded one-off run to delete")
	}
	data, err := os.ReadFile(path)
	var value session
	if err != nil || json.Unmarshal(data, &value) != nil || value.Scope != scope || value.Label == "" {
		return session{}, errors.New(
			"the team config, manifests, checkout or kubeconfig changed, review cleanup manually",
		)
	}
	return value, nil
}

func (p *Plan) checkOwnership(ctx context.Context, runner cluster.Runner, file, label, action string) error {
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, "kubectl", "--kubeconfig", file, "--context", p.Context, "-n", p.Namespace, "get")
	cmd.Args = append(cmd.Args, p.Resources...)
	cmd.Args = append(cmd.Args, "--ignore-not-found", "-o", "json")
	raw, err := runner.Output(cmd)
	if err != nil {
		return errors.New("cannot check the team target and existing resource ownership")
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	type resource struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	var result struct {
		resource

		Kind  string     `json:"kind"`
		Items []resource `json:"items"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return errors.New("cannot read team resource ownership")
	}
	if result.Kind != "List" {
		result.Items = []resource{result.resource}
	}
	for _, item := range result.Items {
		if action != deleteAction || item.Metadata.Labels[teamLabel] != label {
			return errors.New("refusing to modify an existing resource outside this Skaffold run")
		}
	}
	return nil
}

func (p *Plan) command(ctx context.Context, action, file, label, pipeline string) *exec.Cmd {
	cmd := exec.CommandContext(
		ctx,
		"skaffold",
		action,
		"--filename",
		pipeline,
		"--kubeconfig",
		file,
		"--kube-context",
		p.Context,
		"--namespace",
		p.Namespace,
		"--profile-auto-activation=false",
		"--update-check=false",
	)
	cmd.Dir = p.dir
	cmd.Env = append(cmd.Environ(), "KUBECONFIG="+file)
	if len(p.Builds) > 0 {
		cmd.Args = append(cmd.Args, "--config", filepath.Join(filepath.Dir(pipeline), "config"))
	}
	for _, name := range p.Modules {
		cmd.Args = append(cmd.Args, "--module", name)
	}
	if p.Profile != "" {
		cmd.Args = append(cmd.Args, "--profile", p.Profile)
	}
	if action != deleteAction {
		cmd.Args = append(cmd.Args, "--label", teamLabel+"="+label)
	}
	if action == devAction {
		cmd.Args = append(cmd.Args, "--port-forward=user", "--cleanup=true")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	const grace = 45 * time.Second
	cmd.WaitDelay = grace
	return cmd
}

func (p *Plan) target(action string, opt cluster.Options, allow Permissions) (string, []byte, error) {
	if !slices.Contains([]string{"run", devAction, deleteAction}, action) || opt.Context != p.Context ||
		opt.Kubeconfig == "" ||
		len(filepath.SplitList(opt.Kubeconfig)) != 1 {
		return "", nil, errors.New("supply a matching --context and a single trusted --kubeconfig")
	}
	if len(p.Hooks) > 0 && !allow.Hooks {
		return "", nil, errors.New("review the team host hooks before passing --allow-hooks")
	}
	if len(p.Builds) > 0 && action != deleteAction && !allow.Build {
		return "", nil, errors.New("review the team Dockerfiles and build contexts before passing --allow-build")
	}
	for _, key := range os.Environ() {
		if strings.HasPrefix(key, "SKAFFOLD_") {
			return "", nil, errors.New("remove Skaffold environment overrides before running a team pipeline")
		}
	}
	file, err := filepath.Abs(opt.Kubeconfig)
	if err != nil {
		return "", nil, err
	}
	if info, statErr := os.Stat(file); statErr != nil || !info.Mode().IsRegular() {
		return "", nil, errors.New("expected a regular kubeconfig file")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", nil, errors.New("cannot read trusted kubeconfig")
	}
	return file, data, nil
}
