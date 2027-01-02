//go:build desktop

package ui_test

import (
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/craigh33/bothy/internal/desktop/view/settings"
	"github.com/craigh33/bothy/internal/desktop/view/ui"
)

func TestLogView(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	var selected string
	v := ui.NewLogView(func(record string) { selected = record })
	w := test.NewTempWindow(t, v.Content)
	w.Resize(fyne.NewSize(580, 260))
	records := make([]string, 203)
	for i := range records {
		records[i] = fmt.Sprintf(
			"2027-01-02T11:52:41.588280126Z GET /orders?offset=%03d&select=id,item,processed HTTP/1.1 200",
			i,
		)
	}
	v.SetLines(records[:200], true)
	if len(v.Lines) <= 200 {
		t.Fatal("requests remained on one line")
	}
	v.List.Select(1)
	if selected != records[0] {
		t.Fatal("continuation lost full request", selected)
	}
	v.List.ScrollToBottom()
	if !v.AtEnd() {
		t.Fatal("bottom not detected")
	}
	v.List.ScrollToOffset(900)
	pos, offset := v.Reading(), v.List.GetScrollOffset()
	if pos.Bottom {
		t.Fatal("scrolled view still following")
	}
	v.SetLines(records[3:], true)
	v.Restore(pos)
	after := v.List.GetScrollOffset()
	height := v.List.CreateItem().MinSize().Height + v.List.Theme().Size(theme.SizeNamePadding)
	expected := offset - 6*height
	if after < expected-1 || after > expected+1 {
		t.Fatalf("reading position drifted on rollover: %v to %v", offset, after)
	}
	w.Resize(fyne.NewSize(420, 310))
	if v.AtEnd() {
		t.Fatal("resize resumed following")
	}
	v.List.ScrollToBottom()
	w.Resize(fyne.NewSize(810, 290))
	if !v.AtEnd() {
		t.Fatal("lost follow on reflow")
	}
}

func TestLogViewLongRecord(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	v := ui.NewLogView(func(string) {})
	w := test.NewTempWindow(t, v.Content)
	w.Resize(fyne.NewSize(480, 290))
	v.SetLines([]string{strings.Repeat("z", 3000)}, true)
	if len(strings.Join(v.Lines, "")) != 3000 {
		t.Fatal("long line truncated")
	}
}

func TestChangingValues(t *testing.T) {
	gui := test.NewTempApp(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	v := ui.NewLogView(func(string) {})
	w := test.NewTempWindow(t, v.Content)
	w.Resize(fyne.NewSize(580, 260))
	records := make([]string, 50)
	for i := range records {
		records[i] = fmt.Sprintf("api-%d 1 mCPU", i)
	}
	v.SetLines(records, false)
	v.List.ScrollToOffset(350)
	pos := v.Reading()
	updated := make([]string, len(records))
	for i := range updated {
		updated[i] = fmt.Sprintf("api-%d 2 mCPU", i)
	}
	v.SetLines(updated, false)
	v.Restore(pos)
	if got := v.List.GetScrollOffset(); got < 349 || got > 351 {
		t.Fatalf("changing metrics scrolled to %v", got)
	}
}
