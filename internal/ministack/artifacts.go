package ministack

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/binary"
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

	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
)

func download(a config.Artifact, file string) (string, error) {
	if a.Path != "" {
		return a.Path, nil
	}
	pattern, tag := a.Asset, a.Tag
	if pattern == "" {
		pattern = "*.zip"
	}
	if tag == "" {
		tag = "latest"
	}
	if a.URL != "" {
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" {
			return "", errors.New("expected an HTTPS artifact URL")
		}
		client := http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || len(via) > 10 {
				return errors.New("invalid artifact redirect")
			}
			return nil
		}}
		res, err := client.Get(a.URL)
		if err != nil {
			return "", err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode/100 != 2 {
			return "", fmt.Errorf("artifact download: %s", res.Status)
		}
		f, err := os.Create(file)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(f, res.Body)
		return file, errors.Join(err, f.Close())
	}
	if a.GitHub != "" {
		if tag == "pre" {
			data, err := command.Output(
				exec.Command("gh", "api", "--paginate", "--slurp", "repos/"+a.GitHub+"/releases?per_page=100"),
			)
			if err != nil {
				return "", err
			}
			var pages [][]struct {
				Draft, Prerelease bool
				Tag               string `json:"tag_name"`
			}
			if err = json.Unmarshal([]byte(data), &pages); err != nil {
				return "", err
			}
			tag = ""
		outer:
			for _, page := range pages {
				for _, r := range page {
					if !r.Draft && r.Prerelease {
						tag = r.Tag
						break outer
					}
				}
			}
			if tag == "" {
				return "", errors.New("no published prerelease")
			}
		}
		args := []string{"release", "download", "--repo", a.GitHub, "--pattern", pattern, "--output", file}
		if tag != "latest" {
			args = append(args, "--", tag)
		}
		return file, command.Run(exec.Command("gh", args...))
	}
	if a.GitLab == "" {
		return "", errors.New("specify a Lambda artifact path, url, github or gitlab")
	}
	host := a.Host
	if host == "" {
		host = "gitlab.com"
	}
	project := "projects/" + url.PathEscape(a.GitLab)
	api := []string{"api", "--hostname", host}
	rolling := tag == "latest" || tag == "pre"
	args := []string{project + "/releases/" + url.PathEscape(tag)}
	if rolling {
		args = []string{"--paginate", project + "/releases?per_page=100"}
	}
	data, err := command.Output(exec.Command("glab", append(api, args...)...))
	if err != nil {
		return "", err
	}
	type release struct {
		Tag    string `json:"tag_name"`
		Assets struct{ Links []struct{ Name, URL string } }
	}
	var releases []release
	if rolling {
		dec := json.NewDecoder(strings.NewReader(data))
		for {
			var page []release
			err = dec.Decode(&page)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return "", err
			}
			releases = append(releases, page...)
		}
	} else {
		var r release
		if err = json.Unmarshal([]byte(data), &r); err != nil {
			return "", err
		}
		releases = append(releases, r)
	}
	endpoint := ""
search:
	for _, r := range releases {
		if rolling && strings.Contains(r.Tag, "-") != (tag == "pre") {
			continue
		}
		for _, link := range r.Assets.Links {
			match, err := path.Match(pattern, link.Name)
			if err != nil {
				return "", err
			}
			if !match {
				continue
			}
			u, err := url.Parse(link.URL)
			if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil || !strings.HasPrefix(u.EscapedPath(), "/api/v4/") {
				return "", errors.New("GitLab asset must be on the configured GitLab API host")
			}
			endpoint = strings.TrimPrefix(u.EscapedPath(), "/api/v4/")
			break search
		}
	}
	if endpoint == "" && rolling && a.JobArtifact != "" {
		if a.Ref == "" {
			a.Ref = "main"
		}
		if a.Job == "" {
			a.Job = "build"
		}
		asset := strings.Split(a.JobArtifact, "/")
		for i, v := range asset {
			asset[i] = url.PathEscape(v)
		}
		endpoint = project + "/jobs/artifacts/" + url.PathEscape(
			a.Ref,
		) + "/raw/" + strings.Join(
			asset,
			"/",
		) + "?job=" + url.QueryEscape(
			a.Job,
		)
	}
	if endpoint == "" {
		return "", errors.New("no matching release ZIP")
	}
	f, err := os.Create(file)
	if err != nil {
		return "", err
	}
	cmd := exec.Command("glab", append(api, endpoint)...)
	cmd.Stdout = f
	return file, errors.Join(command.Run(cmd), f.Close())
}

func versionFor(file, arch string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = z.Close() }()
	const maxExpanded = 250 << 20
	tooLarge := errors.New("uncompressed Lambda ZIP exceeds 250 MiB")
	// Leave one byte for detecting overflow while still checking CRC at the limit.
	payload := io.LimitedReader{N: maxExpanded + 1}
	found := false
	for _, entry := range z.File {
		if !filepath.IsLocal(entry.Name) || entry.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("unsafe Lambda ZIP entry")
		}
		if payload.N <= 0 || entry.UncompressedSize64 >= uint64(payload.N) {
			return "", tooLarge
		}
		r, err := entry.Open()
		if err != nil {
			return "", err
		}
		payload.R = r
		if entry.Name == "bootstrap" {
			if found {
				_ = r.Close()
				return "", errors.New("ambiguous Lambda bootstrap")
			}
			found = true
			if arch != "" {
				var header [20]byte
				_, err = io.ReadFull(&payload, header[:])
				machine := map[string]uint16{"arm64": 183, "x86_64": 62}[arch]
				if err != nil || machine == 0 || string(header[:4]) != "\x7fELF" ||
					binary.LittleEndian.Uint16(header[18:]) != machine {
					_ = r.Close()
					return "", fmt.Errorf("expected a %s ELF bootstrap", arch)
				}
			}
		}
		_, err = io.Copy(io.Discard, &payload)
		if payload.N == 0 {
			err = tooLarge
		}
		if err = errors.Join(err, r.Close()); err != nil {
			return "", err
		}
	}
	if !found {
		return "", errors.New("missing bootstrap in Lambda ZIP")
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
