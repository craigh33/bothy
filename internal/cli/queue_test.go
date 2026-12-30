package cli

import (
	"strings"
	"testing"
)

func TestQueueArgs(t *testing.T) {
	for _, tc := range []struct {
		cmd, args string
		valid     bool
	}{
		{actionListen, "api --once --json", true}, {actionListen, "-w local -- api", true},
		{actionListen, "", false}, {actionListen, "api extra", false}, {actionListen, "api --agent", false},
		{actionPublish, "api events/order.json -e demo", true}, {actionPublish, "api", false},
		{actionPublish, "api file --once", false}, {actionPublish, "api file --context prod", false},
	} {
		if err := new(invocation).parse(tc.cmd, strings.Fields(tc.args)); (err == nil) != tc.valid {
			t.Error(tc, err)
		}
	}
}
