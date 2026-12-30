package cli

import (
	"strings"
	"testing"
)

func TestInvokeArgs(t *testing.T) {
	for _, line := range []string{"", "api", "api file extra", "api file --agent", "api file --context live", "api file --profile test"} {
		if err := new(invocation).parse(actionInvoke, strings.Fields(line)); err == nil {
			t.Error("accepted", line)
		}
	}
	for _, line := range []string{"api input.json --json", "-e demo api events/data.json", "-w demo -- api --event.json"} {
		if err := new(invocation).parse(actionInvoke, strings.Fields(line)); err != nil {
			t.Error(line, err)
		}
	}
}
