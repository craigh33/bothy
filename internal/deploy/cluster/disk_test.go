package cluster

import "testing"

func TestDeviceWrites(t *testing.T) {
	const mount = "1 2 8:4 / /var/lib/postgresql/data rw"
	const stats = "8:0 wbytes=2048\n8:4 rbytes=0 wbytes=524288"
	for _, tc := range []struct {
		mounts, stats, device string
		count                 int64
	}{
		{mount, stats, "8:4", 524288},
		{mount + "\n" + mount, stats, "8:4", 524288},
		{mount + "\n1 2 8:0 / /var/lib/postgresql/data rw", stats, "", 0},
		{mount, "8:0 wbytes=30", "", 0},
		{mount, "8:4 wbytes=-1", "", 0},
		{mount, "8:4 wbytes=0", "8:4", 0},
		{"", stats, "", 0},
	} {
		if device, count := deviceWrites(tc.mounts, tc.stats); device != tc.device || count != tc.count {
			t.Error(tc, device, count)
		}
	}
}
