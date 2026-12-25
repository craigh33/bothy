package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/config"
)

const majorLabel = "bothy.dev/postgres-major"

// Volume selects a compatible overlay without changing any existing claim.
func Volume(target *cluster.Target, current, legacy string) (string, error) {
	const format = `jsonpath={.metadata.name}:{.metadata.labels.bothy\.dev/postgres-major}`
	claim, err := target.Commands.Output(target.Kube("get", "pvc", "postgres-data", "--ignore-not-found", "-o", format))
	if err != nil {
		return "", err
	}
	major, ok := strings.CutPrefix(claim, "postgres-data:")
	switch {
	case claim == "":
		major = ""
	case !ok:
		return "", fmt.Errorf("invalid PostgreSQL claim %q", claim)
	case major == "":
		major = "16"
	}
	image, err := serverImage(target, current)
	if err != nil {
		return "", err
	}
	server, disk, err := versions(target, image, claim != "")
	if err != nil {
		return "", fmt.Errorf("check PostgreSQL image %s and volume: %w", image, err)
	}
	if claim == "" {
		if err = createClaim(target, server); err != nil {
			return "", err
		}
		return current, nil
	}
	// Earlier releases labelled new claims 19 even when an override initialized 16.
	if disk != "" {
		major = disk
	}
	if server == major {
		return current, nil
	}
	if major == "16" {
		fallback, err := serverImage(target, legacy)
		if err != nil {
			return "", err
		}
		if fallback == "postgres:16-alpine" {
			return legacy, nil
		}
	}
	return "", fmt.Errorf(
		"postgres-data requires PostgreSQL %s, but %s runs %s: choose a matching image or restore a snapshot into a new environment",
		major,
		image,
		server,
	)
}

func serverImage(target *cluster.Target, overlay string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "kubectl", "kustomize")
	cmd.Args = append(cmd.Args, filepath.Join(target.Out, "addons", overlay))
	data, err := target.Commands.Output(cmd)
	if err != nil {
		return "", err
	}
	decoder := yaml.NewDecoder(strings.NewReader(data))
	for {
		var resource struct {
			Kind     string
			Metadata struct{ Name string }
			Spec     struct {
				Template struct {
					Spec struct {
						Containers []struct{ Name, Image string }
					}
				}
			}
		}
		err = decoder.Decode(&resource)
		if errors.Is(err, io.EOF) {
			return "", errors.New("missing postgres container in deployment/postgres")
		}
		if err != nil {
			return "", err
		}
		if resource.Kind == "Deployment" && resource.Metadata.Name == config.Postgres {
			for _, c := range resource.Spec.Template.Spec.Containers {
				if c.Name == config.Postgres && c.Image != "" {
					return c.Image, nil
				}
			}
		}
	}
}

// Check the actual binary, including digest-pinned images. Never invoke the
// image entrypoint or give the probe write access to an existing database.
func versions(target *cluster.Target, image string, existing bool) (string, string, error) {
	const nameKey = "name"
	name := "bothy-pg-" + strings.ToLower(rand.Text()[:10])
	script := `postgres --version
echo empty`
	if existing {
		script = `postgres --version
cd /volume
if [ -e pgdata ]; then cat pgdata/PG_VERSION; else echo empty; fi`
	}
	container := map[string]any{nameKey: name, "image": image, "command": []string{"sh", "-ec", script}}
	spec := map[string]any{"automountServiceAccountToken": false, "containers": []any{container}}
	if existing {
		spec["volumes"] = []any{map[string]any{nameKey: "data", "persistentVolumeClaim": map[string]any{
			"claimName": "postgres-data", "readOnly": true,
		}}}
		container["volumeMounts"] = []any{map[string]any{nameKey: "data", "mountPath": "/volume", "readOnly": true}}
	}
	overrides, err := json.Marshal(map[string]any{"apiVersion": "v1", "spec": spec})
	if err != nil {
		return "", "", err
	}
	out, err := target.Commands.Output(target.Kube("run", name, "--image="+image, "--overrides="+string(overrides),
		"--restart=Never", "--attach", "--rm", "--quiet", "--pod-running-timeout=180s"))
	if err != nil {
		return "", "", err
	}
	match := regexp.MustCompile(`(?m)^postgres \(PostgreSQL\) ([1-9][0-9]+)[^\n]*\n(empty|[1-9][0-9]+)$`).
		FindStringSubmatch(out)
	if match == nil {
		return "", "", errors.New("cannot verify server version or PG_VERSION")
	}
	if match[2] == "empty" {
		return match[1], "", nil
	}
	return match[1], match[2], nil
}

func createClaim(target *cluster.Target, major string) error {
	path := filepath.Join(target.Root, deployments.LocalOverlay, config.Postgres, "resources/pvc.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var pvc map[string]any
	if err = yaml.Unmarshal(data, &pvc); err != nil {
		return err
	}
	metadata, ok := pvc["metadata"].(map[string]any)
	if !ok {
		return errors.New("missing PostgreSQL claim metadata")
	}
	metadata["labels"] = map[string]string{majorLabel: major}
	data, err = json.Marshal(pvc)
	if err != nil {
		return err
	}
	cmd := target.Kube("create", "-f", "-")
	cmd.Stdin = bytes.NewReader(data)
	return target.Commands.Run(cmd)
}
