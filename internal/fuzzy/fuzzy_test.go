package fuzzy

import (
	"reflect"
	"testing"
)

func TestMatchSubsequence(t *testing.T) {
	cases := []struct {
		word, target string
		ok           bool
	}{
		{"fpl", "fmtPrintln", true},
		{"xyz", "Println", false},
		{"FPL", "fmtprintln", true},
		{"fmtprintln", "FmtPrintln", true},
		{"lp", "pl", false},
		{"aa", "a", false},
		{"", "anything", true},
		{"", "", true},
		{"a", "", false},
	}
	for _, c := range cases {
		_, _, ok := Match(c.word, c.target)
		if ok != c.ok {
			t.Errorf("Match(%q, %q) ok = %v, want %v", c.word, c.target, ok, c.ok)
		}
	}
}

func TestMatchEmptyWord(t *testing.T) {
	score, idx, ok := Match("", "Println")
	if !ok || score != 0 || len(idx) != 0 {
		t.Fatalf("got %d %v %v, want 0 [] true", score, idx, ok)
	}
}

func TestMatchIndexes(t *testing.T) {
	cases := []struct {
		word, target string
		want         []int
	}{
		{"fpl", "fmtPrintln", []int{0, 3, 8}}, // P is a camel boundary
		{"fb", "fooBar", []int{0, 3}},         // B boundary
		{"se", "set_env", []int{0, 1}},        // contiguous run
		{"ee", "set_env", []int{1, 4}},        // boundary e at 4 would leave no e for the second letter: feasibility wins
		{"pl", "Println", []int{0, 5}},        // no boundary l: first l
		{"ge", "get_env", []int{0, 1}},        // contiguous
		{"gv", "get_env", []int{0, 6}},        // only one v
		{"ab", "a_b_b", []int{0, 2}},          // boundary b first
		{"xb", "xaab_b", []int{0, 5}},         // boundary b after _ preferred over plain b at 3
		{"xbb", "xaab_b", []int{0, 3, 5}},     // look-ahead must keep the rest feasible
		{"a.b", "a.b", []int{0, 1, 2}},        // punctuation is an ordinary rune
	}
	for _, c := range cases {
		_, got, ok := Match(c.word, c.target)
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Match(%q, %q) = %v ok=%v, want %v", c.word, c.target, got, ok, c.want)
		}
	}
}

func TestMatchBoundaryAfterDot(t *testing.T) {
	_, got, ok := Match("xb", "xaab.b")
	if !ok || !reflect.DeepEqual(got, []int{0, 5}) {
		t.Fatalf("got %v %v, want [0 5]", got, ok)
	}
}

func rankLabels(cands []Candidate, order []int) []string {
	out := make([]string, len(order))
	for i, o := range order {
		out[i] = cands[o].Label
	}
	return out
}

func TestRankOrder(t *testing.T) {
	cases := []struct {
		name  string
		word  string
		items []string
		want  []string
	}{
		{"pl", "pl", []string{"apply", "Println"}, []string{"Println", "apply"}},
		{"pr", "pr", []string{"Sprint", "Print"}, []string{"Print", "Sprint"}},
		{"exact case", "Pri", []string{"print", "Print"}, []string{"Print", "print"}},
		{"camel", "fb", []string{"fabric", "fooBar"}, []string{"fooBar", "fabric"}},
		{"snake", "se", []string{"case", "set_env"}, []string{"set_env", "case"}},
		{"dropped", "xyz", []string{"a", "b"}, []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cands := make([]Candidate, len(c.items))
			for i, it := range c.items {
				cands[i] = Candidate{Word: c.word, Target: it, Label: it}
			}
			order, matched := Rank(cands)
			if got := rankLabels(cands, order); !reflect.DeepEqual(got, c.want) {
				t.Errorf("order = %v, want %v", got, c.want)
			}
			if len(matched) != len(order) {
				t.Errorf("matched has %d entries, order %d", len(matched), len(order))
			}
		})
	}
}

