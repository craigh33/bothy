// Command release packages and verifies Bothy archives for GitHub Actions.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/host/command"
)

func main() {
	if len(os.Args) != 2 || !slices.Contains([]string{prepare, "tag", attach, "package"}, os.Args[1]) {
		fmt.Fprintln(os.Stderr, "expected prepare, tag, attach or package")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const (
	manifestFile = "dist/release-manifest.json"
	platforms    = "darwin_amd64 darwin_arm64 linux_amd64 linux_arm64"
	prepare      = "prepare"
	attach       = "attach"
	zeroVersion  = "v0.0.0"
)

var valid = regexp.MustCompile(`^v(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}(-pre\.(0|[1-9][0-9]*))?$`)

type source struct {
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	Tree       string `json:"tree"`
}
type build struct {
	Tag string `json:"tag"`
	SHA string `json:"sha,omitempty"`
	Run string `json:"run"`
}
type manifest struct {
	Source    source `json:"source"`
	Candidate build  `json:"candidate"`
	Release   *build `json:"release,omitempty"`
}

func verify(tag string, src source, run string, previous manifest) (manifest, error) {
	if !valid.MatchString(tag) || tag == zeroVersion || src.Repository == "" || src.Tree == "" || src.SHA == "" {
		return manifest{}, fmt.Errorf("invalid release tag or source %q", tag)
	}
	if strings.Contains(tag, "-pre.") {
		return manifest{Source: src, Candidate: build{Tag: tag, Run: run}}, nil
	}
	name := previous.Candidate.Tag
	if !valid.MatchString(name) || !strings.HasPrefix(name, tag+"-pre.") || previous.Source.Tree != src.Tree ||
		previous.Source.Repository != src.Repository ||
		previous.Release != nil {
		return manifest{}, errors.New("candidate version, repository or tree differs from the stable release")
	}
	previous.Release = &build{Tag: tag, SHA: src.SHA, Run: run}
	return previous, nil
}

func bundle(ctx context.Context, tag string) error {
	if !valid.MatchString(tag) || tag == zeroVersion {
		return errors.New("invalid package version")
	}
	const dir = "dist"
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	const executableMode, licenseMode = 0o755, 0o644
	license, err := os.ReadFile("LICENSE.md")
	if err != nil {
		return err
	}
	var sums strings.Builder
	for platform := range strings.FieldsSeq(platforms) {
		system, arch, _ := strings.Cut(platform, "_")
		file := filepath.Join(dir, "bothy")
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false")
		cmd.Args = append(cmd.Args, "-ldflags", "-s -w -X main.version="+tag, "-o", file, "./cmd")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+arch)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		name := "bothy_" + platform + ".tar.gz"
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		digest := sha256.New()
		gz := gzip.NewWriter(io.MultiWriter(f, digest))
		tw := tar.NewWriter(gz)
		err = tw.WriteHeader(&tar.Header{Name: "bothy", Mode: executableMode, Size: int64(len(data))})
		if err == nil {
			_, err = tw.Write(data)
		}
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Name: "LICENSE.md", Mode: licenseMode, Size: int64(len(license))})
		}
		if err == nil {
			_, err = tw.Write(license)
		}
		if err = errors.Join(err, tw.Close(), gz.Close(), f.Close()); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", digest.Sum(nil), name)
	}
	return os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums.String()), 0o600)
}

func releaseCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "gh", "release")
	cmd.Args = append(cmd.Args, args...)
	return cmd
}

func run(ctx context.Context, action string) error {
	tag := os.Getenv("GITHUB_REF_NAME")
	switch action {
	case "package":
		return bundle(ctx, tag)
	case prepare:
		version, err := nextVersion(ctx)
		if err != nil || version == "" {
			return err
		}
		tag = "v" + version
	case attach:
		tag = os.Getenv("TAG")
	}
	if !valid.MatchString(tag) || tag == zeroVersion {
		return fmt.Errorf("invalid release tag %q", tag)
	}
	if err := os.MkdirAll("dist", 0o750); err != nil {
		return err
	}
	files := []string{manifestFile, "dist/checksums.txt"}
	for platform := range strings.FieldsSeq(platforms) {
		files = append(files, "dist/bothy_"+platform+".tar.gz")
	}
	if action == attach {
		return attachAssets(ctx, tag, files)
	}
	m, err := releaseManifest(ctx, action, tag)
	if err != nil {
		return err
	}
	if err := m.write(); err != nil {
		return err
	}
	if action == "tag" && releaseCommand(ctx, "view", tag).Run() == nil {
		return m.checkPublished(ctx, tag)
	}
	if err := bundle(ctx, tag); err != nil {
		return err
	}
	if action == prepare {
		_, err := fmt.Fprintln(os.Stdout, "tag="+tag)
		return err
	}
	args := append([]string{"create", tag, "--verify-tag", "--generate-notes"}, files...)
	if m.Release == nil {
		args = append(args, "--prerelease")
	}
	return command.Run(releaseCommand(ctx, args...))
}

