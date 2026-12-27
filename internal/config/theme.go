package config

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

type StyleDef struct {
	Fg     string `json:"fg,omitempty"`
	Bg     string `json:"bg,omitempty"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
}

type BorderChars struct {
	Horizontal  string `json:"horizontal"`
	Vertical    string `json:"vertical"`
	TopLeft     string `json:"topLeft"`
	TopRight    string `json:"topRight"`
	BottomLeft  string `json:"bottomLeft"`
	BottomRight string `json:"bottomRight"`
	TopTee      string `json:"topTee"`
	BottomTee   string `json:"bottomTee"`
	LeftTee     string `json:"leftTee"`
	RightTee    string `json:"rightTee"`
	Cross       string `json:"cross,omitempty"`
}

type TabStyles struct {
	Active   StyleDef `json:"active"`
	Inactive StyleDef `json:"inactive"`
	Selected StyleDef `json:"selected"`
}

type SidebarStyles struct {
	Header   StyleDef `json:"header"`
	Item     StyleDef `json:"item"`
	Selected StyleDef `json:"selected"`
}

type DialogStyles struct {
	Input    StyleDef `json:"input"`
	Item     StyleDef `json:"item"`
	Selected StyleDef `json:"selected"`
	Muted    StyleDef `json:"muted"`
}

type InputStyles struct {
	Item        StyleDef `json:"item"`
	Placeholder StyleDef `json:"placeholder"`
	Action      StyleDef `json:"action"`
}

type ButtonStyles struct {
	Item    StyleDef `json:"item"`
	Focused StyleDef `json:"focused"`
	Filled  StyleDef `json:"filled"`
	Inverse StyleDef `json:"inverse"`
}

type MenuStyles struct {
	Item   StyleDef `json:"item"`
	Active StyleDef `json:"active"`
}

type DiagnosticStyles struct {
	Error   StyleDef `json:"error"`
	Warning StyleDef `json:"warning"`
	Info    StyleDef `json:"info"`
	Hint    StyleDef `json:"hint"`
}

type EditorStyles struct {
	DebugBreakpoint   StyleDef         `json:"debugBreakpoint,omitempty"`
	DebugExecution    StyleDef         `json:"debugExecution,omitempty"`
	LineNumber        StyleDef         `json:"lineNumber"`
	IndentGuide       StyleDef         `json:"indentGuide,omitempty"`
	IndentGuideActive StyleDef         `json:"indentGuideActive,omitempty"`
	ActiveLine        StyleDef         `json:"activeLine"`
	Selection         StyleDef         `json:"selection"`
	SearchMatch       StyleDef         `json:"searchMatch"`
	SearchActive      StyleDef         `json:"searchActive"`
	BracketMatch      StyleDef         `json:"bracketMatch"`
	BracketColors     []string         `json:"bracketColors,omitempty"`
	Diagnostics       DiagnosticStyles `json:"diagnostics"`
	// Highlight and HighlightStrong are the backgrounds plugins decorate
	// lines and text with.
	Highlight       StyleDef `json:"highlight,omitempty"`
	HighlightStrong StyleDef `json:"highlightStrong,omitempty"`
	// Note styles the rows of text plugins draw between lines.
	Note StyleDef `json:"note,omitempty"`
}

type DiffStyles struct {
	Added             StyleDef `json:"added"`
	Deleted           StyleDef `json:"deleted"`
	Modified          StyleDef `json:"modified"`
	Current           StyleDef `json:"current,omitempty"`
	Incoming          StyleDef `json:"incoming,omitempty"`
	CurrentMarker     StyleDef `json:"-"`
	IncomingMarker    StyleDef `json:"-"`
	CollapsedEmphasis StyleDef `json:"collapsedEmphasis,omitempty"`
	CollapsedHover    StyleDef `json:"collapsedHover,omitempty"`
	// Collapsed is retained for themes created against the original collapsed-gap contract.
	// Deprecated: use CollapsedHover.
	Collapsed      StyleDef `json:"collapsed,omitempty"`
	GutterAdded    StyleDef `json:"gutterAdded,omitempty"`
	GutterDeleted  StyleDef `json:"gutterDeleted,omitempty"`
	GutterModified StyleDef `json:"gutterModified,omitempty"`
	GutterBookmark StyleDef `json:"gutterBookmark,omitempty"`
}

type SyntaxStyles struct {
	Comment     StyleDef `json:"comment"`
	String      StyleDef `json:"string"`
	Keyword     StyleDef `json:"keyword"`
	Number      StyleDef `json:"number"`
	Operator    StyleDef `json:"operator"`
	Function    StyleDef `json:"function"`
	Type        StyleDef `json:"type"`
	Builtin     StyleDef `json:"builtin"`
	Variable    StyleDef `json:"variable"`
	Punctuation StyleDef `json:"punctuation"`
	Tag         StyleDef `json:"tag"`
	Attribute   StyleDef `json:"attribute"`

	// The finer slots below are optional. ResolveColors fills an unset slot
	// from the broader style it refines, so older themes render unchanged.
	Regexp        StyleDef `json:"regexp,omitempty"`
	Heading       StyleDef `json:"heading,omitempty"`
	Bold          StyleDef `json:"bold,omitempty"`
	Italic        StyleDef `json:"italic,omitempty"`
	Quote         StyleDef `json:"quote,omitempty"`
	Inserted      StyleDef `json:"inserted,omitempty"`
	Deleted       StyleDef `json:"deleted,omitempty"`
	Invalid       StyleDef `json:"invalid,omitempty"`
	Control       StyleDef `json:"control,omitempty"`
	Storage       StyleDef `json:"storage,omitempty"`
	Constant      StyleDef `json:"constant,omitempty"`
	Escape        StyleDef `json:"escape,omitempty"`
	Parameter     StyleDef `json:"parameter,omitempty"`
	Property      StyleDef `json:"property,omitempty"`
	Self          StyleDef `json:"self,omitempty"`
	Namespace     StyleDef `json:"namespace,omitempty"`
	Decorator     StyleDef `json:"decorator,omitempty"`
	Link          StyleDef `json:"link,omitempty"`
	Code          StyleDef `json:"code,omitempty"`
	Interpolation StyleDef `json:"interpolation,omitempty"`
	Selector      StyleDef `json:"selector,omitempty"`
	// ReadonlyVariable is a const or enum member name, which VS Code themes
	// color apart from ordinary variables.
	ReadonlyVariable StyleDef `json:"readonlyVariable,omitempty"`
}

// TokenColor is one VS Code tokenColors entry, in VS Code's own shape so rules
// can be copied from a VS Code theme unchanged.
type TokenColor struct {
	Name     string        `json:"name,omitempty"`
	Scope    TokenScopes   `json:"scope"`
	Settings TokenSettings `json:"settings"`
}

// TokenSettings leaves FontStyle nil when absent: an explicit "" resets an
// inherited font style, while an absent one keeps it.
type TokenSettings struct {
	Foreground string  `json:"foreground,omitempty"`
	FontStyle  *string `json:"fontStyle,omitempty"`
}

// TokenScopes accepts a selector string, possibly comma-separated, or a list.
type TokenScopes []string

func (s *TokenScopes) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*s = nil
		for _, part := range strings.Split(one, ",") {
			if part = strings.TrimSpace(part); part != "" {
				*s = append(*s, part)
			}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*s = nil
	for _, part := range many {
		if part = strings.TrimSpace(part); part != "" {
			*s = append(*s, part)
		}
	}
	return nil
}

type FileIconStyles struct {
	Red     StyleDef `json:"red"`
	Yellow  StyleDef `json:"yellow"`
	Green   StyleDef `json:"green"`
	Cyan    StyleDef `json:"cyan"`
	Blue    StyleDef `json:"blue"`
	Magenta StyleDef `json:"magenta"`
}

type TerminalColors struct {
	Foreground    string `json:"foreground,omitempty"`
	Background    string `json:"background,omitempty"`
	Black         string `json:"black,omitempty"`
	Red           string `json:"red,omitempty"`
	Green         string `json:"green,omitempty"`
	Yellow        string `json:"yellow,omitempty"`
	Blue          string `json:"blue,omitempty"`
	Magenta       string `json:"magenta,omitempty"`
	Cyan          string `json:"cyan,omitempty"`
	White         string `json:"white,omitempty"`
	BrightBlack   string `json:"brightBlack,omitempty"`
	BrightRed     string `json:"brightRed,omitempty"`
	BrightGreen   string `json:"brightGreen,omitempty"`
	BrightYellow  string `json:"brightYellow,omitempty"`
	BrightBlue    string `json:"brightBlue,omitempty"`
	BrightMagenta string `json:"brightMagenta,omitempty"`
	BrightCyan    string `json:"brightCyan,omitempty"`
	BrightWhite   string `json:"brightWhite,omitempty"`
	// Selection is the highlight background for selected terminal text; it
	// inherits editor.selection.bg when empty.
	Selection string `json:"selection,omitempty"`
}

func DefaultTerminalColors() TerminalColors {
	return TerminalColors{
		Black:         "#1e1e1e",
		Red:           "#f44747",
		Green:         "#6a9955",
		Yellow:        "#d7ba7d",
		Blue:          "#569cd6",
		Magenta:       "#c586c0",
		Cyan:          "#4ec9b0",
		White:         "#d4d4d4",
		BrightBlack:   "#808080",
		BrightRed:     "#f14c4c",
		BrightGreen:   "#73c991",
		BrightYellow:  "#e2c08d",
		BrightBlue:    "#6cb6ff",
		BrightMagenta: "#d670d6",
		BrightCyan:    "#58d1c9",
		BrightWhite:   "#e5e5e5",
	}
}

// ANSIPalette returns the 16 ANSI colors as an ordered array [0..15].
func (tc TerminalColors) ANSIPalette() [16]string {
	return [16]string{
		tc.Black, tc.Red, tc.Green, tc.Yellow,
		tc.Blue, tc.Magenta, tc.Cyan, tc.White,
		tc.BrightBlack, tc.BrightRed, tc.BrightGreen, tc.BrightYellow,
		tc.BrightBlue, tc.BrightMagenta, tc.BrightCyan, tc.BrightWhite,
	}
}

func (tc TerminalColors) ColorByName(name string) string {
	switch name {
	case "black":
		return tc.Black
	case "red":
		return tc.Red
	case "green":
		return tc.Green
	case "yellow":
		return tc.Yellow
	case "blue":
		return tc.Blue
	case "magenta":
		return tc.Magenta
	case "cyan":
		return tc.Cyan
	case "white":
		return tc.White
	case "brightBlack":
		return tc.BrightBlack
	case "brightRed":
		return tc.BrightRed
	case "brightGreen":
		return tc.BrightGreen
	case "brightYellow":
		return tc.BrightYellow
	case "brightBlue":
		return tc.BrightBlue
	case "brightMagenta":
		return tc.BrightMagenta
	case "brightCyan":
		return tc.BrightCyan
	case "brightWhite":
		return tc.BrightWhite
	}
	return ""
}

type HoverStyles struct {
	Bold      StyleDef `json:"bold"`
	Italic    StyleDef `json:"italic"`
	Code      StyleDef `json:"code"`
	Highlight StyleDef `json:"highlight,omitempty"`
}

type ThemeConfig struct {
	Default  StyleDef `json:"default"`
	Muted    StyleDef `json:"muted"`
	Success  StyleDef `json:"success"`
	Danger   StyleDef `json:"danger"`
	Warning  StyleDef `json:"warning"`
	Conflict StyleDef `json:"conflict"`
	// Derived by ResolveColors, not theme-file settings.
	SuccessStaged  StyleDef      `json:"-"`
	DangerStaged   StyleDef      `json:"-"`
	WarningStaged  StyleDef      `json:"-"`
	ConflictStaged StyleDef      `json:"-"`
	StatusBar      StyleDef      `json:"statusBar"`
	CommitHeader   StyleDef      `json:"commitHeader"`
	Tabs           TabStyles     `json:"tabs"`
	Sidebar        SidebarStyles `json:"sidebar"`
	Dialog         DialogStyles  `json:"dialog"`
	Editor         EditorStyles  `json:"editor"`
	Menu           MenuStyles    `json:"menu"`
	Input          InputStyles   `json:"input"`
	Button         ButtonStyles  `json:"button"`
	Hover          HoverStyles   `json:"hover"`
	Border         StyleDef      `json:"border"`
	BorderActive   StyleDef      `json:"borderActive"`
	BorderHover    StyleDef      `json:"borderHover"`
	Diff           DiffStyles    `json:"diff"`
	Scrollbar      StyleDef      `json:"scrollbar"`
	Syntax         SyntaxStyles  `json:"syntax"`
	// TokenColors are VS Code theme rules, matched against TextMate scopes
	// ahead of Syntax. Tokens no rule matches use Syntax.
	TokenColors []TokenColor   `json:"tokenColors,omitempty"`
	FileIcons   FileIconStyles `json:"fileIcons"`
	Borders     BorderChars    `json:"borders"`
	Terminal    TerminalColors `json:"terminal,omitempty"`
}

func DefaultTheme() ThemeConfig {
	t := ThemeConfig{
		Terminal: DefaultTerminalColors(),
		Default:  StyleDef{Fg: "#fafafa", Bg: "#1f1f1f"},
		Muted:    StyleDef{Fg: "#888888"},

		Menu: MenuStyles{
			Active: StyleDef{Fg: "#ffffff", Bg: "#505050", Bold: true},
		},
		StatusBar: StyleDef{},

		Tabs: TabStyles{
			Active:   StyleDef{Fg: "#ffffff", Bold: true},
			Inactive: StyleDef{Fg: "#999999"},
		},

		Sidebar: SidebarStyles{
			Header:   StyleDef{Fg: "#ffffff", Bold: true},
			Selected: StyleDef{Fg: "#ffffff", Bg: "#37373d"},
		},

		Dialog: DialogStyles{
			Selected: StyleDef{Fg: "#ffffff", Bg: "#37373d"},
		},

		Border: StyleDef{Fg: "#555555"},

		Editor: EditorStyles{
			ActiveLine:    StyleDef{Bg: "#282828"},
			Selection:     StyleDef{Bg: "#434343"},
			LineNumber:    StyleDef{Fg: "#999999"},
			SearchMatch:   StyleDef{Bg: "#623800"},
			SearchActive:  StyleDef{Bg: "#9e6a03"},
			BracketMatch:  StyleDef{Bg: "#3a3a3a"},
			BracketColors: []string{"yellow", "magenta", "blue"},
		},
		Scrollbar: StyleDef{Fg: "#999999", Bg: "#555555"},
		Diff: DiffStyles{
			CollapsedEmphasis: StyleDef{Bold: true},
		},

		Syntax: SyntaxStyles{
			Comment:     StyleDef{Fg: "#6a9955"},
			String:      StyleDef{Fg: "#ce9178"},
			Keyword:     StyleDef{Fg: "#569cd6"},
			Number:      StyleDef{Fg: "#b5cea8"},
			Operator:    StyleDef{Fg: "#d4d4d4"},
			Function:    StyleDef{Fg: "#dcdcaa"},
			Type:        StyleDef{Fg: "#4ec9b0"},
			Builtin:     StyleDef{Fg: "#4ec9b0"},
			Variable:    StyleDef{Fg: "#9cdcfe"},
			Punctuation: StyleDef{Fg: "#d4d4d4"},
			Tag:         StyleDef{Fg: "#569cd6"},
			Attribute:   StyleDef{Fg: "#9cdcfe"},
		},

		Borders: BorderChars{
			Horizontal:  "─",
			Vertical:    "│",
			TopLeft:     "╭",
			TopRight:    "╮",
			BottomLeft:  "╰",
			BottomRight: "╯",
			TopTee:      "┬",
			BottomTee:   "┴",
			LeftTee:     "├",
			RightTee:    "┤",
		},
	}
	return t
}

func (t *ThemeConfig) resolveMergeSide(side *StyleDef, accent string) StyleDef {
	fillFg(side, accent)
	fillBg(side, mixThemeColor(t.Default.Bg, side.Fg, 0.15, t.Default.Bg))
	marker := *side
	marker.Bg = mixThemeColor(t.Default.Bg, side.Fg, 0.30, side.Bg)
	marker.Fg = contrastSafeForeground(side.Fg, marker.Bg, t.Default.Fg)
	return marker
}

func (t *ThemeConfig) ResolveColors() {
	fillFg(&t.CommitHeader, t.Default.Fg)
	fillBg(&t.CommitHeader, t.Default.Bg)
	fillFg(&t.Dialog.Muted, t.Muted.Fg)
	fillBg(&t.Input.Item, t.Default.Bg)
	fillFg(&t.Input.Item, t.Default.Fg)
	fillFg(&t.Input.Placeholder, t.Muted.Fg)
	fillFg(&t.Input.Action, t.Muted.Fg)
	fillBg(&t.Button.Item, t.Default.Bg)
	fillFg(&t.Button.Item, t.Default.Fg)
	fillBg(&t.Button.Focused, t.Sidebar.Selected.Bg)
	fillFg(&t.Button.Focused, t.Sidebar.Selected.Fg)
	fillBg(&t.Button.Filled, t.Editor.ActiveLine.Bg)
	fillBg(&t.Button.Filled, mixThemeColor(t.Default.Bg, t.Default.Fg, 0.12, ""))
	fillFg(&t.Button.Filled, t.Default.Fg)
	fillBg(&t.Button.Inverse, t.Default.Fg)
	fillFg(&t.Button.Inverse, t.Default.Bg)
	fillFg(&t.BorderActive, t.Default.Fg)
	fillFg(&t.BorderHover, t.BorderActive.Fg)
	fillBg(&t.Diff.Added, "#1e2e1e")
	fillBg(&t.Diff.Deleted, "#2e1e1e")
	fillBg(&t.Diff.Modified, "#2e2e1e")
	t.Diff.CurrentMarker = t.resolveMergeSide(&t.Diff.Current, t.Terminal.Green)
	t.Diff.IncomingMarker = t.resolveMergeSide(&t.Diff.Incoming, t.Terminal.Blue)
	fillFg(&t.Diff.CollapsedEmphasis, t.Default.Fg)
	emphasisBg := t.Diff.CollapsedEmphasis.Bg
	if emphasisBg == "" {
		emphasisBg = t.Default.Bg
	}
	t.Diff.CollapsedEmphasis.Fg = contrastSafeForeground(t.Diff.CollapsedEmphasis.Fg, emphasisBg, t.Default.Fg)
	if t.Diff.CollapsedHover == (StyleDef{}) && t.Diff.Collapsed != (StyleDef{}) {
		t.Diff.CollapsedHover = t.Diff.Collapsed
	}
	fillBg(&t.Diff.CollapsedHover, t.Editor.ActiveLine.Bg)
	fillFg(&t.Diff.GutterAdded, "#73c991")
	fillFg(&t.Diff.GutterDeleted, "#f14c4c")
	fillFg(&t.Diff.GutterModified, "#e2c08d")
	t.Diff.GutterAdded.Fg = contrastSafeForeground(t.Diff.GutterAdded.Fg, t.Diff.Added.Bg, t.Default.Fg)
	t.Diff.GutterDeleted.Fg = contrastSafeForeground(t.Diff.GutterDeleted.Fg, t.Diff.Deleted.Bg, t.Default.Fg)
	fillFg(&t.Diff.GutterBookmark, "#3794ff")
	fillBg(&t.Editor.Highlight, mixThemeColor(t.Default.Bg, t.Diff.GutterBookmark.Fg, 0.15, t.Editor.ActiveLine.Bg))
	fillBg(&t.Editor.HighlightStrong, mixThemeColor(t.Default.Bg, t.Diff.GutterBookmark.Fg, 0.30, t.Editor.ActiveLine.Bg))
	fillBg(&t.Editor.Note, mixThemeColor(t.Default.Bg, t.Diff.GutterBookmark.Fg, 0.10, t.Editor.ActiveLine.Bg))
	fillFg(&t.Editor.IndentGuide, t.Editor.LineNumber.Fg)
	fillFg(&t.Editor.IndentGuideActive, mixThemeColor(t.Editor.IndentGuide.Fg, t.Default.Fg, 0.45, t.Editor.IndentGuide.Fg))
	fillFg(&t.Editor.DebugBreakpoint, "#f14c4c")
	fillFg(&t.Editor.DebugExecution, "#ffd700")
	fillFg(&t.Editor.Note, t.Default.Fg)
	fillFg(&t.Success, "#73c991")
	fillFg(&t.Danger, "#f14c4c")
	fillFg(&t.Warning, "#e2c08d")
	fillFg(&t.Conflict, "#c586c0")
	t.SuccessStaged = fadeStyleDef(t.Success, t.Default.Bg)
	t.DangerStaged = fadeStyleDef(t.Danger, t.Default.Bg)
	t.WarningStaged = fadeStyleDef(t.Warning, t.Default.Bg)
	t.ConflictStaged = fadeStyleDef(t.Conflict, t.Default.Bg)
	fillFg(&t.Editor.Diagnostics.Error, t.Danger.Fg)
	fillFg(&t.Editor.Diagnostics.Warning, t.Warning.Fg)
	fillFg(&t.Editor.Diagnostics.Info, t.Default.Fg)
	fillFg(&t.Editor.Diagnostics.Hint, t.Default.Fg)
	if !t.Hover.Bold.Bold {
		t.Hover.Bold.Bold = true
	}
	if !t.Hover.Italic.Italic {
		t.Hover.Italic.Italic = true
	}
	fillFg(&t.Hover.Bold, t.Default.Fg)
	fillFg(&t.Hover.Italic, t.Default.Fg)
	fillFg(&t.Hover.Code, t.Syntax.String.Fg)
	fillFg(&t.FileIcons.Red, t.Terminal.Red)
	fillFg(&t.FileIcons.Yellow, t.Terminal.Yellow)
	fillFg(&t.FileIcons.Green, t.Terminal.Green)
	fillFg(&t.FileIcons.Cyan, t.Terminal.Cyan)
	fillFg(&t.FileIcons.Blue, t.Terminal.Blue)
	fillFg(&t.FileIcons.Magenta, t.Terminal.Magenta)
	if t.Terminal.Selection == "" {
		t.Terminal.Selection = t.Editor.Selection.Bg
	}
	t.resolveSyntax()
	fillFg(&t.Hover.Highlight, t.popupHighlight())
}

func (t *ThemeConfig) popupHighlight() string {
	text := t.Dialog.Item.Fg
	if text == "" {
		text = t.Default.Fg
	}
	for _, color := range []string{t.Syntax.Parameter.Fg, t.Syntax.Type.Fg, t.Syntax.String.Fg} {
		if color != "" && !strings.EqualFold(color, text) {
			return color
		}
	}
	return text
}

func (t *ThemeConfig) resolveSyntax() {
	s := &t.Syntax
	inherit(&s.Regexp, s.String)
	if s.Heading == (StyleDef{}) {
		s.Heading = s.Keyword
		s.Heading.Bold = true
	}
	inherit(&s.Bold, StyleDef{Fg: t.Default.Fg, Bold: true})
	inherit(&s.Italic, StyleDef{Fg: t.Default.Fg, Italic: true})
	inherit(&s.Quote, s.Comment)
	inherit(&s.Inserted, t.Diff.Added)
	inherit(&s.Deleted, t.Diff.Deleted)
	inherit(&s.Invalid, StyleDef{Fg: t.Danger.Fg})
	inherit(&s.Control, s.Keyword)
	inherit(&s.Storage, s.Keyword)
	inherit(&s.Constant, s.Keyword)
	inherit(&s.Escape, s.String)
	inherit(&s.Parameter, s.Variable)
	inherit(&s.Property, s.Variable)
	inherit(&s.Self, s.Keyword)
	inherit(&s.Namespace, s.Type)
	inherit(&s.Decorator, s.Function)
	inherit(&s.Link, s.String)
	inherit(&s.Code, s.String)
	inherit(&s.Interpolation, s.Punctuation)
	inherit(&s.Selector, s.Tag)
	inherit(&s.ReadonlyVariable, s.Variable)
}

// inherit copies parent into an entirely unset style, so a theme that sets
// only some fields of a slot keeps exactly what it chose.
func inherit(s *StyleDef, parent StyleDef) {
	if *s == (StyleDef{}) {
		*s = parent
	}
}

func fillFg(s *StyleDef, color string) {
	if s.Fg == "" {
		s.Fg = color
	}
}

func fillBg(s *StyleDef, color string) {
	if s.Bg == "" {
		s.Bg = color
	}
}

type themeRGB struct {
	r float64
	g float64
	b float64
}

func parseThemeRGB(color string) (themeRGB, bool) {
	decoded, err := hex.DecodeString(strings.TrimPrefix(color, "#"))
	if err != nil || len(decoded) != 3 {
		return themeRGB{}, false
	}
	return themeRGB{r: float64(decoded[0]), g: float64(decoded[1]), b: float64(decoded[2])}, true
}

func themeRelativeLuminance(color themeRGB) float64 {
	channel := func(value float64) float64 {
		value /= 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(color.r) + 0.7152*channel(color.g) + 0.0722*channel(color.b)
}

func themeContrast(foreground, background themeRGB) float64 {
	foregroundLuminance := themeRelativeLuminance(foreground)
	backgroundLuminance := themeRelativeLuminance(background)
	if foregroundLuminance < backgroundLuminance {
		foregroundLuminance, backgroundLuminance = backgroundLuminance, foregroundLuminance
	}
	return (foregroundLuminance + 0.05) / (backgroundLuminance + 0.05)
}

func formatThemeRGB(color themeRGB) string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(color.r)), int(math.Round(color.g)), int(math.Round(color.b)))
}

// stagedFadeAmount blends a status color toward the background to fake a
// dimmed variant, since terminals don't support real alpha/opacity.
const stagedFadeAmount = 0.45

// mixThemeColor moves base toward accent by amount, or returns fallback when
// either color is not #rrggbb.
func mixThemeColor(base, accent string, amount float64, fallback string) string {
	b, bOK := parseThemeRGB(base)
	a, aOK := parseThemeRGB(accent)
	if !bOK || !aOK {
		return fallback
	}
	return formatThemeRGB(themeRGB{
		r: b.r + (a.r-b.r)*amount,
		g: b.g + (a.g-b.g)*amount,
		b: b.b + (a.b-b.b)*amount,
	})
}

func fadeStyleDef(base StyleDef, bg string) StyleDef {
	faded := base
	fg, fgOK := parseThemeRGB(base.Fg)
	target, bgOK := parseThemeRGB(bg)
	if !fgOK || !bgOK {
		return faded
	}
	faded.Fg = formatThemeRGB(themeRGB{
		r: fg.r + (target.r-fg.r)*stagedFadeAmount,
		g: fg.g + (target.g-fg.g)*stagedFadeAmount,
		b: fg.b + (target.b-fg.b)*stagedFadeAmount,
	})
	return faded
}

func contrastSafeForeground(foreground, background, fallback string) string {
	bg, bgOK := parseThemeRGB(background)
	if !bgOK {
		return foreground
	}
	fg, fgOK := parseThemeRGB(foreground)
	if !fgOK {
		fg, fgOK = parseThemeRGB(fallback)
		if !fgOK {
			return foreground
		}
		foreground = fallback
	}
	if themeContrast(fg, bg) >= 4.5 {
		return foreground
	}

	black := themeRGB{}
	white := themeRGB{r: 255, g: 255, b: 255}
	target := black
	if themeContrast(white, bg) > themeContrast(black, bg) {
		target = white
	}
	for step := 1; step <= 255; step++ {
		amount := float64(step) / 255
		candidate := themeRGB{
			r: fg.r + (target.r-fg.r)*amount,
			g: fg.g + (target.g-fg.g)*amount,
			b: fg.b + (target.b-fg.b)*amount,
		}
		resolved, _ := parseThemeRGB(formatThemeRGB(candidate))
		if themeContrast(resolved, bg) >= 4.5 {
			return formatThemeRGB(resolved)
		}
	}
	return formatThemeRGB(target)
}
