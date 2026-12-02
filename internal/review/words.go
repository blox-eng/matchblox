package review

import "unicode"

// minShared is the part of a line's words that must stay for its changes to be marked.
const minShared = 0.4

// maxCells caps a pair's LCS table, which grows as the product of the token counts.
const maxCells = 250_000

type token struct {
	from, to int
	space    bool
}

// Mark marks the changed words in each removed line and the added line paired with it.
// Each run of removed lines pairs, in order, with the run of added lines after it.
func Mark(h *Hunk) {
	lines := h.Lines
	for i := 0; i < len(lines); {
		if lines[i].Kind != "del" {
			i++
			continue
		}
		dels := i
		for i < len(lines) && lines[i].Kind == "del" {
			i++
		}
		adds := i
		for i < len(lines) && lines[i].Kind == "add" {
			i++
		}
		for k := 0; dels+k < adds && adds+k < i; k++ {
			markPair(&lines[dels+k], &lines[adds+k])
		}
	}
}

func markPair(old, new *Line) {
	a, b := tokens(old.Text), tokens(new.Text)
	if len(a)*len(b) > maxCells {
		return
	}
	keptA, keptB, shared := common(old.Text, new.Text, a, b)
	if float64(shared) < minShared*float64(max(words(a), words(b))) {
		return
	}
	old.Marks = spans(a, keptA)
	new.Marks = spans(b, keptB)
}

func tokens(s string) []token {
	var ts []token
	rs := []rune(s)
	pos := make([]int, 0, len(rs)+1)
	for i := range s {
		pos = append(pos, i)
	}
	pos = append(pos, len(s))
	for i := 0; i < len(rs); {
		j := i + 1
		switch r := rs[i]; {
		case unicode.IsSpace(r):
			for j < len(rs) && unicode.IsSpace(rs[j]) {
				j++
			}
		case isWord(r):
			for j < len(rs) && isWord(rs[j]) {
				j++
			}
		}
		ts = append(ts, token{from: pos[i], to: pos[j], space: unicode.IsSpace(rs[i])})
		i = j
	}
	return ts
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func words(ts []token) int {
	n := 0
	for _, t := range ts {
		if !t.space {
			n++
		}
	}
	return n
}

// common finds the longest common token sequence and returns which tokens of
// each side it keeps and how many kept tokens are not space.
func common(sa, sb string, a, b []token) (keptA, keptB []bool, shared int) {
	text := func(s string, t token) string { return s[t.from:t.to] }
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if text(sa, a[i]) == text(sb, b[j]) {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	keptA, keptB = make([]bool, n), make([]bool, m)
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case text(sa, a[i]) == text(sb, b[j]):
			keptA[i], keptB[j] = true, true
			if !a[i].space {
				shared++
			}
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			i++
		default:
			j++
		}
	}
	return keptA, keptB, shared
}

// spans joins changed tokens across a changed space or a single kept space;
// a span never starts or ends on space.
func spans(ts []token, kept []bool) []Span {
	changed := func(i int) bool { return i < len(ts) && !kept[i] && !ts[i].space }
	joins := func(i int) bool {
		return ts[i].space && (!kept[i] || ts[i].to-ts[i].from == 1) && changed(i+1)
	}
	var out []Span
	for i := 0; i < len(ts); i++ {
		if !changed(i) {
			continue
		}
		s := Span{From: ts[i].from, To: ts[i].to}
		for i+1 < len(ts) && (changed(i+1) || joins(i+1)) {
			i++
			s.To = ts[i].to
		}
		out = append(out, s)
	}
	return out
}
