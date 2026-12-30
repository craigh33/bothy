package ministack

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/project/config"
)

func TestVersionFor(t *testing.T) {
	dir := t.TempDir()
	var previous string
	for i, name := range []string{"bootstrap", "bootstrap", "missing", "../bootstrap"} {
		path := filepath.Join(dir, strconv.Itoa(i)+".zip")
		writeBootstrap(t, path, name, strconv.Itoa(i))
		digest, err := versionFor(path, "arm64")
		if i > 1 {
			if err == nil {
				t.Fatal("accepted invalid ZIP")
			}
			continue
		}
		if err != nil || digest == previous || len(digest) != 64 {
			t.Fatal(digest, err)
		}
		if _, err = versionFor(path, "x86_64"); err == nil {
			t.Fatal("ignored architecture")
		}
		if other, err := versionFor(path, ""); err != nil || other != digest {
			t.Fatal(other, err)
		}
		previous = digest
	}
}

func TestVersionForExpandedSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "function.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	entry, err := z.Create("bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("bootstrap")); err != nil {
		t.Fatal(err)
	}
	// Only the header is needed to exercise the cumulative limit.
	if _, err := z.CreateRaw(&zip.FileHeader{Name: "data", UncompressedSize64: 250 << 20}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := versionFor(path, ""); err == nil || !strings.Contains(err.Error(), "250 MiB") {
		t.Fatalf("expanded size: %v", err)
	}
}

func TestDownload(t *testing.T) {
	for _, a := range []config.Artifact{{URL: "http://example.com/download"}, {URL: "file:///tmp/example.zip"}, {}} {
		if _, err := download(a, filepath.Join(t.TempDir(), "archive.zip")); err == nil {
			t.Fatal(a)
		}
	}
}

func writeBootstrap(t *testing.T, path, name, suffix string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	entry, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte("\x7fELF" + string(make([]byte, 14)) + "\xb7\x00" + suffix)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestGitlabAsset(t *testing.T) {
	const stable = `{"tag_name":"v1.0.0","assets":{"links":[{"name":"api.zip","url":"https://gitlab.test/api/v4/packages/api.zip"}]}}`
	const pre = `{"tag_name":"v1.1.0-pre.1","assets":{"links":[{"name":"api.zip","url":"https://gitlab.test/api/v4/packages/pre.zip"}]}}`
	const pages = "[" + pre + "]\n[" + stable + "]"
	for _, tc := range []struct {
		name, tag, data, pattern, want string
		rolling, invalid               bool
	}{
		{"pinned", "v1.0.0", stable, "*.zip", "packages/api.zip", false, false},
		{"latest across pages", latest, pages, "api*.zip", "packages/api.zip", true, false},
		{"prerelease", prerelease, pages, "*.zip", "packages/pre.zip", true, false},
		{"no match", latest, pages, "other.zip", "", true, false},
		{"wrong host", latest, strings.ReplaceAll(pages, "gitlab.test", "other.test"), "*.zip", "", true, true},
		{"wrong API", latest, strings.ReplaceAll(pages, "/api/v4/", "/public/"), "*.zip", "", true, true},
		{"invalid pattern", latest, pages, "[", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := config.Artifact{Host: "gitlab.test", Tag: tc.tag, Asset: tc.pattern}
			got, err := gitlabAsset(a, tc.data, tc.rolling)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("gitlabAsset = %q, %v, want %q, invalid %t", got, err, tc.want, tc.invalid)
			}
		})
	}
}
