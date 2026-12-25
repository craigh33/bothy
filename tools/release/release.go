// Command release packages and verifies Bothy archives for GitHub Actions.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) != 2 || !slices.Contains([]string{"prepare", "tag", "attach", "package"}, os.Args[1]) {
		fmt.Fprintln(os.Stderr, "expected prepare, tag, attach or package")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const manifestFile = "dist/release-manifest.json"

var platforms = []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"}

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
	if !valid.MatchString(tag) || tag == "v0.0.0" || src.Repository == "" || src.Tree == "" || src.SHA == "" {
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

func bundle(tag, dir string) error {
	if !valid.MatchString(tag) || tag == "v0.0.0" {
		return errors.New("invalid package version")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	const licenseMode = 0o644
	license, err := os.ReadFile("LICENSE.md")
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, platform := range platforms {
		system, arch, _ := strings.Cut(platform, "_")
		file := filepath.Join(dir, "bothy")
		cmd := exec.Command(
			"go",
			"build",
			"-trimpath",
			"-buildvcs=false",
			"-ldflags",
			"-s -w -X main.version="+tag,
			"-o",
			file,
			"./cmd",
		)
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
		err = tw.WriteHeader(&tar.Header{Name: "bothy", Mode: 0755, Size: int64(len(data))})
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
	return os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums.String()), 0644)
}

func gh(args ...string) error {
	cmd := exec.Command("gh", append([]string{"release"}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func run(action string) error {
	tag := os.Getenv("GITHUB_REF_NAME")
	if action == "package" {
		return bundle(tag, "dist")
	}
	sha, repo := os.Getenv("GITHUB_SHA"), os.Getenv("GITHUB_REPOSITORY")
	runURL := os.Getenv("GITHUB_SERVER_URL") + "/" + repo + "/actions/runs/" + os.Getenv("GITHUB_RUN_ID")
	if action == "prepare" {
		const file = ".github/release-please-manifest.json"
		var previous, current map[string]string
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &current); err != nil {
			return err
		}
		data, err = exec.Command("git", "show", "HEAD^:"+file).Output()
		if err != nil {
			// The parent of the layout migration still stores the manifest at the root.
			data, err = exec.Command("git", "show", "HEAD^:.release-please-manifest.json").Output()
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &previous); err != nil {
			return err
		}
		if current["."] == previous["."] {
			return nil
		}
		tag = "v" + current["."]
	}
	if action == "attach" {
		tag = os.Getenv("TAG")
	}
	if !valid.MatchString(tag) || tag == "v0.0.0" {
		return fmt.Errorf("invalid release tag %q", tag)
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		return err
	}
	files := []string{manifestFile, "dist/checksums.txt"}
	for _, platform := range platforms {
		files = append(files, "dist/bothy_"+platform+".tar.gz")
	}
	if action == "attach" {
		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || info.Size() == 0 {
				return fmt.Errorf("invalid release file %s", file)
			}
		}
		check, err := exec.Command("gh", "release", "view", tag, "--json", "isDraft,isPrerelease", "--jq", ".isDraft or .isPrerelease").
			Output()
		if err != nil || strings.TrimSpace(string(check)) != "false" {
			return errors.New("expected a stable release")
		}
		if err = exec.Command("git", "fetch", "origin", "refs/tags/"+tag+":refs/tags/"+tag).Run(); err != nil {
			return err
		}
		head, err := exec.Command("git", "rev-parse", tag+"^{commit}").Output()
		if err != nil || strings.TrimSpace(string(head)) != sha {
			return errors.New("release tag does not point at the tested commit")
		}
		for _, file := range files {
			if err = gh("download", tag, "-p", filepath.Base(file), "-O", "dist/existing.asset", "--clobber"); err != nil {
				if err = gh("upload", tag, file); err != nil {
					return err
				}
			} else {
				a, err := os.ReadFile(file)
				if err != nil {
					return err
				}
				b, err := os.ReadFile("dist/existing.asset")
				if err != nil {
					return err
				}
				if !bytes.Equal(a, b) {
					return fmt.Errorf("%s differs from the published asset", file)
				}
			}
		}
		return nil
	}
	tree, err := exec.Command("git", "rev-parse", "HEAD^{tree}").Output()
	if err != nil {
		return err
	}
	src := source{repo, sha, strings.TrimSpace(string(tree))}
	candidate := ""
	if action == "prepare" {
		candidate = tag + "-pre." + os.Getenv("GITHUB_RUN_NUMBER")
		pre, err := verify(candidate, src, runURL, manifest{})
		if err != nil {
			return err
		}
		if exec.Command("gh", "release", "view", candidate).Run() != nil {
			b, err := json.MarshalIndent(pre, "", "  ")
			if err != nil {
				return err
			}
			if err = os.WriteFile(manifestFile, append(b, '\n'), 0644); err != nil {
				return err
			}
			if err = gh("create", candidate, manifestFile, "--target", sha, "--prerelease", "--generate-notes"); err != nil {
				return err
			}
		}
	} else if !strings.Contains(tag, "-pre.") {
		tags, err := exec.Command("git", "tag", "--list", tag+"-pre.*", "--sort=-version:refname").Output()
		if err != nil || len(strings.Fields(string(tags))) == 0 {
			return fmt.Errorf("missing candidate for %s", tag)
		}
		candidate = strings.Fields(string(tags))[0]
	}
	var previous manifest
	if candidate != "" {
		if err = gh("download", candidate, "-p", filepath.Base(manifestFile), "-O", "dist/candidate.json"); err != nil {
			return err
		}
		data, err := os.ReadFile("dist/candidate.json")
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &previous); err != nil {
			return err
		}
		if previous.Candidate.Tag != candidate {
			return errors.New("wrong candidate tag")
		}
	}
	m, err := verify(tag, src, runURL, previous)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(manifestFile, append(data, '\n'), 0644); err != nil {
		return err
	}
	if action == "tag" && exec.Command("gh", "release", "view", tag).Run() == nil {
		if err = gh("download", tag, "-p", filepath.Base(manifestFile), "-O", "dist/existing.json"); err != nil {
			return err
		}
		b, err := os.ReadFile("dist/existing.json")
		if err != nil {
			return err
		}
		var existing manifest
		if err = json.Unmarshal(b, &existing); err != nil {
			return err
		}
		if existing.Source != m.Source || existing.Candidate.Tag != m.Candidate.Tag ||
			(existing.Release == nil) != (m.Release == nil) ||
			m.Release != nil && existing.Release.Tag != tag {
			return errors.New("published manifest differs from tested source")
		}
		return nil
	}
	if err = bundle(tag, "dist"); err != nil {
		return err
	}
	if action == "prepare" {
		f, err := os.OpenFile(os.Getenv("GITHUB_OUTPUT"), os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(f, "tag="+tag)
		return errors.Join(err, f.Close())
	}
	args := append([]string{"create", tag, "--verify-tag", "--generate-notes"}, files...)
	if m.Release == nil {
		args = append(args, "--prerelease")
	}
	return gh(args...)
}
