// Bothy packages the development harness so it can run outside its checkout.
package main

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"syscall"
)

//go:embed scripts/*.py scripts/*.sh scripts/resources deployments/k8s/base deployments/k8s/overlays/local skaffold.yaml requirements.txt
var engine embed.FS

var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		fmt.Println("bothy", version)
		return
	}
	if err := launch(); err != nil {
		fmt.Fprintln(os.Stderr, "bothy:", err)
		os.Exit(1)
	}
}

func launch() error {
	python, err := exec.LookPath("python3")
	if err != nil {
		return fmt.Errorf("install Python 3.11 or newer to run Bothy")
	}
	home := os.Getenv("BOTHY_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home = filepath.Join(user, ".local", "share", "bothy")
	}
	home, err = filepath.Abs(home)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(home, 0700); err != nil {
		return err
	}
	hash := sha256.New()
	err = fs.WalkDir(engine, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := engine.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(hash, "%s%x", path, sha256.Sum256(data))
		return nil
	})
	if err != nil {
		return err
	}
	dir := filepath.Join(home, fmt.Sprintf("engine-%x", hash.Sum(nil)[:10]))
	if _, err = os.Stat(dir); os.IsNotExist(err) {
		tmp, err := os.MkdirTemp(home, ".install-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err = os.CopyFS(tmp, engine); err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Join(home, "clusters"), 0700); err != nil {
			return err
		}
		if err = os.Symlink("../clusters", filepath.Join(tmp, ".bothy")); err != nil {
			return err
		}
		if err = os.Rename(tmp, dir); err != nil {
			if _, statErr := os.Stat(dir); statErr != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	return syscall.Exec(python, append([]string{python, "-E", "-s", "-B", filepath.Join(dir, "scripts", "workspace.py")}, os.Args[1:]...), os.Environ())
}
