package images

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFlatten(t *testing.T) {
	for _, first := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "image.tar")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		tw := tar.NewWriter(f)
		entries := map[string]string{
			"index.json":         `{"manifests":[{"digest":"sha256:index","annotations":{"io.containerd.image.name":"image:tag"}}],"schemaVersion":2}`,
			"blobs/sha256/index": `{"manifests":[{"digest":"sha256:other"},{"digest":"sha256:amd","size":89,"mediaType":"manifest"}]}`,
			"blobs/sha256/layer": "untouched",
		}
		names := []string{"index.json", "blobs/sha256/index", "blobs/sha256/layer"}
		if !first {
			names[0], names[1] = names[1], names[0]
		}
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
		if err = flatten(path, "sha256:missing"); err == nil {
			t.Fatal("missing digest accepted")
		}
		for range 2 {
			if err = flatten(path, "sha256:amd"); err != nil {
				t.Fatal(err)
			}
		}
		f, err = os.Open(path)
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
}
