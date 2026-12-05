// Package mark draws the matchblox mark, "the dots": four match heads in a
// 2×2 square. It writes every colour set as SVG, PNG, ICO and app icon, and
// is the one source of those files (DESIGN.md §3).
package mark

//go:generate go run ../../cmd/markgen -root ../..

import (
	"fmt"
	"strings"
)

// Head is the colour of one match head: its gradient stops at 0, .55 and 1.
// A lit head glows.
type Head struct {
	Name  string
	Stops [3]string
	Lit   bool
}

var heads = map[string]Head{}

func init() {
	for _, h := range []Head{
		{"red", [3]string{"#ff8a5c", "#e2603d", "#b8432a"}, true},
		{"amber", [3]string{"#fff3c4", "#ffd58a", "#e0a24a"}, true},
		{"black", [3]string{"#3a332b", "#1c1914", "#0c0a08"}, false},
		{"blue", [3]string{"#a9c2ff", "#7c8bb0", "#4d5a7c"}, true},
		{"green", [3]string{"#9fe3a6", "#4caf6a", "#2d7a45"}, true},
		{"white", [3]string{"#ffffff", "#efe9dd", "#c9c0ae"}, false},
		{"pink", [3]string{"#ffc2d6", "#f08aab", "#c25a7d"}, true},
		{"orange", [3]string{"#ffc27a", "#f28a2e", "#b85c15"}, true},
		{"gold", [3]string{"#fff0b8", "#e8c25a", "#a8832a"}, true},
		{"teal", [3]string{"#a8efe6", "#3fb5a8", "#21786f"}, true},
		{"violet", [3]string{"#d6c4ff", "#9a7be6", "#6447b0"}, true},
		{"ice", [3]string{"#f2fbff", "#bfe3f2", "#86b6cc"}, false},
	} {
		heads[h.Name] = h
	}
}

// Set is one colour set: its heads top-left, top-right, bottom-left, bottom-right.
type Set struct {
	Slug  string
	Name  string
	Heads [4]string
}

// Sets are every colour set; the first is the mark.
var Sets = []Set{
	{"four-red", "Four red", [4]string{"red", "red", "red", "red"}},
	{"one-dark", "Three red, one dark", [4]string{"red", "red", "red", "black"}},
	{"one-lit", "One lit", [4]string{"red", "amber", "red", "red"}},
	{"two-and-two", "Two and two", [4]string{"red", "amber", "amber", "red"}},
	{"ember", "Ember", [4]string{"black", "black", "black", "red"}},
	{"winter", "Winter", [4]string{"red", "ice", "ice", "red"}},
	{"holidays", "Holidays", [4]string{"red", "green", "green", "red"}},
	{"night-blue", "Night blue", [4]string{"blue", "red", "red", "blue"}},
	{"spring", "Spring", [4]string{"pink", "green", "green", "pink"}},
	{"summer", "Summer", [4]string{"orange", "gold", "gold", "orange"}},
	{"autumn", "Autumn", [4]string{"orange", "red", "red", "gold"}},
	{"halloween", "Halloween", [4]string{"orange", "black", "black", "orange"}},
	{"sea", "Sea", [4]string{"red", "red", "red", "teal"}},
	{"violet", "Violet", [4]string{"red", "violet", "red", "red"}},
	{"monochrome", "Monochrome", [4]string{"white", "white", "white", "white"}},
	{"inverse", "Inverse", [4]string{"black", "red", "black", "black"}},
}

// Ground is what the mark stands on: it sets the rings of the unlit heads.
type Ground int

const (
	Dark Ground = iota
	Light
)

// The site's grounds (DESIGN.md §2.2); an app icon stands on the dark one.
var groundColor = [2]string{Dark: "#0F0D0A", Light: "#F5F1E7"}

const (
	ringOnDark  = "#4a443b"
	ringOnLight = "#cbbfa9"
	radius      = 6.0
	bloomSigma  = 1.8
)

