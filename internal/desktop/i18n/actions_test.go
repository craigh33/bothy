package i18n_test

import (
	"testing"

	"github.com/craigh33/bothy/internal/desktop/i18n"
	viewmodel "github.com/craigh33/bothy/internal/desktop/viewmodel/workspace"
	"github.com/craigh33/bothy/internal/workspace"
)

func TestGermanWorkspaceActions(t *testing.T) {
	i18n.SetLanguage("de")
	t.Cleanup(func() { i18n.SetLanguage("en-GB") })
	for _, state := range []workspace.State{{}, {Phase: "watching", WatchConfig: true}} {
		for _, action := range viewmodel.Actions(state) {
			for _, key := range []string{action.Title, action.Warning} {
				if i18n.T(key) == key {
					t.Errorf("%s missing translation for %q", action.Action, key)
				}
			}
		}
	}
}
