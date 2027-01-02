//go:build desktop

package library

import (
	"fmt"
	"strconv"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/preferences"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	model "github.com/craigh33/bothy/internal/desktop/viewmodel/library"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestLibrary(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("Bothy")
	defer w.Close()
	history := model.New(t.TempDir(), a.Preferences())
	var chosen []string
	v := New(history, Actions{Choose: func(s workspace.State) { chosen = append(chosen, s.String()) }})
	w.SetContent(v.Container)
	w.Resize(fyne.NewSize(980, 630))
	w.Show()
	if !v.empty.Visible() || v.clear.Visible() {
		t.Fatal("unexpected first launch state")
	}
	file := "/example/bothy.yaml"
	history.Remember(workspace.Workspace{File: file, State: workspace.State{Name: "shop"}})
	saved := []workspace.State{{Name: "shop", Path: file, Environment: "preview", Phase: "stopped"}}
	v.Update(saved, "Some workspace files are unreadable.")
	if len(v.rows) != 2 || !v.warning.Visible() || v.empty.Visible() {
		t.Fatal("partial inventory must show the available rows and a warning")
	}
	v.FocusSearch()
	if w.Canvas().Focused() != v.search {
		t.Fatal("search field did not receive focus")
	}
	test.Type(v.search, "shop")
	v.search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(chosen) != 0 {
		t.Fatal("ambiguous search opened a workspace")
	}
	test.Tap(v.tabs[model.Saved])
	v.search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(chosen) != 1 || chosen[0] != "shop@preview" || !v.tabs[model.Saved].Selected() || v.clear.Visible() {
		t.Fatalf("saved search chose %v", chosen)
	}
	v.search.SetText("absent")
	if !v.empty.Visible() || v.list.Visible() || v.tabs[model.All].Selected() {
		t.Fatal("search results did not match the active filter")
	}
	v.search.SetText("shop")
	if v.empty.Visible() || !v.list.Visible() {
		t.Fatal("search results did not return")
	}
	test.Tap(v.tabs[model.Recent])
	if !v.clear.Visible() || !v.warning.Visible() {
		t.Fatal("lost history controls or inventory warning")
	}
	test.Tap(v.clear)
	if history.Last().Path != "" || !v.empty.Visible() || v.clear.Visible() {
		t.Fatal("clear did not remove recent projects")
	}
	test.Tap(v.tabs[model.All])
	v.Update(saved, "")
	if len(v.rows) != 1 || v.warning.Visible() || v.search.Text != "shop" {
		t.Fatal("clear lost saved inventory or refresh reset search")
	}
}

func scaledApp(t *testing.T, scale int) fyne.App {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	f, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	opts := f.Values()
	opts.Scale, opts.Language = scale, "de"
	if err := f.Save(opts); err != nil {
		t.Fatal(err)
	}
	a := test.NewApp()
	t.Cleanup(a.Quit)
	if err := settings.Apply(a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestInventoryLayout(t *testing.T) {
	for _, scale := range []int{100, 150, 200} {
		t.Run(strconv.Itoa(scale), func(t *testing.T) {
			a := scaledApp(t, scale)
			w := a.NewWindow("Bothy")
			defer w.Close()
			states := make([]workspace.State, 42)
			for i := range states {
				states[i] = workspace.State{
					Name: fmt.Sprintf("project-%02d", i), Path: fmt.Sprintf("/example/%02d/bothy.yaml", i),
					Environment: "preview", Runtime: "kind", Cluster: "bothy-local", Phase: "running",
				}
			}
			var selected string
			v := New(model.New(t.TempDir(), a.Preferences()), Actions{
				Current: func() (string, string) { return states[0].Path, "preview" },
				Choose:  func(s workspace.State) { selected = s.Name },
			})
			w.SetContent(v.Container)
			w.Resize(fyne.NewSize(1160, 640))
			w.Show()
			v.Update(states, "")
			if minSize := v.MinSize(); minSize.Width > 1140 || minSize.Height > 600 ||
				v.list.Size().Height < v.list.MinSize().Height {
				t.Fatalf("insufficient room for library %v at %d%%", minSize, scale)
			}
			lastTab := v.tabs[model.Saved]
			end := a.Driver().AbsolutePositionForObject(lastTab).X + lastTab.Size().Width
			if end > a.Driver().AbsolutePositionForObject(v.search).X {
				t.Fatal("scope tabs overlap search")
			}
			checkScroll(t, v, states)
			v.list.Select(0)
			if selected != "project-41" {
				t.Fatalf("selected %q after filtering", selected)
			}
		})
	}
}

func checkScroll(t *testing.T, v *View, states []workspace.State) {
	t.Helper()
	v.list.ScrollToBottom()
	offset := v.list.GetScrollOffset()
	if offset <= 0 {
		t.Fatal("long inventory did not scroll")
	}
	states[len(states)-1].Phase = "stopped"
	v.Update(states, "")
	if v.list.GetScrollOffset() != offset {
		t.Fatal("refresh reset scroll position")
	}
	v.search.SetText("project-41")
	if len(v.rows) != 1 || v.rows[0].Phase != "stopped" || v.list.GetScrollOffset() != 0 {
		t.Fatalf("filtered list did not show refreshed last row at top: %v", v.rows)
	}
}

func TestRowLayout(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	row := make([]fyne.CanvasObject, 6)
	for i := range row {
		row[i] = widget.NewLabel("test")
	}
	for _, tc := range []struct {
		width            float32
		runtime, cluster bool
	}{
		{82, true, true}, {62, true, false}, {43, false, false}, {82, true, true},
	} {
		layout := rowLayout{}
		size := fyne.NewSize(tc.width*theme.TextSize(), 64)
		layout.Layout(row, size)
		if !row[0].Visible() || !row[1].Visible() || row[2].Visible() != tc.runtime || row[3].Visible() != tc.cluster ||
			!row[4].Visible() {
			t.Fatalf("unexpected columns at width %v", tc.width)
		}
		var x float32
		for _, obj := range row {
			if !obj.Visible() {
				continue
			}
			if obj.Position().X < x || obj.Position().X+obj.Size().Width > size.Width {
				t.Fatalf("overlapping columns at width %v", tc.width)
			}
			x = obj.Position().X + obj.Size().Width
		}
	}
}
