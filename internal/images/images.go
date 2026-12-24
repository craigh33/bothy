package images

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/craigh33/bothy/internal/cluster"
	"github.com/craigh33/bothy/internal/command"
)

type object = map[string]any

// Preload identifies a published image and its target overlay.
type Preload struct {
	Platform, Dir string
	Image         map[string]string
}

type descriptor struct {
	Digest      string                            `json:"digest"`
	Size        int64                             `json:"size"`
	MediaType   string                            `json:"mediaType"`
	Annotations map[string]string                 `json:"annotations,omitempty"`
	Platform    struct{ OS, Architecture string } `json:"platform,omitempty"`
}
type index struct {
	Manifests, Variants []descriptor
	Digest              string
}

// Only rewrite the named OCI index. Repacking a large image would temporarily
// double the disk space needed for the import.
func flatten(path, digest string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	read := func(name string, out any) (int64, int64, error) {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return 0, 0, err
		}
		tr := tar.NewReader(f)
		for {
			h, err := tr.Next()
			if err != nil {
				return 0, 0, fmt.Errorf("missing OCI entry %s: %w", name, err)
			}
			if h.Name != name {
				continue
			}
			offset, err := f.Seek(0, io.SeekCurrent)
			if err != nil {
				return 0, 0, err
			}
			if h.Size > 16<<20 {
				return 0, 0, errors.New("oversized OCI metadata")
			}
			return offset, h.Size, json.NewDecoder(tr).Decode(out)
		}
	}
	var named struct{ Manifests []descriptor }
	var doc map[string]json.RawMessage
	offset, size, err := read("index.json", &doc)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(doc["manifests"], &named.Manifests); err != nil {
		return err
	}
	if len(named.Manifests) != 1 {
		return errors.New("expected one named manifest")
	}
	item := named.Manifests[0]
	if item.Digest == digest {
		return nil
	}
	var platforms index
	if _, _, err = read("blobs/"+strings.Replace(item.Digest, ":", "/", 1), &platforms); err != nil {
		return err
	}
	for _, m := range platforms.Manifests {
		if m.Digest != digest {
			continue
		}
		doc["manifests"], err = json.Marshal(
			[]object{
				{
					"mediaType": m.MediaType,
					"digest":    digest,
					"size":      m.Size,
					"annotations": map[string]string{
						"io.containerd.image.name": item.Annotations["io.containerd.image.name"],
					},
				},
			},
		)
		if err != nil {
			return err
		}
		data, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		if int64(len(data)) > size {
			return errors.New("replacement OCI index does not fit")
		}
		_, err = f.WriteAt(append(data, bytes.Repeat([]byte(" "), int(size)-len(data))...), offset)
		return err
	}
	return fmt.Errorf("archive does not contain manifest %s", digest)
}

func snapshotter(s *cluster.Target, node string) (string, error) {
	if s.Backend == "kind" {
		return "overlayfs", nil
	}
	ids, err := command.Output(s.Node(node, "ctr", "--namespace=k8s.io", "containers", "list", "--quiet"))
	if err != nil {
		return "", err
	}
	if ids == "" {
		return "", errors.New("no Kubernetes containers")
	}
	data, err := command.Output(s.Node(node, "ctr", "--namespace=k8s.io", "containers", "info", strings.Fields(ids)[0]))
	if err != nil {
		return "", err
	}
	var meta struct{ Snapshotter string }
	if err = json.Unmarshal([]byte(data), &meta); err != nil {
		return "", err
	}
	if meta.Snapshotter == "" {
		return "", errors.New("missing node snapshotter")
	}
	return meta.Snapshotter, nil
}

