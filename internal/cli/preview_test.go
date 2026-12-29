package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreview(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bothy.yaml")
	home := filepath.Join(dir, "missing-home")
	t.Setenv("BOTHY_HOME", home)
	t.Setenv("PATH", t.TempDir())
	data := "projects: {api: {image: nginx, preview: {url: https://pr-42.invalid}}, other: {image: nginx}}"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := (App{}).Run([]string{"preview", "api", "-f", file, "--json"}); err != nil {
		t.Fatal(err)
	}
	cmd := invocation{}
	cmd.opt.File = file
	var out bytes.Buffer
	if err := cmd.preview(
		"api",
		&out,
	); err != nil || strings.Count(out.String(), "Unknown") != 3 ||
		!strings.Contains(out.String(), "unverified") {
		t.Fatal(err, out.String())
	}
	cmd.asJSON = true
	out.Reset()
	if err := cmd.preview("api", &out); err != nil {
		t.Fatal(err)
	}
	var details map[string]any
	if err := json.Unmarshal(
		out.Bytes(),
		&details,
	); err != nil || details["url"] != "https://pr-42.invalid" || details["expired"] != nil || details["verified"] != false ||
		details["source"] != "configuration" {
		t.Fatal(details, err)
	}
	out.Reset()
	if err := cmd.plan(home, "", &out); err != nil || strings.Contains(out.String(), "pr-42.invalid") {
		t.Fatal(err, out.String())
	}
	if err := cmd.preview("other", &out); err == nil {
		t.Fatal("other project inherited the link")
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview wrote state")
	}
}