func TestRankMatchedAlignsWithOrder(t *testing.T) {
	cands := []Candidate{
		{Word: "pl", Target: "apply", Label: "apply"},
		{Word: "pl", Target: "Println", Label: "Println"},
	}
	order, matched := Rank(cands)
	if !reflect.DeepEqual(order, []int{1, 0}) {
		t.Fatalf("order = %v", order)
	}
	if !reflect.DeepEqual(matched[0], []int{0, 5}) || !reflect.DeepEqual(matched[1], []int{1, 3}) {
		t.Errorf("matched = %v", matched)
	}
}

func TestRankTieBreak(t *testing.T) {
	cands := []Candidate{
		{Word: "ab", Target: "ab", Label: "z", SortText: "2"},
		{Word: "ab", Target: "ab", Label: "y", SortText: "1"},
		{Word: "ab", Target: "ab", Label: "b", SortText: ""},   // key falls back to label "b"
		{Word: "ab", Target: "ab", Label: "a2", SortText: "1"}, // same sortText as y: label decides
	}
	order, _ := Rank(cands)
	// keys: z->"2", y->"1", b->"b", a2->"1"; sorted: (1,a2) (1,y) (2,z) (b,b)
	want := []int{3, 1, 0, 2}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestRankScoreBeatsSortText(t *testing.T) {
	cands := []Candidate{
		{Word: "pl", Target: "apply", Label: "apply", SortText: "0"},
		{Word: "pl", Target: "Println", Label: "Println", SortText: "9"},
	}
	order, _ := Rank(cands)
	if !reflect.DeepEqual(order, []int{1, 0}) {
		t.Errorf("order = %v, want [1 0]", order)
	}
}

func TestRankEmptyWordPreselect(t *testing.T) {
	cands := []Candidate{
		{Target: "c", Label: "c", SortText: "3"},
		{Target: "a", Label: "a", SortText: "1"},
		{Target: "b", Label: "b", SortText: "2", Preselect: true},
		{Target: "d", Label: "d", SortText: "4", Preselect: true},
	}
	order, matched := Rank(cands)
	if want := []int{2, 1, 0, 3}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	for _, m := range matched {
		if len(m) != 0 {
			t.Errorf("matched = %v, want none", matched)
		}
	}
}

func TestRankEmptyWordNoPreselect(t *testing.T) {
	cands := []Candidate{
		{Label: "a", SortText: "2"},
		{Label: "c", SortText: "1"},
	}
	order, _ := Rank(cands)
	if want := []int{1, 0}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestRankMixedWordsNoPreselectMove(t *testing.T) {
	cands := []Candidate{
		{Word: "", Target: "b", Label: "b", SortText: "2", Preselect: true},
		{Word: "z", Target: "z", Label: "z", SortText: "1"},
	}
	order, _ := Rank(cands)
	// the empty-word candidate scores 0, the matching one higher; no preselect move
	if want := []int{1, 0}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestRankNoCandidates(t *testing.T) {
	order, matched := Rank(nil)
	if len(order) != 0 || len(matched) != 0 {
		t.Errorf("got %v %v", order, matched)
	}
}

func TestRankUnicode(t *testing.T) {
	_, idx, ok := Match("l", "héllo")
	if !ok || !reflect.DeepEqual(idx, []int{2}) {
		t.Errorf("héllo: %v %v, want [2]", idx, ok)
	}
	_, idx, ok = Match("ä", "Bär")
	if !ok || !reflect.DeepEqual(idx, []int{1}) {
		t.Errorf("Bär: %v %v, want [1]", idx, ok)
	}
	_, idx, ok = Match("Ä", "bär")
	if !ok || !reflect.DeepEqual(idx, []int{1}) {
		t.Errorf("case-insensitive ä: %v %v", idx, ok)
	}
	_, idx, ok = Match("本語", "日本語")
	if !ok || !reflect.DeepEqual(idx, []int{1, 2}) {
		t.Errorf("CJK: %v %v, want [1 2]", idx, ok)
	}
	cands := []Candidate{
		{Word: "本", Target: "日本語", Label: "日本語"},
		{Word: "本", Target: "x", Label: "x"},
	}
	order, matched := Rank(cands)
	if !reflect.DeepEqual(order, []int{0}) || !reflect.DeepEqual(matched[0], []int{1}) {
		t.Errorf("rank CJK: %v %v", order, matched)
	}
}
