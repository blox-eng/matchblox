package app

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
)

// Theme is near-monochrome and warm. Color is an event: the accent marks the
// selected row and the active panel only; status uses muted tints and always
// carries a glyph and a word, never hue alone. Wait marks a match that
// waits for recover.
type Theme struct {
	Text, Muted, Faint, Hair, Accent, AccentWash, Warn, Neg, Wait color.Color
}

var darkTheme = Theme{
	Text:       lipgloss.Color("#EBE6DC"),
	Muted:      lipgloss.Color("#A69D8D"),
	Faint:      lipgloss.Color("#776F60"),
	Hair:       lipgloss.Color("#2E2921"),
	Accent:     lipgloss.Color("#C3A56A"),
	AccentWash: lipgloss.Color("#221D14"),
	Warn:       lipgloss.Color("#B98F44"),
	Neg:        lipgloss.Color("#B0563F"),
	Wait:       lipgloss.Color("#A99CF2"),
}

var lightTheme = Theme{
	Text:       lipgloss.Color("#1C1813"),
	Muted:      lipgloss.Color("#5F5A4C"),
	Faint:      lipgloss.Color("#8A8170"),
	Hair:       lipgloss.Color("#DDD5C3"),
	Accent:     lipgloss.Color("#9A7B3F"),
	AccentWash: lipgloss.Color("#ECE3CF"),
	Warn:       lipgloss.Color("#8A6420"),
	Neg:        lipgloss.Color("#9E4A34"),
	Wait:       lipgloss.Color("#6B5BD6"),
}

// nightTheme is the console while the stoker is in charge: the room goes
// dark blue, one palette whatever the terminal, and only the fires (accent,
// warn, neg and the matches) keep their warmth.
var nightTheme = Theme{
	Text:       lipgloss.Color("#D9DCE3"),
	Muted:      lipgloss.Color("#8E96A8"),
	Faint:      lipgloss.Color("#636B7D"),
	Hair:       lipgloss.Color("#1F2636"),
	Accent:     darkTheme.Accent,
	AccentWash: lipgloss.Color("#18202F"),
	Warn:       darkTheme.Warn,
	Neg:        darkTheme.Neg,
	Wait:       darkTheme.Wait,
}

var (
	nightGround = lipgloss.Color("#0C1019")
	nightInk    = lipgloss.Color("#7C8BB0") // the stoker word and the tab rule
)

type styles struct {
	theme                                 Theme
	text, muted, faint, hair, accent      lipgloss.Style
	label, selected, warn, neg, tabActive lipgloss.Style
	wait                                  lipgloss.Style
	// stoker is the stoker's word in the header, rule the line under the
	// tabs: the night token at night.
	stoker, rule lipgloss.Style
	// ground is painted under every cell; nil leaves the terminal's own.
	ground color.Color
	lit    litColours
}

// litColours draw a change in the review: new code burns, old code is ash,
// and the code itself is in cool tones. Row and Gutter are the background of
// an added line and its numbers, Sign its +, Wash and Word a changed word in
// it; the Ash tokens are the same for a removed line, its changed words
// struck. HunkRow and Hunk draw a hunk's head.
type litColours struct {
	Row, Gutter, Num, Sign, Wash, Word                            color.Color
	AshRow, AshGutter, AshNum, AshSign, AshText, AshWash, AshWord color.Color
	HunkRow, Hunk                                                 color.Color
	Keyword, String, Func, Comment                                color.Color
}

var darkLit = litColours{
	Row: lipgloss.Color("#22180D"), Gutter: lipgloss.Color("#2B1E0F"), Num: lipgloss.Color("#B98F44"),
	Sign: lipgloss.Color("#F5A54A"), Wash: lipgloss.Color("#5A3510"), Word: lipgloss.Color("#FFD27A"),
	AshRow: lipgloss.Color("#17171A"), AshGutter: lipgloss.Color("#1D1D21"), AshNum: lipgloss.Color("#8A8C96"),
	AshSign: lipgloss.Color("#8E96A8"), AshText: lipgloss.Color("#8C8A88"),
	AshWash: lipgloss.Color("#2C2D33"), AshWord: lipgloss.Color("#9A9CA6"),
	HunkRow: lipgloss.Color("#161A22"), Hunk: lipgloss.Color("#8E96A8"),
	Keyword: lipgloss.Color("#A9B6CC"), String: lipgloss.Color("#B9C79E"), Func: lipgloss.Color("#F2EADB"), Comment: lipgloss.Color("#9A907F"),
}

// lightLit is proposed: the owner picks the light values.
var lightLit = litColours{
	Row: lipgloss.Color("#FBEBD3"), Gutter: lipgloss.Color("#F5DFBE"), Num: lipgloss.Color("#7A5418"),
	Sign: lipgloss.Color("#A0500C"), Wash: lipgloss.Color("#F3CB8E"), Word: lipgloss.Color("#5C2E00"),
	AshRow: lipgloss.Color("#EDEBE6"), AshGutter: lipgloss.Color("#E4E2DC"), AshNum: lipgloss.Color("#5F5E66"),
	AshSign: lipgloss.Color("#5C6270"), AshText: lipgloss.Color("#6A6661"),
	AshWash: lipgloss.Color("#DAD8D2"), AshWord: lipgloss.Color("#57565E"),
	HunkRow: lipgloss.Color("#E7EAF0"), Hunk: lipgloss.Color("#4F5870"),
	Keyword: lipgloss.Color("#3E5478"), String: lipgloss.Color("#4D6233"), Func: lipgloss.Color("#2B2418"), Comment: lipgloss.Color("#6E6455"),
}

