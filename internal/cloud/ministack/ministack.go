// Package ministack provisions emulated AWS services and stages local Lambda artifacts.
package ministack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/host/store"
	"github.com/craigh33/bothy/internal/project/config"
)

type object = map[string]any

// StatePath returns the last deployed function inventory for this namespace.
func StatePath(s *cluster.Target) string {
	key := s.Cluster
	if s.Backend == cluster.Existing {
		key = s.ClusterID
	}
	return filepath.Join(s.Dir, s.Backend+"-"+key+"-"+s.Namespace+"-functions.json")
}

const region = "eu-west-1"

// Client is the loopback endpoint of a forwarded emulator.
type Client string

func arn(service, name string) string {
	return "arn:aws:" + service + ":" + region + ":000000000000:" + name
}

// Call executes the AWS CLI against the emulator with isolated credentials.
func (api Client) Call(result any, args ...string) error {
	if len(args) < 2 {
		return errors.New("expected AWS service and operation")
	}
	const timeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "aws")
	cmd.Args = append(cmd.Args, "--endpoint-url", string(api), "--region", region, "--output", "json")
	cmd.Args = append(cmd.Args, args...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "AWS_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(
		cmd.Env,
		"AWS_REGION="+region,
		"AWS_ACCESS_KEY_ID=test",
		"AWS_SECRET_ACCESS_KEY=test",
		"AWS_PAGER=",
		"AWS_CONFIG_FILE="+os.DevNull,
		"AWS_SHARED_CREDENTIALS_FILE="+os.DevNull,
		"AWS_EC2_METADATA_DISABLED=true",
		"NO_PROXY=127.0.0.1",
		"no_proxy=127.0.0.1",
	)
	b, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			msg := strings.TrimSpace(string(exit.Stderr))
			for _, code := range []string{"404", "NoSuchBucket", "NotFound", "NotFoundException", "ResourceNotFoundException"} {
				if strings.Contains(msg, "("+code+")") {
					return fmt.Errorf("%s %s: %w", args[0], args[1], os.ErrNotExist)
				}
			}
			return fmt.Errorf("%s %s: %s", args[0], args[1], msg)
		}
		return err
	}
	if result == nil {
		return nil
	}
	// AWS CLI prints nothing for a bucket without notification rules.
	if args[0] == "s3api" && args[1] == "get-bucket-notification-configuration" &&
		len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, result); err != nil {
		return fmt.Errorf("%s %s: %w", args[0], args[1], err)
	}
	return nil
}

// Apply stages artifacts or reconciles emulated services and functions.
func Apply(s *cluster.Target, aws config.AWSConfig, functions map[string]config.Function, action string) error {
	if err := command.Run(s.Kube("rollout", "status", "deployment/ministack", "--timeout=300s")); err != nil {
		return err
	}
	endpoint, stop, err := s.Tunnel("ministack", "4566")
	if err != nil {
		return err
	}
	defer stop()
	api := Client(endpoint)
	if action == "aws-services" {
		return api.resources(aws, functions)
	}
	dir, err := os.MkdirTemp("", "bothy-lambda-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	if action == "stage" {
		return api.stage(s.Out, dir, functions)
	}
	previous := map[string]config.Function{}
	if b, e := os.ReadFile(StatePath(s)); e == nil {
		if err = json.Unmarshal(b, &previous); err != nil {
			return err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	archive := filepath.Join(dir, "proxy.zip")
	if err := writeProxy(archive); err != nil {
		return err
	}
	if err = api.functions(functions, previous, archive); err != nil {
		return err
	}
	return store.Save(StatePath(s), functions)
}

func (api Client) stage(out, dir string, functions map[string]config.Function) error {
	for name, f := range functions {
		if f.Artifact == nil {
			continue
		}
		file, err := download(*f.Artifact, filepath.Join(dir, name+".zip"))
		if err != nil {
			return err
		}
		version, err := versionFor(file, f.Architecture)
		if err != nil {
			return err
		}
		if err = api.Call(
			nil,
			"s3",
			"cp",
			file,
			"s3://"+f.ArtifactBucket()+"/"+name+"/"+version+".zip",
			"--only-show-errors",
		); err != nil {
			return err
		}
		if err = manifest.Resolve(filepath.Join(out, "apps", name), "", version); err != nil {
			return err
		}
	}
	return nil
}

func writeProxy(archive string) error {
	file, err := os.Create(archive)
	if err != nil {
		return err
	}
	z := zip.NewWriter(file)
	entry, err := z.Create("bootstrap")
	if err == nil {
		_, err = entry.Write([]byte("MiniStack proxy"))
	}
	return errors.Join(err, z.Close(), file.Close())
}
