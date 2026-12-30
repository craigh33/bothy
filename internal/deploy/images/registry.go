package images

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
)

const registryLabel = "dev.bothy.build-registry"

type registryInfo struct {
	Configuration struct {
		Labels map[string]string `json:"labels"`
	} `json:"configuration"`
	Status struct {
		State    string `json:"state"`
		Networks []struct {
			Network     string `json:"network"`
			IPv4Address string `json:"ipv4Address"`
		} `json:"networks"`
	} `json:"status"`
}

// StartRegistry starts or verifies the local registry used by Apple Container.
func StartRegistry(s *cluster.Target) error {
	ctx := context.Background()
	data, err := exec.CommandContext(ctx, "container", "inspect", cluster.RegistryName).Output()
	if err != nil {
		if err = createRegistry(ctx, s); err != nil {
			return err
		}
		data, err = exec.CommandContext(ctx, "container", "inspect", cluster.RegistryName).Output()
		if err != nil {
			return err
		}
	}
	var info []registryInfo
	if err = json.Unmarshal(data, &info); err != nil {
		return err
	}
	if len(info) != 1 || info[0].Configuration.Labels[registryLabel] != s.Registry {
		return errors.New("another container owns the Bothy registry name")
	}
	if info[0].Status.State != "running" {
		if err = command.Run(exec.CommandContext(ctx, "container", "start", cluster.RegistryName)); err != nil {
			return err
		}
	}
	client := http.Client{Timeout: time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+s.Registry+"/v2/", nil)
	if err != nil {
		return err
	}
	for range 20 {
		resp, e := client.Do(req)
		if e == nil {
			_ = resp.Body.Close()
			if resp.StatusCode/100 == 2 {
				return nil
			}
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("registry not ready at %s", s.Registry)
}

func createRegistry(ctx context.Context, s *cluster.Target) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	cache := filepath.Join(home, "Library/Caches/Bothy/registry")
	if err = os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	cfg := filepath.Join(s.Root, "deployments/assets/zot")
	create := exec.CommandContext(ctx, "container", "create", "--name", cluster.RegistryName)
	create.Args = append(create.Args,
		"--label", registryLabel+"="+s.Registry,
		"--cpus", "1", "--memory", "512m",
		"--volume", cfg+":/etc/bothy:ro",
		"--volume", cache+":/var/lib/zot",
		"--publish", s.Registry+":5000",
		"ghcr.io/project-zot/zot-linux-arm64:v2.1.23", "serve", "/etc/bothy/config.json",
	)
	return command.Run(create)
}

func registryIP(ctx context.Context) (string, error) {
	data, err := command.Output(exec.CommandContext(ctx, "container", "inspect", cluster.RegistryName))
	if err != nil {
		return "", err
	}
	var info []registryInfo
	if err = json.Unmarshal([]byte(data), &info); err != nil {
		return "", err
	}
	ip := ""
	for _, r := range info {
		for _, nw := range r.Status.Networks {
			if nw.Network == "default" {
				ip, _, _ = strings.Cut(nw.IPv4Address, "/")
			}
		}
	}
	if net.ParseIP(ip) == nil {
		return "", errors.New("could not determine registry address")
	}
	return ip, nil
}