// tone is the lit colour of a kind of code: one of the four cool tones,
// or nil for the text's own colour.
func (st styles) tone(t chroma.TokenType) color.Color {
	switch {
	case t.InCategory(chroma.Comment):
		return st.lit.Comment
	case t.InSubCategory(chroma.LiteralString):
		return st.lit.String
	case t == chroma.NameFunction || t == chroma.NameFunctionMagic:
		return st.lit.Func
	case t.InCategory(chroma.Keyword):
		return st.lit.Keyword
	}
	return nil
}

func litOf(dark bool) litColours {
	if dark {
		return darkLit
	}
	return lightLit
}

func newStyles(dark bool) styles {
	t := lightTheme
	if dark {
		t = darkTheme
	}
	st := themed(t)
	st.stoker, st.rule = st.accent, st.hair
	st.lit = litOf(dark)
	return st
}

func nightStyles() styles {
	st := themed(nightTheme)
	st.stoker = lipgloss.NewStyle().Foreground(nightInk)
	st.rule, st.ground = st.stoker, nightGround
	st.lit = darkLit
	return st
}

func themed(t Theme) styles {
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	return styles{
		theme:     t,
		text:      fg(t.Text),
		muted:     fg(t.Muted),
		faint:     fg(t.Faint),
		hair:      fg(t.Hair),
		accent:    fg(t.Accent),
		label:     fg(t.Faint),
		selected:  lipgloss.NewStyle().Foreground(t.Text).Background(t.AccentWash),
		warn:      fg(t.Warn),
		neg:       fg(t.Neg),
		wait:      fg(t.Wait),
		tabActive: fg(t.Accent).Underline(true),
	}
}

// The matchbox of the start screen, in the colours of the site's mark.
type markColours struct {
	Top, Left, Right, Tray, Striker, Stick, Flame, Core color.Color
	// The match of each session: the head at rest, the head as it breathes
	// (toward the ground, three steps), the ember of a dying or spent match,
	// and the amber of a flame between its orange and its core.
	Head, Ember, Amber color.Color
	Breath             [3]color.Color
}

var darkMark = markColours{
	Top: lipgloss.Color("#3A3328"), Left: lipgloss.Color("#1C1914"), Right: lipgloss.Color("#2A251D"),
	Tray: lipgloss.Color("#15120E"), Striker: lipgloss.Color("#5A4128"), Stick: lipgloss.Color("#C9A877"),
	Flame: lipgloss.Color("#E8822E"), Core: lipgloss.Color("#FFD27A"),
	Head: lipgloss.Color("#C2452D"), Ember: lipgloss.Color("#9C5A46"), Amber: lipgloss.Color("#F5A54A"),
	Breath: [3]color.Color{lipgloss.Color("#9E3A26"), lipgloss.Color("#7A2F1F"), lipgloss.Color("#572318")},
}

var lightMark = markColours{
	Top: lipgloss.Color("#EFE9DC"), Left: lipgloss.Color("#CFC6AF"), Right: lipgloss.Color("#DED6C3"),
	Tray: lipgloss.Color("#C4BAA2"), Striker: lipgloss.Color("#8C6A43"), Stick: lipgloss.Color("#B8925B"),
	// In daylight the pale core vanishes on the cream ground: a deeper one.
	Flame: lipgloss.Color("#E8822E"), Core: lipgloss.Color("#D69A2A"),
	Head: lipgloss.Color("#B23A24"), Ember: lipgloss.Color("#9E5E4A"), Amber: lipgloss.Color("#DF8E2C"),
	Breath: [3]color.Color{lipgloss.Color("#BF5F4B"), lipgloss.Color("#CD8372"), lipgloss.Color("#DAA899")},
}

// Tokens are the colours the console draws with, by name. The replay maps
// each colour of a frame to its token, so the site can draw it in its theme.
func Tokens(dark bool) map[string]color.Color {
	t, mk, bg := lightTheme, lightMark, lipgloss.Color("#F5F1E7")
	if dark {
		t, mk, bg = darkTheme, darkMark, lipgloss.Color("#0F0D0A")
	}
	return map[string]color.Color{
		"bg": bg, "fg": t.Text, "muted": t.Muted, "faint": t.Faint, "hair": t.Hair,
		"accent": t.Accent, "wash": t.AccentWash, "warn": t.Warn, "neg": t.Neg,
		"mark-top": mk.Top, "mark-left": mk.Left, "mark-right": mk.Right, "mark-tray": mk.Tray,
		"mark-striker": mk.Striker, "mark-stick": mk.Stick, "flame": mk.Flame, "flame-core": mk.Core,
		"flame-amber": mk.Amber, "match-head": mk.Head, "match-ember": mk.Ember,
		"match-breath-1": mk.Breath[0], "match-breath-2": mk.Breath[1], "match-breath-3": mk.Breath[2],
		"night-bg": nightGround, "night-fg": nightTheme.Text, "night-muted": nightTheme.Muted,
		"night-faint": nightTheme.Faint, "night-hair": nightTheme.Hair, "night-wash": nightTheme.AccentWash,
		"night": nightInk,
	}
}
