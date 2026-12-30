//go:build desktop

package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
)

func TestServiceLabels(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	l := serviceLabels{
		name: widget.NewLabel(""), source: widget.NewLabel(""),
		health: widget.NewLabel(""), ready: widget.NewLabel(""),
	}
	row := viewmodel.Row{Name: "local", Source: "local", State: viewmodel.Ready, Ports: "3000", Ready: "1/1"}
	l.update(row)
	if l.name.Text != "local" || l.source.Text != "lokal" || l.health.Text != "Bereit" || l.ready.Text != "1/1" {
		t.Fatal(l.name.Text, l.source.Text, l.health.Text, l.ready.Text)
	}
	if l.health.Importance != widget.SuccessImportance {
		t.Fatal("lost health styling after translation")
	}
	row.State = "Restart"
	l.update(row)
	if l.health.Text != "Restart" {
		t.Fatal("translated external reason", l.health.Text)
	}
}

func TestServiceMessages(t *testing.T) {
	gui := test.NewApp()
	defer gui.Quit()
	i18n.SetLanguage("de-AT")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	w := gui.NewWindow("Bothy")
	defer w.Close()
	client := app.Client{Home: t.TempDir()}
	file := filepath.Join(client.Home, "bothy.yaml")
	const config = "name: demo\nprojects: {api: {image: nginx}, local: {image: nginx}, worker: {image: nginx}}"
	if err := os.WriteFile(file, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := app.Project(client.Home, file, "preview")
	if err != nil {
		t.Fatal(err)
	}
	m := viewmodel.NewWorkspace(client, func(f func()) { f() }, func() {})
	defer m.Close()
	m.Current = project
	m.Selection, err = app.OpenSelection(project)
	if err != nil {
		t.Fatal(err)
	}
	d := dashboard{window: w, model: m}
	d.workspace = container.NewVBox(d.pendingChanges(), d.servicesContent())
	m.Toggle(1)
	d.updateRows()
	if d.summary.Text != "1 Änderung · local Ein → Aus" || d.apply.Text != "Für nächsten Start speichern" {
		t.Fatal(d.summary.Text, d.apply.Text)
	}
	m.Toggle(2)
	d.updateRows()
	if d.summary.Text != "2 Änderungen · local Ein → Aus, worker Ein → Aus" {
		t.Fatal(d.summary.Text)
	}
	m.Toggle(0)
	d.updateRows()
	m.Save()
	if m.Problem != "Mindestens ein Projekt muss aktiv bleiben." || !d.apply.Disabled() {
		t.Fatal(m.Problem)
	}
	m.Snapshot.Err = errors.New("Ready")
	m.LastObserved = time.Date(2026, 12, 29, 14, 3, 0, 0, time.UTC)
	d.updateRows()
	if d.services.status.Text != "Veraltet · 14:03:00" || !d.services.retry.Visible() {
		t.Fatal(d.services.status.Text)
	}
}

func TestServiceSwitch(t *testing.T) {
	test.NewTempApp(t)
	toggle := newSwitch()
	var tapped string
	for _, row := range []viewmodel.Row{{Name: "api", Enabled: true}, {Name: "worker"}} {
		toggle.bind(row, func() { tapped = row.Name })
		test.Tap(toggle)
		label := "Off"
		if row.Enabled {
			label = "On"
		}
		if tapped != row.Name || toggle.AccessibilityLabel() != row.Name+" · "+label {
			t.Fatal(tapped, toggle.AccessibilityLabel())
		}
	}
	toggle.Disable()
	tapped = ""
	test.Tap(toggle)
	if tapped != "" {
		t.Fatal("disabled switch fired", tapped)
	}
}
