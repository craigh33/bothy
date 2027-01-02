//go:build desktop

package workspace

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/desktop/view/ui"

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
	if page == viewmodel.ConsolePage && (d.watch.Visible() || d.lifecycle.Visible()) {
		t.Fatal("workspace actions shown on Console")
	}
	if page != viewmodel.WorkspacePage {
		return
	}
	if d.lifecycle.Text != i18n.T("Stop") || d.lifecycle.Size() != d.lifecycle.MinSize() {
		t.Fatalf("Stop size %v want %v", d.lifecycle.Size(), d.lifecycle.MinSize())
	}
	centre := gui.Driver().AbsolutePositionForObject(d.environments).Y + d.environments.Size().Height/2
	for _, b := range []*ui.Action{d.watch, d.lifecycle, d.launch} {
		pos := gui.Driver().AbsolutePositionForObject(b)
		if y := pos.Y + b.Size().Height/2; y < centre-0.5 || y > centre+0.5 {
			t.Fatalf("action %q centre %v, environment centre %v", b.Text, y, centre)
		}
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
	cancel, ok := d.window.Canvas().Focused().(*ui.Action)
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
	p.output.Content.Resize(fyne.NewSize(220, 160))
	if len(p.output.Lines) <= len(p.output.Raw) || len(p.output.Lines) != len(p.output.SourceRows) {
		t.Fatal("not wrapped", p.output.Lines)
	}
	var joined strings.Builder
	for i, line := range p.output.Lines {
		if !utf8.ValidString(line) {
			t.Fatal(line)
		}
		if p.output.SourceRows[i] == 0 {
			joined.WriteString(line)
		}
	}
	if joined.String() != line || p.output.SourceRows[len(p.output.Lines)-1] != 2 {
		t.Fatal(p.output.Lines, p.output.SourceRows)
	}
	before := len(p.output.Lines)
	p.output.Content.Resize(fyne.NewSize(740, 160))
	if len(p.output.Lines) >= before {
		t.Fatal("did not reflow", before, len(p.output.Lines))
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
			for _, list := range []*widget.List{d.table, d.details.output.List} {
				if list == d.details.output.List && d.panes.switcher.Visible() {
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

func TestWorkspaceLogs(t *testing.T) {
	d := scaledDashboard(t, 100)
	m, p := d.model, &d.details
	m.Selected, m.View = "api", app.Logs
	line := "2027-01-02T11:52:41.588280126Z 127.0.0.1 - shop_client " +
		"GET /orders?select=id,item,processed&offset=210 HTTP/1.1 200 44"
	m.Snapshot.Logs = make([]string, 200)
	for i := range m.Snapshot.Logs {
		m.Snapshot.Logs[i] = line
	}
	d.render()
	if !p.search.Visible() || !p.wrap.Visible() || !p.wrap.Checked || len(p.output.Lines) <= 200 || !p.output.AtEnd() {
		t.Fatalf(
			"logs search=%v wrap=%v/%v rows=%d atEnd=%v offset=%v size=%v",
			p.search.Visible(),
			p.wrap.Visible(),
			p.wrap.Checked,
			len(p.output.Lines),
			p.output.AtEnd(),
			p.output.List.GetScrollOffset(),
			p.output.List.Size(),
		)
	}
	test.TapAt(p.wrap, fyne.NewPos(8, p.wrap.Size().Height/2))
	if len(p.output.Lines) != 200 || p.wrap.Checked {
		t.Fatal("could not switch to compact records")
	}
	p.filter.SetText("none")
	empty := p.output.Empty
	if !empty.Visible() || empty.Text != i18n.T("No matching lines") ||
		empty.Size().Width < fyne.MeasureText(
			empty.Text,
			empty.Theme().Size(theme.SizeNameText),
			empty.TextStyle,
		).Width {
		t.Fatalf("empty state %q clipped to %v", empty.Text, empty.Size())
	}
	p.filter.SetText("")
	if !p.output.AtEnd() {
		t.Fatal("clearing the filter must restore following")
	}
}
