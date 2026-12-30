//go:build desktop

package workspace

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/desktop/preferences"
	"github.com/craigh33/bothy/internal/desktop/view/settings"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
	"github.com/craigh33/bothy/internal/workspace/status"
)

func scaledDashboard(t *testing.T, scale int) *dashboard {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	f, err := preferences.Open()
	if err != nil {
		t.Fatal(err)
	}
	a := f.Values()
	a.Scale, a.Language, a.Code = scale, "de", 26
	if err := f.Save(a); err != nil {
		t.Fatal(err)
	}
	gui := test.NewApp()
	t.Cleanup(gui.Quit)
	if err := settings.Apply(gui); err != nil {
		t.Fatal(err)
	}
	w := gui.NewWindow("Bothy")
	t.Cleanup(w.Close)
	d := newDashboard(t.Context(), w, app.Client{Home: t.TempDir()}, "test")
	t.Cleanup(d.model.Close)
	w.Show()
	if !d.welcome.Visible() || d.welcome.Size().Height == 0 || d.active.Visible() {
		t.Fatal("no library on first launch")
	}
	m := d.model
	m.Current.File = "bothy.yaml"
	m.Current.State = workspace.State{
		Name:        "shop",
		Environment: "preview",
		Namespace:   "shop-preview",
		Phase:       "watching",
		WatchConfig: true,
	}

	return d
}

func TestDashboardLayout(t *testing.T) {
	for _, scale := range []int{100, 150, 200} {
		t.Run(strconv.Itoa(scale), func(t *testing.T) {
			d := scaledDashboard(t, scale)
			pages := []viewmodel.Page{viewmodel.WorkspacePage, viewmodel.LibraryPage, viewmodel.ConsolePage}
			for _, page := range append(pages, viewmodel.WorkspacePage) {
				d.model.Page = page
				d.render()
				d.window.Resize(fyne.NewSize(1160, 760))
				checkToolbar(t, d)
			}
		})
	}
}

func checkToolbar(t *testing.T, d *dashboard) {
	t.Helper()
	page, w, gui := d.model.Page, d.window, fyne.CurrentApp()
	if size := w.Content().MinSize(); size.Width > 1160 || size.Height > 760 {
		t.Fatalf("page %v needs %v", page, size)
	}
	brand, sections, actions := d.toolbar.Objects[0], d.toolbar.Objects[1], d.toolbar.Objects[2]
	if !sections.Visible() || (brand.Visible() && brand.Size().Width > sections.Position().X) ||
		sections.Position().X+sections.Size().Width > actions.Position().X {
		t.Fatalf("page %v overlapping navigation at %v", page, sections.Position())
	}
	if page == viewmodel.ConsolePage {
		if d.watch.Visible() || d.lifecycle.Visible() {
			t.Fatal("workspace actions shown on Console")
		}
		return
	}
	if page == viewmodel.LibraryPage {
		return
	}
	if d.lifecycle.Text != i18n.T("Stop") || d.lifecycle.Size() != d.lifecycle.MinSize() {
		t.Fatalf("Stop size %v want %v", d.lifecycle.Size(), d.lifecycle.MinSize())
	}
	for _, b := range []*widget.Button{d.watch, d.lifecycle, d.launch} {
		pos := gui.Driver().AbsolutePositionForObject(b)
		if pos.X <= 0 || pos.Y <= 0 || pos.X+b.Size().Width > 1160 || pos.Y+b.Size().Height > 760 {
			t.Fatalf("action %q outside window at %v", b.Text, pos)
		}
	}
}

func TestRetryLaunch(t *testing.T) {
	d := scaledDashboard(t, 200)
	d.model.Current.State.Phase = "failed"
	d.render()
	if d.lifecycle.Text != i18n.T("Start") {
		t.Fatal("failed launch lost retry")
	}
	d.lifecycle.OnTapped()
	cancel, ok := d.window.Canvas().Focused().(*widget.Button)
	if !ok || cancel.Text != i18n.T("Cancel") {
		t.Fatal("review must focus cancel")
	}
}

