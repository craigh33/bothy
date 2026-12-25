package images

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFlatten(t *testing.T) {
	for _, first := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "image.tar")
		entries := map[string]string{
			"index.json":         `{"manifests":[{"digest":"sha256:index","annotations":{"io.containerd.image.name":"image:tag"}}],"schemaVersion":2}`,
			"blobs/sha256/index": `{"manifests":[{"digest":"sha256:other"},{"digest":"sha256:amd","size":89,"mediaType":"manifest"}]}`,
			"blobs/sha256/layer": "untouched",
		}
		names := []string{"index.json", "blobs/sha256/index", "blobs/sha256/layer"}
		if !first {
			names[0], names[1] = names[1], names[0]
		}
		writeArchive(t, path, names, entries)
		if err := flatten(path, "sha256:missing"); err == nil {
			t.Fatal("missing digest accepted")
		}
		for range 2 {
			if err := flatten(path, "sha256:amd"); err != nil {
				t.Fatal(err)
			}
		}
		checkArchive(t, path, names, entries)
	}
}

func writeArchive(t *testing.T, path string, names []string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for _, name := range names {
		data := []byte(entries[name])
		if name == "index.json" {
			data = append(data, bytes.Repeat([]byte(" "), 350)...)
		}
		if err = tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err = tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err = tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func checkArchive(t *testing.T, path string, names []string, entries map[string]string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(f)
	for _, name := range names {
		h, err := tr.Next()
		if err != nil || h.Name != name {
			t.Fatal(h, err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if name == "index.json" {
			if !bytes.Contains(b, []byte("sha256:amd")) || !bytes.Contains(b, []byte("image:tag")) {
				t.Fatal(string(b))
			}
		} else if string(b) != entries[name] {
			t.Fatal("changed layer")
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryRef(t *testing.T) {
	for _, tc := range []struct{ ref, want string }{
		{"localhost:5526/app:dev", "localhost:5526/app:dev"},
		{"localhost:5526/app@sha256:abc", "localhost:5526/app@sha256:abc"},
		{"localhost:5526/app:dev@sha256:abc", "localhost:5526/app@sha256:abc"},
	} {
		if got := registryRef(tc.ref); got != tc.want {
			t.Errorf("registryRef(%q) = %q, want %q", tc.ref, got, tc.want)
		}
	}
}

func TestPlatformDigest(t *testing.T) {
	var idx index
	if err := json.Unmarshal([]byte(`{"manifests":[
		{"platform":{"os":"linux","architecture":"amd64"},"digest":"sha256:amd"},
		{"platform":{"os":"linux","architecture":"arm64"},"digest":"sha256:arm"}
	]}`), &idx); err != nil {
		t.Fatal(err)
	}
	if got := idx.platformDigest("linux/arm64", "sha256:pinned"); got != "sha256:arm" {
		t.Fatalf("matched digest = %q", got)
	}
	if got := idx.platformDigest("linux/386", "sha256:pinned"); got != "sha256:pinned" {
		t.Fatalf("fallback digest = %q", got)
	}
	single := index{Digest: "sha256:single"}
	if got := single.platformDigest("linux/amd64", ""); got != single.Digest {
		t.Fatalf("single digest = %q", got)
	}
}
