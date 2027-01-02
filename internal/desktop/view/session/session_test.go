//go:build desktop

package session

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/fyne-io/terminal"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/preferences"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/session"
)

func TestLogPanel(t *testing.T) {
	desktop := test.NewApp()
	defer desktop.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(desktop); err != nil {
		t.Fatal(err)
	}
	p := newLogPanel(nil)
	w := test.NewWindow(container.NewBorder(nil, p.pause, nil, nil, p.output.Content))
	w.Resize(fyne.NewSize(560, 280))
	defer w.Close()
	if !p.copyLogs.Disabled() {
		t.Fatal("copy enabled before receiving data")
	}
	if _, err := io.WriteString(&p.tail, "one\ntwo\n"); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	test.Tap(p.pause)
	if _, err := io.WriteString(&p.tail, "three\n"); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	test.Tap(p.copyLogs)
	if got := desktop.Clipboard().Content(); got != "one\ntwo" {
		t.Fatal(got)
	}
	test.Tap(p.pause)
	if !slices.Equal(p.output.Raw, []string{"one", "two", "three"}) || p.output.List.Length() != 3 {
		t.Fatal(p.output.Raw)
	}
}

func TestLogPanelLongLine(t *testing.T) {
	desktop := test.NewApp()
	defer desktop.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(desktop); err != nil {
		t.Fatal(err)
	}
	p := newLogPanel(nil)
	w := test.NewWindow(p.output.Content)
	defer w.Close()
	w.Resize(fyne.NewSize(600, 300))
	text := "x" + strings.Repeat("🌍", 8192)
	if _, err := io.WriteString(&p.tail, text); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	if len(p.output.Lines) < 2 || strings.Join(p.output.Lines, "") != text {
		t.Fatal("long records must be readable across visual lines")
	}
	for _, line := range p.output.Lines {
		if !utf8.ValidString(line) || len(line) > model.MaxRowBytes {
			t.Fatal("expected bounded UTF-8 rows")
		}
	}
	test.Tap(p.copyLogs)
	if desktop.Clipboard().Content() != text {
		t.Fatal("copy lost part of a long line")
	}
}

type pendingSession chan context.Context

func (p pendingSession) Run(ctx context.Context, _ app.Plan, _ app.RunOptions) (app.Result, error) {
	p <- ctx
	<-ctx.Done()
	return app.Result{}, ctx.Err()
}

func TestOpenSession(t *testing.T) {
	desktop := test.NewApp()
	t.Cleanup(desktop.Quit)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(desktop); err != nil {
		t.Fatal(err)
	}
	var sessions Group
	client := make(pendingSession)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var active [3]context.Context
	for i, id := range []string{app.Connect, app.Shell, app.Follow} {
		index := len(desktop.Driver().AllWindows())
		tool := app.Tool{ID: id, Title: id, Interactive: true}
		sessions.OpenSession(ctx, client, app.Plan{}, tool, "demo@preview")
		active[i] = <-client
		windows := desktop.Driver().AllWindows()
		if len(windows) != index+1 || !strings.Contains(windows[index].Title(), "demo@preview") {
			t.Fatal(windows)
		}
		if id == app.Connect {
			windows[index].Close()
		} else {
			t.Cleanup(windows[index].Close)
		}
	}
	if active[0].Err() == nil || active[1].Err() != nil || active[2].Err() != nil {
		t.Fatal("closing a window should cancel only its session")
	}
	cancel()
	if active[1].Err() == nil || active[2].Err() == nil {
		t.Fatal("stopping Bothy should cancel all sessions")
	}
	sessions.Wait()
}

func TestTerminalTheme(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	term := terminal.New()
	sizes := make(chan terminal.Config, 16)
	term.AddListener(sizes)
	defer term.RemoveListener(sizes)
	window := test.NewTempWindow(t, container.NewThemeOverride(term, terminalTheme{theme.DefaultTheme()}))
	window.Resize(fyne.NewSize(900, 600))
	window.Canvas().Focus(term)
	var before, after terminal.Config
	for len(sizes) > 0 {
		before = <-sizes
	}
	file, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	next := file.Values()
	next.Code = 26
	if err := file.Save(next); err != nil {
		t.Fatal(err)
	}
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	for len(sizes) > 0 {
		after = <-sizes
	}
	if before.Rows == 0 || after.Rows == 0 || after.Rows >= before.Rows || after.Columns >= before.Columns {
		t.Fatalf("terminal did not reflow after code zoom, before %v, after %v", before, after)
	}
	if term.Theme().Size(theme.SizeNameText) != 26 || window.Canvas().Focused() != term {
		t.Fatal("terminal lost size or focus on zoom")
	}
}

func TestLogPanelScroll(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	panel := newLogPanel(nil)
	w := test.NewWindow(panel.output.Content)
	defer w.Close()
	w.Resize(fyne.NewSize(560, 280))
	if _, err := io.WriteString(&panel.tail, strings.Repeat("some output\n", 100)); err != nil {
		t.Fatal(err)
	}
	panel.refresh()
	panel.output.List.ScrollToTop()
	if _, err := io.WriteString(&panel.tail, "next line\n"); err != nil {
		t.Fatal(err)
	}
	panel.refresh()
	if !panel.paused || len(panel.output.Raw) != 100 || panel.output.List.GetScrollOffset() != 0 {
		t.Fatal("scrolled view jumped to latest")
	}
	test.Tap(panel.pause)
	if panel.paused || len(panel.output.Raw) != 101 || panel.output.Raw[100] != "next line" ||
		panel.output.List.GetScrollOffset() == 0 {
		t.Fatal("failed to resume tail")
	}
}

func TestLogPanelFollow(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	panel := newLogPanel(nil)
	panel.status = widget.NewLabel("")
	w := test.NewTempWindow(t, panel.output.Content)
	w.Resize(fyne.NewSize(560, 280))
	if _, err := io.WriteString(&panel.tail, strings.Repeat("some output\n", 100)); err != nil {
		t.Fatal(err)
	}
	panel.refresh()
	for _, height := range []float32{480, 230} {
		w.Resize(fyne.NewSize(560, height))
		panel.refresh()
		if _, err := io.WriteString(&panel.tail, "after resize\n"); err != nil {
			t.Fatal(err)
		}
		panel.refresh()
		offset := panel.output.List.GetScrollOffset()
		panel.output.List.ScrollToBottom()
		if panel.paused || panel.output.Raw[len(panel.output.Raw)-1] != "after resize" ||
			offset != panel.output.List.GetScrollOffset() {
			t.Fatalf("resizing to %v interrupted follow", height)
		}
	}

	test.Scroll(w.Canvas(), fyne.NewPos(50, 50), 0, 120)
	panel.refresh()
	if !panel.paused || panel.status.Text != "Paused" {
		t.Fatalf("scrolled up, status %q", panel.status.Text)
	}
	if _, err := io.WriteString(&panel.tail, "latest\n"); err != nil {
		t.Fatal(err)
	}
	panel.output.List.ScrollToBottom()
	panel.refresh()
	if panel.paused || panel.status.Text != "Following logs" || panel.output.Raw[len(panel.output.Raw)-1] != "latest" {
		t.Fatal("scrolling back to the bottom did not resume follow")
	}

	test.Tap(panel.pause)
	w.Resize(fyne.NewSize(560, 410))
	panel.refresh()
	if !panel.paused || panel.status.Text != "Paused" {
		t.Fatal("resize cancelled a manual pause")
	}
}