func TestWrapLines(t *testing.T) {
	d := scaledDashboard(t, 100)
	m, p := d.model, &d.details
	m.Page, m.View, m.Selected = viewmodel.ConsolePage, app.Logs, "api"
	line := strings.Repeat("a界", 30)
	m.Snapshot.Logs = []string{line, strings.Repeat("界", 512), "last"}
	d.render()
	p.wrap.SetChecked(true)
	p.output.Resize(fyne.NewSize(220, 160))
	if len(p.lines) <= len(p.raw) || len(p.lines) != len(p.sourceRows) {
		t.Fatal("not wrapped", p.lines)
	}
	var joined strings.Builder
	for i, line := range p.lines {
		if !utf8.ValidString(line) {
			t.Fatal(line)
		}
		if p.sourceRows[i] == 0 {
			joined.WriteString(line)
		}
	}
	if joined.String() != line || p.sourceRows[len(p.lines)-1] != 2 {
		t.Fatal(p.lines, p.sourceRows)
	}
	before := len(p.lines)
	p.output.Resize(fyne.NewSize(740, 160))
	if len(p.lines) >= before {
		t.Fatal("did not reflow", before, len(p.lines))
	}
	d.copyDetails()
	if fyne.CurrentApp().Clipboard().Content() != strings.Join(m.Snapshot.Logs, "\n") {
		t.Fatal("copied wrapped previews")
	}
}

func TestDashboardScroll(t *testing.T) {
	for _, scale := range []int{100, 150, 200} {
		t.Run(strconv.Itoa(scale), func(t *testing.T) {
			d := scaledDashboard(t, scale)
			m := d.model
			m.Selected, m.View = "service-0", app.Logs
			for i := range 200 {
				m.Snapshot.Rows = append(
					m.Snapshot.Rows,
					status.Service{Name: "service-" + strconv.Itoa(i), Status: "Ready"},
				)
			}
			for i := range 1000 {
				m.Snapshot.Logs = append(m.Snapshot.Logs, "line-"+strconv.Itoa(i))
			}
			d.render()
			d.window.Resize(fyne.NewSize(1240, 800))
			for _, list := range []*widget.List{d.table, d.details.list} {
				if list == d.details.list && d.panes.switcher.Visible() {
					test.Tap(d.panes.switcher)
				}
				checkScrollbar(t, d, list)
			}
		})
	}
}

func checkScrollbar(t *testing.T, d *dashboard, list *widget.List) {
	t.Helper()
	c := d.window.Canvas()
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(list)
	test.Scroll(c, pos.AddXY(8, 8), 0, -130)
	if list.GetScrollOffset() <= 0 {
		t.Fatal("wheel did not scroll", list.Length())
	}
	list.ScrollToBottom()
	end := list.GetScrollOffset()
	list.ScrollToTop()
	x, y := list.Size().Width-2, list.Size().Height
	test.Drag(c, pos.AddXY(x, 5), 0, y+20)
	d.render()
	if offset := list.GetScrollOffset(); offset != end || end <= 0 {
		t.Fatalf("%d rows at %v, want %v after refresh", list.Length(), offset, end)
	}
	test.Drag(c, pos.AddXY(x, y-5), 0, -y-20)
	if list.GetScrollOffset() != 0 {
		t.Fatal("could not drag back to start", list.Length())
	}
}

func TestPageSearch(t *testing.T) {
	d := scaledDashboard(t, 100)
	c := d.window.Canvas()
	for _, page := range []viewmodel.Page{viewmodel.WorkspacePage, viewmodel.ConsolePage, viewmodel.LibraryPage} {
		c.Unfocus()
		d.model.Page = page
		d.model.View = app.Logs
		d.render()
		d.focusSearch()
		entry, ok := c.Focused().(*widget.Entry)
		if !ok || !entry.Visible() {
			t.Fatalf("no search field on page %v", page)
		}
		if page == viewmodel.WorkspacePage && entry != d.services.search ||
			page == viewmodel.ConsolePage && entry != d.details.filter {
			t.Fatal("wrong search field", page)
		}
	}
}
