package entity

import "testing"

func TestCheckValidPanelTheme(t *testing.T) {
	for _, tc := range []struct {
		theme string
		want  string
		ok    bool
	}{
		{theme: "", want: "default", ok: true},
		{theme: "iscreation", want: "iscreation", ok: true},
		{theme: "neon", want: "neon", ok: false},
	} {
		s := &AllSetting{WebPort: 2053, SubPort: 2096, PanelTheme: tc.theme, TimeLocation: "UTC"}
		err := s.CheckValid()
		themeRejected := err != nil && err.Error() == "panel theme is not supported: neon\n"
		if tc.ok && err != nil {
			t.Fatalf("%q: %v", tc.theme, err)
		}
		if !tc.ok && !themeRejected {
			t.Fatalf("%q: error = %q", tc.theme, err)
		}
		if s.PanelTheme != tc.want {
			t.Fatalf("%q: theme = %q, want %q", tc.theme, s.PanelTheme, tc.want)
		}
	}
}
