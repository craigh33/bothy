package ministack

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/host/command"
	"github.com/craigh33/bothy/internal/project/config"
)

const (
	latest     = "latest"
	prerelease = "pre"
	https      = "https"
)

func download(a config.Artifact, file string) (string, error) {
	const timeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	a.Asset = cmp.Or(a.Asset, "*.zip")
	a.Tag = cmp.Or(a.Tag, latest)
	switch {
	case a.Path != "":
		return a.Path, nil
	case a.URL != "":
		return file, downloadURL(ctx, a.URL, file)
	case a.GitHub != "":
		return file, downloadGitHub(ctx, a, file)
	case a.GitLab != "":
		return file, downloadGitLab(ctx, a, file)
	default:
		return "", errors.New("specify a Lambda artifact path, url, github or gitlab")
	}
}

func downloadURL(ctx context.Context, address, file string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || req.URL.Scheme != https || req.URL.Host == "" {
		return errors.New("expected an HTTPS artifact URL")
	}
	client := http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != https || len(via) > 10 {
			return errors.New("invalid artifact redirect")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("artifact download: %s", res.Status)
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, res.Body)
	return errors.Join(err, f.Close())
}

func downloadGitHub(ctx context.Context, a config.Artifact, file string) error {
	if a.Tag == prerelease {
		tag, err := githubPrerelease(ctx, a.GitHub)
		if err != nil {
			return err
		}
		a.Tag = tag
	}
	cmd := exec.CommandContext(ctx, "gh", "release", "download")
	cmd.Args = append(cmd.Args, "--repo", a.GitHub, "--pattern", a.Asset, "--output", file)
	if a.Tag != latest {
		cmd.Args = append(cmd.Args, "--", a.Tag)
	}
	return command.Run(cmd)
}

func githubPrerelease(ctx context.Context, repo string) (string, error) {
	cmd := exec.CommandContext(ctx, "gh", "api", "--paginate", "--slurp")
	cmd.Args = append(cmd.Args, "repos/"+repo+"/releases?per_page=100")
	data, err := command.Output(cmd)
	if err != nil {
		return "", err
	}
	var pages [][]struct {
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Tag        string `json:"tag_name"`
	}
	if err := json.Unmarshal([]byte(data), &pages); err != nil {
		return "", err
	}
	for _, page := range pages {
		for _, r := range page {
			if !r.Draft && r.Prerelease && r.Tag != "" {
				return r.Tag, nil
			}
		}
	}
	return "", errors.New("no published prerelease")
}

type gitlabRelease struct {
	Tag    string `json:"tag_name"`
	Assets struct {
		Links []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"links"`
	} `json:"assets"`
}

func downloadGitLab(ctx context.Context, a config.Artifact, file string) error {
	a.Host = cmp.Or(a.Host, "gitlab.com")
	project := "projects/" + url.PathEscape(a.GitLab)
	rolling := a.Tag == latest || a.Tag == prerelease
	list := exec.CommandContext(ctx, "glab", "api")
	list.Args = append(list.Args, "--hostname", a.Host)
	if rolling {
		list.Args = append(list.Args, "--paginate", project+"/releases?per_page=100")
	} else {
		list.Args = append(list.Args, project+"/releases/"+url.PathEscape(a.Tag))
	}
	data, err := command.Output(list)
	if err != nil {
		return err
	}
	endpoint, err := gitlabAsset(a, data, rolling)
	if err != nil {
		return err
	}
	if endpoint == "" && rolling && a.JobArtifact != "" {
		asset := strings.Split(a.JobArtifact, "/")
		for i, v := range asset {
			asset[i] = url.PathEscape(v)
		}
		ref := url.PathEscape(cmp.Or(a.Ref, "main"))
		job := url.QueryEscape(cmp.Or(a.Job, "build"))
		endpoint = project + "/jobs/artifacts/" + ref + "/raw/" + strings.Join(asset, "/") + "?job=" + job
	}
	if endpoint == "" {
		return errors.New("no matching release ZIP")
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "glab", "api")
	cmd.Args = append(cmd.Args, "--hostname", a.Host, endpoint)
	cmd.Stdout = f
	return errors.Join(command.Run(cmd), f.Close())
}

func gitlabAsset(a config.Artifact, data string, rolling bool) (string, error) {
	if !rolling {
		var release gitlabRelease
		if err := json.Unmarshal([]byte(data), &release); err != nil {
			return "", err
		}
		return release.match(a.Host, a.Asset)
	}
	dec := json.NewDecoder(strings.NewReader(data))
	for {
		var page []gitlabRelease
		if err := dec.Decode(&page); errors.Is(err, io.EOF) {
			return "", nil
		} else if err != nil {
			return "", err
		}
		for _, release := range page {
			if strings.Contains(release.Tag, "-") != (a.Tag == prerelease) {
				continue
			}
			if endpoint, err := release.match(a.Host, a.Asset); endpoint != "" || err != nil {
				return endpoint, err
			}
		}
	}
}

func (r gitlabRelease) match(host, pattern string) (string, error) {
	const apiPrefix = "/api/v4/"
	for _, link := range r.Assets.Links {
		match, err := path.Match(pattern, link.Name)
		if err != nil {
			return "", err
		}
		if !match {
			continue
		}
		u, err := url.Parse(link.URL)
		if err != nil || u.Scheme != https || u.Host != host || u.User != nil ||
			!strings.HasPrefix(u.EscapedPath(), apiPrefix) {
			return "", errors.New("GitLab asset must be on the configured GitLab API host")
		}
		return strings.TrimPrefix(u.EscapedPath(), apiPrefix), nil
	}
	return "", nil
}

func versionFor(file, arch string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return "", err
	}
	if err := validateArchive(z, arch); err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateArchive(z *zip.Reader, arch string) error {
	const maxExpanded = 250 << 20
	tooLarge := errors.New("uncompressed Lambda ZIP exceeds 250 MiB")
	// Leave one byte for detecting overflow while still checking CRC at the limit.
	payload := io.LimitedReader{N: maxExpanded + 1}
	found := false
	for _, entry := range z.File {
		if !filepath.IsLocal(entry.Name) || entry.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsafe Lambda ZIP entry")
		}
		if payload.N <= 0 || entry.UncompressedSize64 >= uint64(payload.N) {
			return tooLarge
		}
		if entry.Name == "bootstrap" && found {
			return errors.New("ambiguous Lambda bootstrap")
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		payload.R = r
		if entry.Name == "bootstrap" {
			found = true
			err = checkArchitecture(&payload, arch)
		}
		if err == nil {
			_, err = io.Copy(io.Discard, &payload)
		}
		if err = errors.Join(err, r.Close()); err != nil {
			return err
		}
	}
	if payload.N == 0 {
		return tooLarge
	}
	if !found {
		return errors.New("missing bootstrap in Lambda ZIP")
	}
	return nil
}

func checkArchitecture(r io.Reader, arch string) error {
	if arch == "" {
		return nil
	}
	var header [20]byte
	_, err := io.ReadFull(r, header[:])
	want := map[string]elf.Machine{"arm64": elf.EM_AARCH64, "x86_64": elf.EM_X86_64}[arch]
	got := elf.Machine(binary.LittleEndian.Uint16(header[18:]))
	if err != nil || want == elf.EM_NONE || string(header[:4]) != elf.ELFMAG || got != want {
		return fmt.Errorf("expected a %s ELF bootstrap", arch)
	}
	return nil
}