func nextVersion(ctx context.Context) (string, error) {
	const file = ".github/release-please-manifest.json"
	var previous, current map[string]string
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	if err = json.Unmarshal(data, &current); err != nil {
		return "", err
	}
	data, err = exec.CommandContext(ctx, "git", "show", "HEAD^:"+file).Output()
	if err != nil {
		// The parent of the layout migration still stores the manifest at the root.
		data, err = exec.CommandContext(ctx, "git", "show", "HEAD^:.release-please-manifest.json").Output()
	}
	if err != nil {
		return "", err
	}
	if err = json.Unmarshal(data, &previous); err != nil {
		return "", err
	}
	if current["."] == previous["."] {
		return "", nil
	}
	if current["."] == "" {
		return "", errors.New("missing release version")
	}
	return current["."], nil
}

func (m manifest) write() error {
	f, err := os.OpenFile(manifestFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return errors.Join(enc.Encode(m), f.Close())
}

func releaseManifest(ctx context.Context, action, tag string) (manifest, error) {
	tree, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD^{tree}").Output()
	if err != nil {
		return manifest{}, err
	}
	src := source{os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_SHA"), strings.TrimSpace(string(tree))}
	runURL := os.Getenv("GITHUB_SERVER_URL") + "/" + src.Repository + "/actions/runs/" + os.Getenv("GITHUB_RUN_ID")
	if strings.Contains(tag, "-pre.") {
		return verify(tag, src, runURL, manifest{})
	}
	var candidate string
	if action == prepare {
		candidate = tag + "-pre." + os.Getenv("GITHUB_RUN_NUMBER")
		if err := ensureCandidate(ctx, candidate, src, runURL); err != nil {
			return manifest{}, err
		}
	} else {
		list := exec.CommandContext(ctx, "git", "tag", "--sort=-version:refname", "--list")
		list.Args = append(list.Args, tag+"-pre.*")
		tags, err := list.Output()
		names := strings.Fields(string(tags))
		if err != nil || len(names) == 0 || !valid.MatchString(names[0]) {
			return manifest{}, fmt.Errorf("missing candidate for %s", tag)
		}
		candidate = names[0]
	}
	previous, err := publishedManifest(ctx, candidate)
	if err != nil {
		return manifest{}, err
	}
	if previous.Candidate.Tag != candidate {
		return manifest{}, errors.New("wrong candidate tag")
	}
	return verify(tag, src, runURL, previous)
}

func ensureCandidate(ctx context.Context, candidate string, src source, runURL string) error {
	pre, err := verify(candidate, src, runURL, manifest{})
	if err != nil {
		return err
	}
	if releaseCommand(ctx, "view", candidate).Run() == nil {
		return nil
	}
	if err = pre.write(); err != nil {
		return err
	}
	create := releaseCommand(
		ctx,
		"create",
		candidate,
		manifestFile,
		"--target",
		src.SHA,
		"--prerelease",
		"--generate-notes",
	)
	// Only step outputs belong on stdout during prepare.
	create.Stdout = os.Stderr
	return command.Run(create)
}

func publishedManifest(ctx context.Context, tag string) (manifest, error) {
	data, err := releaseCommand(ctx, "download", tag, "-p", filepath.Base(manifestFile), "-O", "-").
		Output()
	if err != nil {
		return manifest{}, fmt.Errorf("download release manifest for %s: %w", tag, err)
	}
	var m manifest
	err = json.Unmarshal(data, &m)
	return m, err
}

func (m manifest) checkPublished(ctx context.Context, tag string) error {
	existing, err := publishedManifest(ctx, tag)
	if err != nil {
		return err
	}
	if existing.Source != m.Source || existing.Candidate.Tag != m.Candidate.Tag ||
		(existing.Release == nil) != (m.Release == nil) ||
		m.Release != nil && existing.Release.Tag != tag {
		return errors.New("published manifest differs from tested source")
	}
	return nil
}

func attachAssets(ctx context.Context, tag string, files []string) error {
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid release file %s", file)
		}
	}
	check, err := releaseCommand(
		ctx,
		"view",
		tag,
		"--json",
		"isDraft,isPrerelease",
		"--jq",
		".isDraft or .isPrerelease",
	).
		Output()
	if err != nil || strings.TrimSpace(string(check)) != "false" {
		return errors.New("expected a stable release")
	}
	fetch := exec.CommandContext(ctx, "git", "fetch", "origin", "tag")
	fetch.Args = append(fetch.Args, tag)
	if err = fetch.Run(); err != nil {
		return err
	}
	commit := exec.CommandContext(ctx, "git", "rev-parse", "--verify")
	commit.Args = append(commit.Args, "refs/tags/"+tag+"^{commit}")
	head, err := commit.Output()
	if err != nil || strings.TrimSpace(string(head)) != os.Getenv("GITHUB_SHA") {
		return errors.New("release tag does not point at the tested commit")
	}
	for _, file := range files {
		if err := attachFile(ctx, tag, file); err != nil {
			return err
		}
	}
	return nil
}

func attachFile(ctx context.Context, tag, file string) error {
	const existing = "dist/existing.asset"
	if err := command.Run(
		releaseCommand(ctx, "download", tag, "-p", filepath.Base(file), "-O", existing, "--clobber"),
	); err != nil {
		return command.Run(releaseCommand(ctx, "upload", tag, file))
	}
	a, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(existing)
	if err != nil {
		return err
	}
	if !bytes.Equal(a, b) {
		return fmt.Errorf("%s differs from the published asset", file)
	}
	return nil
}
