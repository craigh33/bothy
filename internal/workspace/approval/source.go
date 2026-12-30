// Package approval records developer consent for a particular local project launch.
package approval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const gitMetadata = ".git"

// Source identifies one Git project shared by linked worktrees.
type Source struct {
	Repository string `json:"repository"`
	Config     string `json:"config"`
	Revision   string `json:"revision"`
	Contents   string `json:"contents"`
}

// Identify reads only Git metadata. Ignore inherited Git overrides and never
// resolve Git from the checkout's PATH.
func Identify(file string) (Source, string, error) {
	const timeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/git", "--no-pager", "-c", "core.fsmonitor=false",
		"rev-parse", "--show-toplevel", "--path-format=absolute", "--git-common-dir", "HEAD")
	cmd.Dir = filepath.Dir(file)
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1",
	}
	out, err := cmd.Output()
	fields := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || len(fields) != 3 || !filepath.IsAbs(fields[0]) || !filepath.IsAbs(fields[1]) ||
		!regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`).MatchString(fields[2]) {
		return Source{}, "", errors.New("project approval requires a Git checkout with a verified HEAD and system Git")
	}
	relative, err := filepath.Rel(fields[0], file)
	component, _, _ := strings.Cut(relative, "/")
	if err != nil || !filepath.IsLocal(relative) || strings.EqualFold(component, gitMetadata) {
		return Source{}, "", errors.New("configuration must belong to this checkout")
	}
	return Source{Repository: fields[1], Config: relative, Revision: fields[2]}, fields[0], nil
}

// Include untracked and ignored inputs such as local overrides and build scripts.
// Reading bytes directly avoids invoking Git filters supplied by the checkout.
func contents(root string) (string, error) {
	tree, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = tree.Close() }()
	const executable = 0111
	hash := sha256.New()
	err = fs.WalkDir(tree.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == gitMetadata && entry.IsDir() {
			return fs.SkipDir
		}
		if path == gitMetadata || entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("project approval requires regular files without symlinks")
		}
		file, err := tree.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("cannot verify project file")
		}
		fmt.Fprintf(hash, "%q %o %d\n", path, info.Mode().Perm()&executable, info.Size())
		n, err := io.Copy(hash, file)
		if err != nil || n != info.Size() {
			return errors.New("project file changed during review")
		}
		return nil
	})
	if err != nil {
		return "", errors.New("cannot verify checkout contents, check for symlinks, unreadable or changing files")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
