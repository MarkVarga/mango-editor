package theme

import "testing"

func TestByNameAndAliases(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"mango-midnight-dusk", MangoMidnightDusk.Name, true},
		{"dark", MangoMidnightDusk.Name, true},
		{"DARK", MangoMidnightDusk.Name, true},
		{"mango-sunlit-parchment", MangoSunlitParchment.Name, true},
		{"light", MangoSunlitParchment.Name, true},
		{"unknown", MangoMidnightDusk.Name, false},
	}
	for _, tc := range cases {
		got, ok := ByName(tc.in)
		if ok != tc.ok || got.Name != tc.want {
			t.Errorf("ByName(%q) = (%q, %v), want (%q, %v)", tc.in, got.Name, ok, tc.want, tc.ok)
		}
	}
}

func TestAllAndNewStyles(t *testing.T) {
	all := All()
	if len(all) != 2 {
		t.Fatalf("expected 2 themes, got %d", len(all))
	}
	for _, p := range all {
		st := NewStyles(p)
		if st.Palette.Name != p.Name {
			t.Fatalf("NewStyles palette name = %q, want %q", st.Palette.Name, p.Name)
		}
		if st.Editor.Render("x") == "" {
			t.Fatalf("empty render for %s", p.Name)
		}
	}
}
