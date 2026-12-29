package cli

import (
	"strings"
	"testing"
)

func TestSettingsArgs(t *testing.T) {
	for _, line := range []string{"", "import", "export", "import demo --profile test", "undo demo", "undo --library file", "export a b", "export demo --apply=", "export demo --library=", "launch demo", "import demo --agent"} {
		if err := new(invocation).parse(actionSettings, strings.Fields(line)); err == nil {
			t.Error("accepted", line)
		}
	}
	for _, line := range []string{"export demo --profile api", "import demo --library file --json", "undo -e preview"} {
		if err := new(invocation).parse(actionSettings, strings.Fields(line)); err != nil {
			t.Error(line, err)
		}
	}
}
