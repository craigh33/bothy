package release

import "testing"

func TestVerify(t *testing.T) {
	src := source{"owner/repo", "abc", "tree"}
	pre, err := verify("v0.2.0-pre.2", src, "candidate", manifest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, tag string
		src       source
		candidate manifest
		ok        bool
	}{
		{"same tree", "v0.2.0", source{"owner/repo", "def", "tree"}, pre, true},
		{"repository", "v0.2.0", source{"other/repo", "abc", "tree"}, pre, false},
		{"tree", "v0.2.0", source{"owner/repo", "def", "other"}, pre, false},
		{"version", "v0.2.1", src, pre, false},
		{"missing", "v0.2.0", src, manifest{}, false},
		{"leading zero", "v0.2.0-pre.02", src, pre, false},
		{"suffix", "v0.2.0-pre.1-rc", src, pre, false},
		{"zero", "v0.0.0", src, pre, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := verify(tc.tag, tc.src, "release", tc.candidate)
			if tc.ok != (err == nil) {
				t.Fatal(m, err)
			}
			if tc.ok && (m.Release.SHA != "def" || m.Source != src || m.Candidate != pre.Candidate) {
				t.Fatal(m)
			}
		})
	}
}