func importImage(s *cluster.Target, node, platform, ref, alias string) error {
	snap, err := snapshotter(s, node)
	if err != nil {
		return err
	}
	check := ref
	if alias != "" {
		check = alias
	}
	if !strings.Contains(check, "/") {
		check = "docker.io/library/" + check
	}
	if alias != "" || regexp.MustCompile("(@sha256:|:)[0-9a-f]{64}$").MatchString(check) {
		ready, e := command.Output(
			s.Node(node, "ctr", "--namespace=k8s.io", "images", "check", "--quiet", "--snapshotter="+snap, "name=="+check),
		)
		if e == nil && ready == check {
			return nil
		}
	}
	dir, err := os.MkdirTemp("", "bothy-image-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	if s.Native && alias == "" {
		if !strings.HasPrefix(ref, s.Registry+"/") {
			return fmt.Errorf("expected a registry image, got %s", ref)
		}
		data, err := command.Output(exec.Command("container", "inspect", cluster.RegistryName))
		if err != nil {
			return err
		}
		var info []registryInfo
		if err = json.Unmarshal([]byte(data), &info); err != nil {
			return err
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
			return errors.New("could not determine registry address")
		}
		remote, err := command.Output(s.Node(node, "mktemp", "-d", "/var/tmp/bothy-hosts.XXXXXX"))
		if err != nil {
			return err
		}
		if !strings.HasPrefix(remote, "/var/tmp/bothy-hosts.") {
			return errors.New("unexpected temporary path")
		}
		defer func() {
			if err := s.Node(node, "rm", "-rf", "--", remote).Run(); err != nil {
				fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
			}
		}()
		if err = command.Run(s.Node(node, "mkdir", remote+"/"+s.Registry)); err != nil {
			return err
		}
		cmd := exec.Command("container", "exec", "-i", node, "tee", remote+"/"+s.Registry+"/hosts.toml")
		cmd.Stdin = strings.NewReader(fmt.Sprintf("server = \"http://%s:5000\"\n", ip))
		if _, err = command.Output(cmd); err != nil {
			return err
		}
		return command.Run(
			s.Node(
				node,
				"ctr",
				"--namespace=k8s.io",
				"images",
				"pull",
				"--local",
				"--hosts-dir",
				remote,
				"--platform",
				platform,
				"--snapshotter",
				snap,
				ref,
			),
		)
	}
	importer := []string{"ctr", "--namespace=k8s.io", "images", "import", "--platform", platform, "--snapshotter=" + snap}
	if alias != "" {
		importer = append(importer, "--digests")
	}
	if s.Backend == "apple" {
		tool := "docker"
		if s.Native {
			tool = "container"
		}
		file := filepath.Join(dir, "image.tar")
		if err = command.Run(exec.Command(tool, "image", "save", "--platform", platform, "--output", file, ref)); err != nil {
			return err
		}
		if s.Native && platform == "linux/amd64" && alias != "" {
			_, digest, _ := strings.Cut(alias, "@")
			if err = flatten(file, digest); err != nil {
				return err
			}
		}
		remote, err := command.Output(s.Node(node, "mktemp", "-d", "/var/tmp/bothy-image.XXXXXX"))
		if err != nil {
			return err
		}
		if !strings.HasPrefix(remote, "/var/tmp/bothy-image.") {
			return errors.New("unexpected temporary path")
		}
		defer func() {
			if s.Node(node, "rm", "-rf", "--", remote).Run() == nil {
				cluster.ReclaimNode(node)
			}
		}()
		if err = command.Run(exec.Command("container", "cp", file, node+":"+remote+"/")); err != nil {
			return err
		}
		if err = command.Run(s.Node(node, append(importer, "--local", remote+"/image.tar")...)); err != nil {
			return err
		}
	} else {
		save := exec.Command("docker", "image", "save", "--platform", platform, ref)
		save.Stderr = os.Stderr
		pipe, err := save.StdoutPipe()
		if err != nil {
			return err
		}
		load := exec.Command("docker", append([]string{"exec", "-i", node}, append(importer, "-")...)...)
		load.Stdin = pipe
		if err = save.Start(); err != nil {
			return err
		}
		err = command.Run(load)
		err = errors.Join(err, pipe.Close())
		if err = errors.Join(err, save.Wait()); err != nil {
			return err
		}
	}
	if alias != "" && alias != ref {
		return command.Run(s.Node(node, "ctr", "--namespace=k8s.io", "images", "tag", "--force", ref, alias))
	}
	return nil
}

// PreloadImage imports an image for the target platform and returns its digest.
func PreloadImage(s *cluster.Target, item Preload) (string, error) {
	repo, digest := item.Image["newName"], item.Image["digest"]
	ref := repo + ":" + item.Image["newTag"]
	if digest != "" {
		ref = repo + "@" + digest
	}
	if s.Native || digest == "" {
		inspect := exec.Command("docker", "buildx", "imagetools", "inspect", "--format", "{{json .Manifest}}", ref)
		if s.Native {
			if err := command.Run(exec.Command("container", "image", "pull", "--platform", item.Platform, ref)); err != nil {
				return "", err
			}
			inspect = exec.Command("container", "image", "inspect", ref)
		}
		data, err := command.Output(inspect)
		if err != nil {
			return "", err
		}
		var meta index
		if s.Native {
			var all []index
			if err = json.Unmarshal([]byte(data), &all); err != nil {
				return "", err
			}
			if len(all) != 1 {
				return "", errors.New("expected one image")
			}
			meta.Manifests = all[0].Variants
		} else if err = json.Unmarshal([]byte(data), &meta); err != nil {
			return "", err
		}
		if len(meta.Manifests) == 0 {
			digest = meta.Digest
		}
		for _, d := range meta.Manifests {
			if d.Platform.OS+"/"+d.Platform.Architecture == item.Platform {
				digest = d.Digest
				break
			}
		}
	}
	if digest == "" {
		return "", fmt.Errorf("no %s manifest for %s", item.Platform, ref)
	}
	alias := repo + "@" + digest
	if !s.Native {
		if err := command.Run(exec.Command("docker", "pull", "--platform", item.Platform, alias)); err != nil {
			return "", err
		}
		if !strings.Contains(ref, "@") {
			if err := command.Run(exec.Command("docker", "tag", alias, ref)); err != nil {
				return "", err
			}
		}
	}
	nodes, err := s.Nodes()
	if err != nil {
		return "", err
	}
	for _, node := range nodes {
		if err = importImage(s, node, item.Platform, ref, alias); err != nil {
			return "", err
		}
	}
	return digest, nil
}

// Load imports built images on each node and verifies their references.
func Load(s *cluster.Target, refs map[string]string) error {
	nodes, err := s.Nodes()
	if err != nil {
		return err
	}
	for _, node := range nodes {
		platform, err := command.Output(
			s.Kube("get", "node", node, "-o", "jsonpath={.status.nodeInfo.operatingSystem}/{.status.nodeInfo.architecture}"),
		)
		if err != nil {
			return err
		}
		for name, ref := range refs {
			if ref == "" || ref == name {
				return fmt.Errorf("missing built image for %s", name)
			}
			if repo, digest, ok := strings.Cut(ref, "@"); ok && s.Native {
				if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
					ref = repo[:i] + "@" + digest
				}
			}
			if err = importImage(s, node, platform, ref, ""); err != nil {
				return err
			}
		}
	}
	return nil
}
