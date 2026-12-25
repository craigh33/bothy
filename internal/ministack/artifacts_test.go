package ministack

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/craigh33/bothy/internal/config"
)

func TestVersionFor(t *testing.T) {
	dir := t.TempDir()
	var previous string
	for i, name := range []string{"bootstrap", "bootstrap", "missing", "../bootstrap"} {
		path := filepath.Join(dir, fmt.Sprint(i)+".zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = entry.Write([]byte("\x7fELF" + string(make([]byte, 14)) + "\xb7\x00" + fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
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
