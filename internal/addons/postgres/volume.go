package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	majorLabel  = "bothy.dev/postgres-major"
	customLabel = "bothy.dev/postgres-custom"
)

// Volume selects a compatible overlay without changing any existing claim.
func Volume(target *cluster.Target, current, legacy string) (string, error) {
	const format = `jsonpath={.metadata.name}:{.metadata.labels.bothy\.dev/postgres-major}:{.metadata.labels.bothy\.dev/postgres-custom}`
	claim, err := target.Commands.Output(target.Kube("get", "pvc", "postgres-data", "--ignore-not-found", "-o", format))
	if err != nil {
		return "", err
	}
	metadata, ok := strings.CutPrefix(claim, "postgres-data:")
	major, custom, _ := strings.Cut(metadata, ":")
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
	stock := image == "postgres:"+server+"-alpine"
	if claim == "" {
		if err = createClaim(target, server, !stock); err != nil {
			return "", err
		}
		return current, nil
	}
	// Custom images can provide extensions and collations absent from Alpine.
	if stock && (custom == "true" || disk != "" && disk != major && disk != server) {
		return "", errors.New(
			"postgres-data was initialized with a different image: restore the original PostgreSQL image override or restore a snapshot into a new environment",
		)
	}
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
	// Capture the result in the Pod status even if the command finishes before kubectl can attach.
	script := `exec > /dev/termination-log
postgres --version
`
	if existing {
		script += `cd /volume
if [ -e pgdata ]; then cat pgdata/PG_VERSION; else echo empty; fi`
	} else {
		script += "echo empty"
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
	if _, err = target.Commands.Output(target.Kube("run", name, "--image="+image, "--overrides="+string(overrides),
		"--restart=Never")); err != nil {
		return "", "", err
	}
	pod := "pod/" + name
	terminated := fmt.Sprintf(`.status.containerStatuses[?(@.name=="%s")].state.terminated`, name)
	exitCode := "{" + terminated + ".exitCode}"
	format := "jsonpath=" + exitCode + `{"\n"}{` + terminated + ".message}"
	out, waitErr := target.Commands.Output(
		target.Kube("wait", pod, "--for=jsonpath="+exitCode, "--timeout=180s", "-o", format),
	)
	_, deleteErr := target.Commands.Output(target.Kube("delete", pod, "--ignore-not-found", "--timeout=60s"))
	if err = errors.Join(waitErr, deleteErr); err != nil {
		return "", "", err
	}
	code, message, _ := strings.Cut(out, "\n")
	if code != "0" {
		return "", "", errors.New("PostgreSQL version probe failed")
	}
	if message == "" {
		return "", "", errors.New("missing PostgreSQL version probe result")
	}
	match := regexp.MustCompile(`^postgres \(PostgreSQL\) ([1-9][0-9]+)[^\n]*\n(empty|[1-9][0-9]+)$`).
		FindStringSubmatch(message)
	if match == nil {
		return "", "", errors.New("cannot verify server version or PG_VERSION")
	}
	if match[2] == "empty" {
		return match[1], "", nil
	}
	return match[1], match[2], nil
}

func createClaim(target *cluster.Target, major string, custom bool) error {
	pvc, err := manifest.Claim(target.Root, config.Postgres, target.Backend == cluster.Existing)
	if err != nil {
		return err
	}
	metadata, ok := pvc["metadata"].(map[string]any)
	if !ok {
		return errors.New("missing PostgreSQL claim metadata")
	}
	labels := map[string]string{majorLabel: major}
	if custom {
		labels[customLabel] = "true"
	}
	metadata["labels"] = labels
	data, err := json.Marshal(pvc)
	if err != nil {
		return err
	}
	cmd := target.Kube("create", "-f", "-")
	cmd.Stdin = bytes.NewReader(data)
	return target.Commands.Run(cmd)
}
