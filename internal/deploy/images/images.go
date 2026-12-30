package images

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
)

type object = map[string]any

// Preload identifies a published image and its target overlay.
type Preload struct {
	Platform string            `json:"Platform"`
	Dir      string            `json:"Dir"`
	Image    map[string]string `json:"Image"`
}

type descriptor struct {
	Digest      string            `json:"digest"`
	Size        int64             `json:"size"`
	MediaType   string            `json:"mediaType"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Platform    struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
	} `json:"platform"`
}

type index struct {
	Manifests []descriptor `json:"manifests"`
	Variants  []descriptor `json:"variants"`
	Digest    string       `json:"digest"`
}

func readMetadata(f *os.File, name string, out any) (int64, int64, error) {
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

// Only rewrite the named OCI index. Repacking a large image would temporarily
// double the disk space needed for the import.
func flatten(path, digest string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var manifests []descriptor
	var doc map[string]json.RawMessage
	offset, size, err := readMetadata(f, "index.json", &doc)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(doc["manifests"], &manifests); err != nil {
		return err
	}
	if len(manifests) != 1 {
		return errors.New("expected one named manifest")
	}
	item := manifests[0]
	if item.Digest == digest {
		return nil
	}
	var platforms index
	if _, _, err = readMetadata(f, "blobs/"+strings.Replace(item.Digest, ":", "/", 1), &platforms); err != nil {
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
	var meta struct {
		Snapshotter string `json:"Snapshotter"`
	}
	if err = json.Unmarshal([]byte(data), &meta); err != nil {
		return "", err
	}
	if meta.Snapshotter == "" {
		return "", errors.New("missing node snapshotter")
	}
	return meta.Snapshotter, nil
}

type nodeImport struct {
	node, platform, ref, alias, snapshotter string
}

func importImage(s *cluster.Target, node, platform, ref, alias string) error {
	snap, err := snapshotter(s, node)
	if err != nil {
		return err
	}
	image := nodeImport{node: node, platform: platform, ref: ref, alias: alias, snapshotter: snap}
	if image.ready(s) {
		return nil
	}
	ctx := context.Background()
	if s.Native && alias == "" {
		return image.pullRegistry(ctx, s)
	}
	return image.importArchive(ctx, s)
}

func (i nodeImport) ready(s *cluster.Target) bool {
	check := i.ref
	if i.alias != "" {
		check = i.alias
	}
	if !strings.Contains(check, "/") {
		check = "docker.io/library/" + check
	}
	if i.alias == "" && !regexp.MustCompile("(@sha256:|:)[0-9a-f]{64}$").MatchString(check) {
		return false
	}
	ready, err := command.Output(s.Node(i.node, "ctr", "--namespace=k8s.io", "images", "check",
		"--quiet", "--snapshotter="+i.snapshotter, "name=="+check))
	return err == nil && ready == check
}

func (i nodeImport) pullRegistry(ctx context.Context, s *cluster.Target) error {
	if !strings.HasPrefix(i.ref, s.Registry+"/") {
		return fmt.Errorf("expected a registry image, got %s", i.ref)
	}
	ip, err := registryIP(ctx)
	if err != nil {
		return err
	}
	remote, err := i.tempDir(s, "bothy-hosts.")
	if err != nil {
		return err
	}
	defer func() {
		if err := s.Node(i.node, "rm", "-rf", "--", remote).Run(); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	if err = command.Run(s.Node(i.node, "mkdir", remote+"/"+s.Registry)); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "container", "exec", "-i")
	cmd.Args = append(cmd.Args, i.node, "tee", remote+"/"+s.Registry+"/hosts.toml")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("server = \"http://%s:5000\"\n", ip))
	if _, err = command.Output(cmd); err != nil {
		return err
	}
	return command.Run(s.Node(i.node, "ctr", "--namespace=k8s.io", "images", "pull", "--local",
		"--hosts-dir", remote, platformFlag, i.platform, "--snapshotter", i.snapshotter, i.ref))
}

func (i nodeImport) tempDir(s *cluster.Target, prefix string) (string, error) {
	remote, err := command.Output(s.Node(i.node, "mktemp", "-d", "/var/tmp/"+prefix+"XXXXXX"))
	if err != nil {
		return "", err
	}
	if filepath.Clean(remote) != remote || filepath.Dir(remote) != "/var/tmp" ||
		!strings.HasPrefix(filepath.Base(remote), prefix) {
		return "", errors.New("unexpected temporary path")
	}
	return remote, nil
}

func (i nodeImport) importArchive(ctx context.Context, s *cluster.Target) error {
	importer := []string{
		"ctr",
		"--namespace=k8s.io",
		"images",
		"import",
		platformFlag,
		i.platform,
		"--snapshotter=" + i.snapshotter,
	}
	if i.alias != "" {
		importer = append(importer, "--digests")
	}
	if s.Backend != "apple" {
		if err := i.streamDocker(ctx, importer); err != nil {
			return err
		}
		return i.tag(s)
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
	file := filepath.Join(dir, "image.tar")
	if err = i.saveArchive(ctx, file, s.Native); err != nil {
		return err
	}
	remote, err := i.tempDir(s, "bothy-image.")
	if err != nil {
		return err
	}
	defer func() {
		if s.Node(i.node, "rm", "-rf", "--", remote).Run() == nil {
			s.ReclaimNode(i.node)
		}
	}()
	copyArchive := exec.CommandContext(ctx, "container", "cp")
	copyArchive.Args = append(copyArchive.Args, file, i.node+":"+remote+"/")
	if err = command.Run(copyArchive); err != nil {
		return err
	}
	if err = command.Run(s.Node(i.node, append(importer, "--local", remote+"/image.tar")...)); err != nil {
		return err
	}
	return i.tag(s)
}

func (i nodeImport) tag(s *cluster.Target) error {
	if i.alias != "" && i.alias != i.ref {
		return command.Run(s.Node(i.node, "ctr", "--namespace=k8s.io", "images", "tag", "--force", i.ref, i.alias))
	}
	return nil
}

func (i nodeImport) saveArchive(ctx context.Context, file string, native bool) error {
	var save *exec.Cmd
	if native {
		save = exec.CommandContext(ctx, "container", "image", "save")
	} else {
		save = exec.CommandContext(ctx, "docker", "image", "save")
	}
	save.Args = append(save.Args, platformFlag, i.platform, "--output", file, i.ref)
	if err := command.Run(save); err != nil {
		return err
	}
	if native && i.platform == "linux/amd64" && i.alias != "" {
		_, digest, _ := strings.Cut(i.alias, "@")
		return flatten(file, digest)
	}
	return nil
}

func (i nodeImport) streamDocker(ctx context.Context, importer []string) error {
	save := exec.CommandContext(ctx, "docker", "image", "save")
	save.Args = append(save.Args, platformFlag, i.platform, i.ref)
	save.Stderr = os.Stderr
	pipe, err := save.StdoutPipe()
	if err != nil {
		return err
	}
	load := exec.CommandContext(ctx, "docker", "exec", "-i")
	load.Args = append(load.Args, i.node)
	load.Args = append(load.Args, importer...)
	load.Args = append(load.Args, "-")
	load.Stdin = pipe
	if err = save.Start(); err != nil {
		return err
	}
	return errors.Join(command.Run(load), pipe.Close(), save.Wait())
}

func (item Preload) inspect(ctx context.Context, ref string, native bool) (index, error) {
	var inspect *exec.Cmd
	if native {
		pull := exec.CommandContext(ctx, "container", "image", "pull")
		pull.Args = append(pull.Args, platformFlag, item.Platform, ref)
		if err := command.Run(pull); err != nil {
			return index{}, err
		}
		inspect = exec.CommandContext(ctx, "container", "image", "inspect", ref)
	} else {
		inspect = exec.CommandContext(
			ctx,
			"docker",
			"buildx",
			"imagetools",
			"inspect",
			"--format",
			"{{json .Manifest}}",
			ref,
		)
	}
	data, err := command.Output(inspect)
	if err != nil {
		return index{}, err
	}
	if native {
		var all []index
		if err = json.Unmarshal([]byte(data), &all); err != nil {
			return index{}, err
		}
		if len(all) != 1 {
			return index{}, errors.New("expected one image")
		}
		return index{Manifests: all[0].Variants}, nil
	}
	var meta index
	err = json.Unmarshal([]byte(data), &meta)
	return meta, err
}

func (idx index) platformDigest(platform, fallback string) string {
	if len(idx.Manifests) == 0 {
		return idx.Digest
	}
	for _, d := range idx.Manifests {
		if d.Platform.OS+"/"+d.Platform.Architecture == platform {
			return d.Digest
		}
	}
	return fallback
}

// PreloadImage imports an image for the target platform and returns its digest.
func PreloadImage(s *cluster.Target, item Preload) (string, error) {
	if s.Backend == cluster.Existing {
		return "", errors.New("node image preloading requires a Bothy-managed cluster")
	}
	ctx := context.Background()
	repo, digest := item.Image["newName"], item.Image["digest"]
	ref := repo + ":" + item.Image["newTag"]
	if digest != "" {
		ref = repo + "@" + digest
	}
	if s.Native || digest == "" {
		meta, err := item.inspect(ctx, ref, s.Native)
		if err != nil {
			return "", err
		}
		digest = meta.platformDigest(item.Platform, digest)
	}
	if digest == "" {
		return "", fmt.Errorf("no %s manifest for %s", item.Platform, ref)
	}
	alias := repo + "@" + digest
	if !s.Native {
		pull := exec.CommandContext(ctx, "docker", "pull")
		pull.Args = append(pull.Args, platformFlag, item.Platform, alias)
		if err := command.Run(pull); err != nil {
			return "", err
		}
		if !strings.Contains(ref, "@") {
			if err := command.Run(exec.CommandContext(ctx, "docker", "tag", alias, ref)); err != nil {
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
	if s.Backend == cluster.Existing {
		return errors.New("node image import requires a Bothy-managed cluster")
	}
	nodes, err := s.Nodes()
	if err != nil {
		return err
	}
	for _, node := range nodes {
		platform, err := command.Output(
			s.Kube(
				"get",
				"node",
				node,
				"-o",
				"jsonpath={.status.nodeInfo.operatingSystem}/{.status.nodeInfo.architecture}",
			),
		)
		if err != nil {
			return err
		}
		for name, ref := range refs {
			if ref == "" || ref == name {
				return fmt.Errorf("missing built image for %s", name)
			}
			if s.Native {
				ref = registryRef(ref)
			}
			if err = importImage(s, node, platform, ref, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func registryRef(ref string) string {
	repo, digest, ok := strings.Cut(ref, "@")
	if !ok {
		return ref
	}
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		return repo[:i] + "@" + digest
	}
	return ref
}
