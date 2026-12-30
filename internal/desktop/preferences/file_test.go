package preferences

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/craigh33/bothy/internal/desktop/viewmodel/settings"
	"github.com/craigh33/bothy/internal/host/store"
)

func TestOpen(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, root := range []string{"", "relative", filepath.Join(home, "config")} {
		t.Setenv("XDG_CONFIG_HOME", root)
		file, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		root = filepath.Join(root, "bothy")
		if !filepath.IsAbs(root) {
			root = filepath.Join(home, ".bothy")
		}
		if file.document.Path() != filepath.Join(root, "desktop.yaml") {
			t.Fatal(file.document.Path())
		}
		if file.Values() != (settings.Appearance{}).Validated() {
			t.Fatal(file.Values())
		}
		if err := file.Save(file.Values()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("reading defaults created %s", root)
		}
	}
}

func TestSave(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	file, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	values := settings.Appearance{
		Mode: settings.Light, Day: settings.Heather, Night: settings.Peat, Scale: 150, Code: 16, Language: "de",
	}
	if err := file.Save(values); err != nil {
		t.Fatal(err)
	}
	values.Mode = settings.Dark
	if err := file.Save(values); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open()
	if err != nil || reopened.Values() != values {
		t.Fatal(reopened.Values(), err)
	}
	const want = "mode: dark\nlightTheme: Heather\ndarkTheme: Peat\ntextScale: 150\ncodeSize: 16\nlanguage: de\n"
	if string(reopened.document.Bytes()) != want {
		t.Fatalf("unexpected desktop settings %q", reopened.document.Bytes())
	}
	for _, path := range []string{file.document.Path(), filepath.Dir(file.document.Path())} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("%s should be private: %v %v", path, info, err)
		}
	}
	if entries, err := os.ReadDir(filepath.Dir(file.document.Path())); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
}

func TestOpenInvalid(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	dir := filepath.Join(root, "bothy")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "desktop.yaml")
	for name, source := range map[string]string{
		"unknown":   "workspace: /private",
		"invalid":   "darkTheme: Birch",
		"syntax":    "mode: [",
		"empty":     "",
		"duplicate": "mode: light\nmode: dark",
		"multiple":  "mode: light\n---\nlanguage: de",
		"null":      "mode: null",
		"scalar":    "null",
		"fraction":  "textScale: 100.4",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			file, err := Open()
			if err == nil {
				t.Fatalf("accepted invalid document: %q", source)
			}
			if err = file.Save(settings.Appearance{}.Validated()); err == nil {
				t.Fatal("saved over invalid document")
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != source {
				t.Fatalf("invalid document changed: %q, %v", got, err)
			}
		})
	}
}

func TestSaveStale(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	file, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	stale := file
	next := file.Values()
	for _, mode := range []string{settings.Light, settings.Dark} {
		next.Mode = mode
		if err := file.Save(next); err != nil {
			t.Fatal(err)
		}
		if err := stale.Save(next); !errors.Is(err, store.ErrChanged) {
			t.Fatalf("expected stale write failure, got %v", err)
		}
		stale = file
	}
	const external = "language: de\n"
	if err := os.WriteFile(file.document.Path(), []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	next.Mode = settings.System
	if err := file.Save(next); !errors.Is(err, store.ErrChanged) {
		t.Fatalf("expected external edit detection, got %v", err)
	}
	if got, err := os.ReadFile(file.document.Path()); err != nil || string(got) != external {
		t.Fatalf("external edit lost: %q, %v", got, err)
	}
}

func TestSaveSymlink(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	dir := filepath.Join(root, "bothy")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "desktop.yaml")
	target := filepath.Join(root, "dotfile")
	if err := os.Symlink("../dotfile", path); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(); err == nil {
		t.Fatal("accepted dangling symlink")
	}
	if err := os.WriteFile(target, []byte("language: de\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	values := file.Values()
	if values.Language != "de" || values.Code != settings.DefaultCode {
		t.Fatal(values)
	}
	values.Code = 16
	if err = file.Save(values); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(path); err != nil || link != "../dotfile" {
		t.Fatalf("lost symlink %q, %v", link, err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != string(file.document.Bytes()) {
		t.Fatalf("unexpected target contents %q, %v", got, err)
	}
	if err := os.Chmod(target, 0400); err != nil {
		t.Fatal(err)
	}
	values.Code = 18
	if err = file.Save(values); err == nil {
		t.Fatal("replaced a read-only target")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, file.document.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err = file.Save(values); !errors.Is(err, store.ErrChanged) {
		t.Fatalf("expected replaced symlink detection, got %v", err)
	}
}