var centres = [4][2]float64{{13, 13}, {27, 13}, {13, 27}, {27, 27}}

// ring is the stroke of an unlit head on ground g, or "" for none.
func ring(h Head, g Ground) string {
	switch h.Name {
	case "black":
		if g == Dark {
			return ringOnDark
		}
		return ringOnLight
	case "white", "ice":
		if g == Light {
			return ringOnLight
		}
	}
	return ""
}

// ringClass names the ring of a head whose ground the page chooses:
// k for black, w for white and ice.
func ringClass(h Head) string {
	switch h.Name {
	case "black":
		return "k"
	case "white", "ice":
		return "w"
	}
	return ""
}

// SVG is the mark of set s on ground g.
func SVG(s Set, g Ground) []byte {
	return []byte(draw(s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40" role="img" aria-label="matchblox">`, "", func(h Head) string {
		if c := ring(h, g); c != "" {
			return fmt.Sprintf(` stroke="%s"`, c)
		}
		return ""
	}) + "\n")
}

// AutoSVG is the mark of set s that follows the system's light or dark mode.
func AutoSVG(s Set) []byte {
	k, w := used(s)
	var light, dark string
	if k {
		light += ".k{stroke:" + ringOnLight + "}"
		dark += ".k{stroke:" + ringOnDark + "}"
	}
	if w {
		light += ".w{stroke:" + ringOnLight + "}"
		dark += ".w{stroke:none}"
	}
	style := ""
	if light != "" {
		style = "<style>" + light + "@media (prefers-color-scheme:dark){" + dark + "}</style>"
	}
	return []byte(draw(s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40" role="img" aria-label="matchblox">`, style, func(h Head) string {
		if c := ringClass(h); c != "" {
			return fmt.Sprintf(` class="%s"`, c)
		}
		return ""
	}) + "\n")
}

// InlineSVG is the mark of set s for a page's own markup: the page's
// stylesheet strokes the rings (.mark .ring-k, .mark .ring-w), so the mark
// follows the page's theme switch.
func InlineSVG(s Set) string {
	return draw(s, `<svg class="mark" viewBox="0 0 40 40" aria-hidden="true">`, "", func(h Head) string {
		if c := ringClass(h); c != "" {
			return fmt.Sprintf(` class="ring-%s"`, c)
		}
		return ""
	})
}

func used(s Set) (k, w bool) {
	for _, name := range s.Heads {
		switch ringClass(heads[name]) {
		case "k":
			k = true
		case "w":
			w = true
		}
	}
	return k, w
}

func draw(s Set, open, style string, stroke func(Head) string) string {
	var b strings.Builder
	b.WriteString(open)
	b.WriteString(style)
	b.WriteString("<defs>")
	done := map[string]bool{}
	lit := false
	for _, name := range s.Heads {
		h := heads[name]
		lit = lit || h.Lit
		if done[name] {
			continue
		}
		done[name] = true
		fmt.Fprintf(&b, `<radialGradient id="mb-%s" cx="50%%" cy="42%%" r="58%%"><stop offset="0" stop-color="%s"/><stop offset=".55" stop-color="%s"/><stop offset="1" stop-color="%s"/></radialGradient>`,
			name, h.Stops[0], h.Stops[1], h.Stops[2])
	}
	if lit {
		fmt.Fprintf(&b, `<filter id="mb-bloom" x="-50%%" y="-50%%" width="200%%" height="200%%"><feGaussianBlur stdDeviation="%g" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>`, bloomSigma)
	}
	b.WriteString("</defs>")
	for i, name := range s.Heads {
		h := heads[name]
		fmt.Fprintf(&b, `<circle cx="%g" cy="%g" r="%g" fill="url(#mb-%s)"`, centres[i][0], centres[i][1], radius, name)
		if h.Lit {
			b.WriteString(` filter="url(#mb-bloom)"`)
		}
		b.WriteString(stroke(h))
		b.WriteString("/>")
	}
	b.WriteString("</svg>")
	return b.String()
}
