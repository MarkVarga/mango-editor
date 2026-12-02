// Package fuzzy is the completion list matcher: a case-insensitive
// subsequence match with a score, and a ranking over candidates.
package fuzzy

import (
	"sort"
	"unicode"
)

// Scoring weights. Only their relative order matters to the callers.
const (
	bonusFirst      = 16 // first word rune matches target index 0
	bonusBoundary   = 8  // match at a word boundary
	bonusContiguous = 6  // match directly after the previous match
	bonusExactCase  = 2  // same case as typed
	penaltySkipped  = 1  // per target rune skipped before or between matches
)

// Candidate is one completion item to rank. Word is the text typed for this
// item (it depends on the item's edit range); Target is what Word is matched
// against (filterText, else label).
type Candidate struct {
	Word, Target, SortText, Label string
	Preselect                     bool
}

// Match reports whether word is a case-insensitive subsequence of target. It
// returns a score (higher is better) and the rune indexes of target that
// matched. An empty word matches with score 0 and no indexes.
func Match(word, target string) (score int, matched []int, ok bool) {
	w := []rune(word)
	if len(w) == 0 {
		return 0, nil, true
	}
	t := []rune(target)
	if len(w) > len(t) {
		return 0, nil, false
	}
	lw := lowerAll(w)
	lt := lowerAll(t)

	// last[i] is the latest target index word rune i can take while the
	// remaining runes still fit; it keeps the look-ahead from stranding them.
	last := make([]int, len(w))
	pos := len(t)
	for i := len(w) - 1; i >= 0; i-- {
		pos--
		for pos >= 0 && lt[pos] != lw[i] {
			pos--
		}
		if pos < 0 {
			return 0, nil, false
		}
		last[i] = pos
	}

	matched = make([]int, 0, len(w))
	prev := -1
	for i := range lw {
		from := prev + 1
		first := from
		for lt[first] != lw[i] { // exists: first <= last[i]
			first++
		}
		pick := first
		if first != from || prev < 0 { // not contiguous: prefer a boundary
			for j := first; j <= last[i]; j++ {
				if lt[j] == lw[i] && isBoundary(t, j) {
					pick = j
					break
				}
			}
		}
		matched = append(matched, pick)
		prev = pick
	}
	return scoreOf(w, t, matched), matched, true
}

func lowerAll(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = unicode.ToLower(r)
	}
	return out
}

func isBoundary(t []rune, i int) bool {
	if i == 0 {
		return true
	}
	p := t[i-1]
	return p == '_' || p == '.' || (unicode.IsLower(p) && unicode.IsUpper(t[i]))
}

func scoreOf(w, t []rune, idx []int) int {
	score := 0
	prev := -1
	for i, j := range idx {
		if j == 0 && i == 0 {
			score += bonusFirst
		}
		if isBoundary(t, j) {
			score += bonusBoundary
		}
		if prev >= 0 && j == prev+1 {
			score += bonusContiguous
		}
		if t[j] == w[i] {
			score += bonusExactCase
		}
		score -= (j - prev - 1) * penaltySkipped
		prev = j
	}
	return score
}

// Rank returns the indexes of the candidates that match their Word, best
// first, and for each returned index the matched rune indexes of its Target.
// Ties break by SortText (else Label), then Label. When every Word is empty
// the order is the server's SortText order with the first Preselect item on
// top.
func Rank(cands []Candidate) (order []int, matched [][]int) {
	type hit struct {
		i     int
		score int
		m     []int
	}
	hits := make([]hit, 0, len(cands))
	allEmpty := true
	for i, c := range cands {
		if c.Word != "" {
			allEmpty = false
		}
		s, m, ok := Match(c.Word, c.Target)
		if ok {
			hits = append(hits, hit{i, s, m})
		}
	}
	key := func(c Candidate) string {
		if c.SortText != "" {
			return c.SortText
		}
		return c.Label
	}
	sort.SliceStable(hits, func(a, b int) bool {
		ha, hb := hits[a], hits[b]
		if ha.score != hb.score {
			return ha.score > hb.score
		}
		ca, cb := cands[ha.i], cands[hb.i]
		if ka, kb := key(ca), key(cb); ka != kb {
			return ka < kb
		}
		return ca.Label < cb.Label
	})
	if allEmpty {
		for p, h := range hits {
			if cands[h.i].Preselect {
				copy(hits[1:p+1], hits[:p])
				hits[0] = h
				break
			}
		}
	}
	order = make([]int, len(hits))
	matched = make([][]int, len(hits))
	for p, h := range hits {
		order[p] = h.i
		matched[p] = h.m
	}
	return order, matched
}
