package emulator

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestAccountKey(t *testing.T) {
	for _, value := range []string{"", "wrong:aGlkZGVu", "bothylocal:", "bothylocal:hidden"} {
		if _, err := accountKey(
			base64.StdEncoding.EncodeToString([]byte(value)),
		); err == nil ||
			strings.Contains(err.Error(), "hidden") {
			t.Fatal(err)
		}
	}
	got, err := accountKey(base64.StdEncoding.EncodeToString([]byte("bothylocal:aGlkZGVu")))
	if err != nil || string(got) != "hidden" {
		t.Fatal("failed to decode workspace key")
	}
}
