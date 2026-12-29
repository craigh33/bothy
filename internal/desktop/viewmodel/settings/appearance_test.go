package settings

import "testing"

func TestValidated(t *testing.T) {
	defaults := Appearance{Mode: System, Language: System, Day: Birch, Night: Loch, Scale: 100, Code: 13}
	if got := (Appearance{}).Validated(); got != defaults {
		t.Fatal(got)
	}
	prefs := Appearance{Mode: "invalid", Language: "xx", Day: Loch, Night: Peat, Scale: 200, Code: -1}
	if got := prefs.Validated(); got != (Appearance{Mode: System, Language: System, Day: Birch, Night: Peat, Scale: 200, Code: 13}) {
		t.Fatal(got)
	}
}

func TestDarkMode(t *testing.T) {
	for _, tc := range []struct {
		mode        string
		light, dark bool
	}{
		{System, false, true}, {Light, false, false}, {Dark, true, true},
	} {
		b := Appearance{Mode: tc.mode}
		if b.DarkMode(false) != tc.light || b.DarkMode(true) != tc.dark {
			t.Fatal(tc)
		}
	}
}
