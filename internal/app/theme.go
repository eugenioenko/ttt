package app

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"
)

type styleMapOptions struct {
	transparentBg          bool
	editorSelectionStyle   string
	terminalSelectionStyle string
	pluginSelectionStyle   string
}

type StyleMapOption func(*styleMapOptions)

func WithTransparentBackground(v bool) StyleMapOption {
	return func(o *styleMapOptions) { o.transparentBg = v }
}

func WithEditorSelectionStyle(style string) StyleMapOption {
	return func(o *styleMapOptions) { o.editorSelectionStyle = style }
}

func WithPluginSelectionStyle(style string) StyleMapOption {
	return func(o *styleMapOptions) { o.pluginSelectionStyle = style }
}

func WithTerminalSelectionStyle(style string) StyleMapOption {
	return func(o *styleMapOptions) { o.terminalSelectionStyle = style }
}

func WithSelectionStyle(style string) StyleMapOption {
	return func(o *styleMapOptions) {
		o.editorSelectionStyle = style
		o.terminalSelectionStyle = style
	}
}

func BuildStyleMap(theme config.ThemeConfig, opts ...StyleMapOption) term.StyleMap {
	m, _ := buildThemeStyles(theme, opts...)
	return m
}

// ApplyThemeStyles installs theme's style map on screen together with the
// token theme that indexes into it; installing one without the other would
// point token style slots at another theme's colors.
func ApplyThemeStyles(screen *term.TcellScreen, theme config.ThemeConfig, opts ...StyleMapOption) {
	m, tokens := buildThemeStyles(theme, opts...)
	screen.SetStyleMap(m)
	highlight.SetTokenTheme(tokens)
}

// NewTokenTheme compiles theme's tokenColors, or returns nil when it has none.
func NewTokenTheme(theme config.ThemeConfig) *highlight.TokenTheme {
	var rules []highlight.TokenRule
	for _, entry := range theme.TokenColors {
		for _, selector := range entry.Scope {
			rules = append(rules, highlight.TokenRule{
				Selector:   selector,
				Foreground: entry.Settings.Foreground,
				FontStyle:  entry.Settings.FontStyle,
			})
		}
	}
	return highlight.NewTokenTheme(rules)
}

func buildThemeStyles(theme config.ThemeConfig, opts ...StyleMapOption) (term.StyleMap, *highlight.TokenTheme) {
	var o styleMapOptions
	for _, fn := range opts {
		fn(&o)
	}

	m := term.DefaultStyleMap()

	base := tcell.StyleDefault
	if theme.Default.Fg != "" {
		base = base.Foreground(tcell.GetColor(theme.Default.Fg))
	}
	if theme.Default.Bg != "" && !o.transparentBg {
		base = base.Background(tcell.GetColor(theme.Default.Bg))
	}
	for i := range m {
		m[i] = base
	}
	m[term.StyleSelection] = base.Reverse(true)
	m[term.StyleReverse] = base.Reverse(true)
	m[term.StylePluginSelection] = base.Reverse(true)

	if o.transparentBg {
		if theme.CommitHeader.Bg == theme.Default.Bg {
			theme.CommitHeader.Bg = ""
		}
		if theme.Input.Item.Bg == theme.Default.Bg {
			theme.Input.Item.Bg = ""
		}
	}

	applyStyleDef(&m, term.StyleStatusBar, theme.StatusBar)
	applyStyleDef(&m, term.StyleCommitHeader, theme.CommitHeader)
	applyStyleDef(&m, term.StyleActiveTab, theme.Tabs.Active)
	applyStyleDef(&m, term.StyleInactiveTab, theme.Tabs.Inactive)
	selectedTab := theme.Tabs.Selected
	if selectedTab.Fg == "" && selectedTab.Bg == "" {
		selectedTab = theme.Sidebar.Selected
	}
	applyStyleDef(&m, term.StyleSelectedTab, selectedTab)
	applyStyleDef(&m, term.StyleSidebarSelected, theme.Sidebar.Selected)
	applyStyleDef(&m, term.StylePaletteItem, theme.Dialog.Item)
	m[term.StylePaletteItemBold] = m[term.StylePaletteItem].Bold(true)
	applyStyleDef(&m, term.StylePaletteSelected, theme.Dialog.Selected)
	applyStyleDef(&m, term.StyleLineNumber, theme.Editor.LineNumber)
	indentGuide := theme.Editor.IndentGuide
	if indentGuide.Fg == "" {
		indentGuide.Fg = theme.Editor.LineNumber.Fg
	}
	applyStyleDef(&m, term.StyleIndentGuide, indentGuide)
	indentGuideActive := theme.Editor.IndentGuideActive
	if indentGuideActive.Fg == "" {
		indentGuideActive.Fg = indentGuide.Fg
	}
	applyStyleDef(&m, term.StyleIndentGuideActive, indentGuideActive)
	whitespace := theme.Editor.Whitespace
	if whitespace == (config.StyleDef{}) {
		whitespace.Fg = indentGuide.Fg
	}
	applyStyleDef(&m, term.StyleWhitespace, whitespace)
	applyStyleDef(&m, term.StyleMenuBar, theme.Menu.Item)
	applyStyleDef(&m, term.StyleMenuBarActive, theme.Menu.Active)
	applyStyleDef(&m, term.StyleBorder, theme.Border)
	applyStyleDef(&m, term.StyleBorderActive, theme.BorderActive)
	applyStyleDef(&m, term.StyleBorderHover, theme.BorderHover)
	if o.pluginSelectionStyle == config.SelectionStyleBackground {
		if theme.Editor.Selection.Bg != "" {
			m[term.StylePluginSelection] = base
		}
		applyStyleDef(&m, term.StylePluginSelection, theme.Editor.Selection)
	}
	if o.editorSelectionStyle == config.SelectionStyleInvert {
		// Keep reverse/inversion and skip the theme's selection background override.
	} else {
		if theme.Editor.Selection.Bg != "" {
			m[term.StyleSelection] = base
		}
		applyStyleDef(&m, term.StyleSelection, theme.Editor.Selection)
	}
	applyStyleDef(&m, term.StyleSearchMatch, theme.Editor.SearchMatch)
	applyStyleDef(&m, term.StyleSearchActive, theme.Editor.SearchActive)
	applyStyleDef(&m, term.StyleBracketMatch, theme.Editor.BracketMatch)
	applyStyleDef(&m, term.StyleMergeCurrent, theme.Diff.Current)
	applyStyleDef(&m, term.StyleMergeIncoming, theme.Diff.Incoming)
	applyStyleDef(&m, term.StyleMergeCurrentMarker, theme.Diff.CurrentMarker)
	applyStyleDef(&m, term.StyleMergeIncomingMarker, theme.Diff.IncomingMarker)
	m[term.StyleMergeCurrentFocused] = m[term.StyleMergeCurrentMarker].Reverse(true)
	m[term.StyleMergeIncomingFocused] = m[term.StyleMergeIncomingMarker].Reverse(true)
	applyStyleDef(&m, term.StyleDiffAdded, theme.Diff.Added)
	applyStyleDef(&m, term.StyleDiffDeleted, theme.Diff.Deleted)
	applyStyleDef(&m, term.StyleDiffModified, theme.Diff.Modified)
	applyStyleDef(&m, term.StyleDiffCollapsedEmphasis, theme.Diff.CollapsedEmphasis)
	collapsedHover := theme.Diff.CollapsedHover
	if collapsedHover.Bg == "" {
		collapsedHover.Bg = theme.Editor.ActiveLine.Bg
	}
	applyStyleDef(&m, term.StyleDiffCollapsedHover, collapsedHover)
	applyStyleDef(&m, term.StyleGutterAdded, theme.Diff.GutterAdded)
	applyStyleDef(&m, term.StyleGutterDeleted, theme.Diff.GutterDeleted)
	applyStyleDef(&m, term.StyleGutterModified, theme.Diff.GutterModified)
	applyStyleDef(&m, term.StyleDebugBreakpoint, theme.Editor.DebugBreakpoint)
	applyStyleDef(&m, term.StyleDebugExecution, theme.Editor.DebugExecution)
	applyStyleDef(&m, term.StyleGutterBookmark, theme.Diff.GutterBookmark)
	applyStyleDef(&m, term.StyleHighlight, theme.Editor.Highlight)
	applyStyleDef(&m, term.StyleHighlightStrong, theme.Editor.HighlightStrong)
	applyStyleDef(&m, term.StyleNote, theme.Editor.Note)
	applyStyleDef(&m, term.StyleActiveLine, theme.Editor.ActiveLine)
	applyStyleDef(&m, term.StyleScrollbar, config.StyleDef{Fg: theme.Scrollbar.Bg})
	applyStyleDef(&m, term.StyleScrollbarThumb, config.StyleDef{Fg: theme.Scrollbar.Fg})
	applyStyleDef(&m, term.StyleScrollbarFill, config.StyleDef{Fg: theme.Scrollbar.Bg, Bg: theme.Scrollbar.Bg})
	applyStyleDef(&m, term.StyleScrollbarThumbFill, config.StyleDef{Fg: theme.Scrollbar.Fg, Bg: theme.Scrollbar.Fg})
	applyStyleDef(&m, term.StyleScrollMarkAdded, config.StyleDef{Fg: theme.Diff.GutterAdded.Fg, Bg: theme.Diff.GutterAdded.Fg})
	applyStyleDef(&m, term.StyleScrollMarkModified, config.StyleDef{Fg: theme.Diff.GutterModified.Fg, Bg: theme.Diff.GutterModified.Fg})
	applyStyleDef(&m, term.StyleScrollMarkDeleted, config.StyleDef{Fg: theme.Diff.GutterDeleted.Fg, Bg: theme.Diff.GutterDeleted.Fg})
	applyStyleDef(&m, term.StyleSyntaxComment, theme.Syntax.Comment)
	applyStyleDef(&m, term.StyleSyntaxString, theme.Syntax.String)
	applyStyleDef(&m, term.StyleSyntaxKeyword, theme.Syntax.Keyword)
	applyStyleDef(&m, term.StyleSyntaxNumber, theme.Syntax.Number)
	applyStyleDef(&m, term.StyleSyntaxOperator, theme.Syntax.Operator)
	applyStyleDef(&m, term.StyleSyntaxFunction, theme.Syntax.Function)
	applyStyleDef(&m, term.StyleSyntaxType, theme.Syntax.Type)
	applyStyleDef(&m, term.StyleSyntaxBuiltin, theme.Syntax.Builtin)
	applyStyleDef(&m, term.StyleSyntaxVariable, theme.Syntax.Variable)
	applyStyleDef(&m, term.StyleSyntaxPunctuation, theme.Syntax.Punctuation)
	applyStyleDef(&m, term.StyleSyntaxTag, theme.Syntax.Tag)
	applyStyleDef(&m, term.StyleSyntaxAttribute, theme.Syntax.Attribute)
	applyStyleDef(&m, term.StyleSyntaxRegexp, theme.Syntax.Regexp)
	applyStyleDef(&m, term.StyleSyntaxHeading, theme.Syntax.Heading)
	applyStyleDef(&m, term.StyleSyntaxBold, theme.Syntax.Bold)
	applyStyleDef(&m, term.StyleSyntaxItalic, theme.Syntax.Italic)
	applyStyleDef(&m, term.StyleSyntaxQuote, theme.Syntax.Quote)
	applyStyleDef(&m, term.StyleSyntaxInserted, theme.Syntax.Inserted)
	applyStyleDef(&m, term.StyleSyntaxDeleted, theme.Syntax.Deleted)
	applyStyleDef(&m, term.StyleSyntaxInvalid, theme.Syntax.Invalid)
	applyStyleDef(&m, term.StyleSyntaxControl, theme.Syntax.Control)
	applyStyleDef(&m, term.StyleSyntaxStorage, theme.Syntax.Storage)
	applyStyleDef(&m, term.StyleSyntaxConstant, theme.Syntax.Constant)
	applyStyleDef(&m, term.StyleSyntaxEscape, theme.Syntax.Escape)
	applyStyleDef(&m, term.StyleSyntaxParameter, theme.Syntax.Parameter)
	applyStyleDef(&m, term.StyleSyntaxProperty, theme.Syntax.Property)
	applyStyleDef(&m, term.StyleSyntaxSelf, theme.Syntax.Self)
	applyStyleDef(&m, term.StyleSyntaxNamespace, theme.Syntax.Namespace)
	applyStyleDef(&m, term.StyleSyntaxDecorator, theme.Syntax.Decorator)
	applyStyleDef(&m, term.StyleSyntaxLink, theme.Syntax.Link)
	applyStyleDef(&m, term.StyleSyntaxCode, theme.Syntax.Code)
	applyStyleDef(&m, term.StyleSyntaxInterpolation, theme.Syntax.Interpolation)
	applyStyleDef(&m, term.StyleSyntaxSelector, theme.Syntax.Selector)
	applyStyleDef(&m, term.StyleSyntaxReadonlyVariable, theme.Syntax.ReadonlyVariable)
	applyStyleDef(&m, term.StyleInput, theme.Input.Item)
	applyStyleDef(&m, term.StyleInputPlaceholder, theme.Input.Placeholder)
	applyStyleDef(&m, term.StyleInputAction, theme.Input.Action)
	applyStyleDef(&m, term.StyleButton, theme.Button.Item)
	applyStyleDef(&m, term.StyleButtonFocused, theme.Button.Focused)
	applyStyleDef(&m, term.StyleButtonFilled, theme.Button.Filled)
	applyStyleDef(&m, term.StyleButtonInverse, theme.Button.Inverse)
	applyStyleDef(&m, term.StyleHoverBold, theme.Hover.Bold)
	applyStyleDef(&m, term.StyleHoverItalic, theme.Hover.Italic)
	applyStyleDef(&m, term.StyleHoverCode, theme.Hover.Code)
	applyStyleDef(&m, term.StyleMuted, theme.Muted)
	applyStyleDef(&m, term.StyleSuccess, theme.Success)
	applyStyleDef(&m, term.StyleDanger, theme.Danger)
	applyStyleDef(&m, term.StyleWarning, theme.Warning)
	applyStyleDef(&m, term.StyleGitConflict, theme.Conflict)
	applyStyleDef(&m, term.StyleSuccessStaged, theme.SuccessStaged)
	applyStyleDef(&m, term.StyleDangerStaged, theme.DangerStaged)
	applyStyleDef(&m, term.StyleWarningStaged, theme.WarningStaged)
	applyStyleDef(&m, term.StyleGitConflictStaged, theme.ConflictStaged)
	applyStyleDef(&m, term.StyleFileIconRed, theme.FileIcons.Red)
	applyStyleDef(&m, term.StyleFileIconYellow, theme.FileIcons.Yellow)
	applyStyleDef(&m, term.StyleFileIconGreen, theme.FileIcons.Green)
	applyStyleDef(&m, term.StyleFileIconCyan, theme.FileIcons.Cyan)
	applyStyleDef(&m, term.StyleFileIconBlue, theme.FileIcons.Blue)
	applyStyleDef(&m, term.StyleFileIconMagenta, theme.FileIcons.Magenta)

	applyDiagStyle(&m, term.StyleDiagError, theme.Editor.Diagnostics.Error)
	applyDiagStyle(&m, term.StyleDiagWarning, theme.Editor.Diagnostics.Warning)
	applyDiagStyle(&m, term.StyleDiagInfo, theme.Editor.Diagnostics.Info)
	applyDiagStyle(&m, term.StyleDiagHint, theme.Editor.Diagnostics.Hint)

	applyBracketColors(&m, theme.Editor.BracketColors, theme.Terminal)

	tokens := NewTokenTheme(theme)
	if tokens != nil {
		for i, style := range tokens.Styles {
			fg := style.Fg
			if fg == "" {
				fg = theme.Default.Fg
			}
			slot := term.TokenStyle(i)
			applyStyleDef(&m, slot, config.StyleDef{Fg: fg, Bold: style.Bold, Italic: style.Italic})
			if style.Underline {
				m[slot] = m[slot].Underline(true)
			}
			if style.Strikethrough {
				m[slot] = m[slot].StrikeThrough(true)
			}
		}
	}

	panel := m[term.StyleDefault]
	panelTab := func(tab tcell.Style) tcell.Style {
		fg := tab.GetForeground()
		if fg.Hex() == panel.GetBackground().Hex() {
			return panel
		}
		return panel.Foreground(fg)
	}
	m[term.StylePanelTabActive] = panelTab(m[term.StyleActiveTab]).Bold(m[term.StyleActiveTab].HasBold())
	m[term.StylePanelTabInactive] = panelTab(m[term.StyleInactiveTab])
	m[term.StylePanelTabFocus] = m[term.StylePanelTabActive].Underline(true)
	return m, tokens
}

var syntaxStyleNames = map[string]term.Style{
	"comment":          term.StyleSyntaxComment,
	"string":           term.StyleSyntaxString,
	"keyword":          term.StyleSyntaxKeyword,
	"number":           term.StyleSyntaxNumber,
	"operator":         term.StyleSyntaxOperator,
	"function":         term.StyleSyntaxFunction,
	"type":             term.StyleSyntaxType,
	"builtin":          term.StyleSyntaxBuiltin,
	"variable":         term.StyleSyntaxVariable,
	"punctuation":      term.StyleSyntaxPunctuation,
	"tag":              term.StyleSyntaxTag,
	"attribute":        term.StyleSyntaxAttribute,
	"regexp":           term.StyleSyntaxRegexp,
	"heading":          term.StyleSyntaxHeading,
	"bold":             term.StyleSyntaxBold,
	"italic":           term.StyleSyntaxItalic,
	"quote":            term.StyleSyntaxQuote,
	"inserted":         term.StyleSyntaxInserted,
	"deleted":          term.StyleSyntaxDeleted,
	"invalid":          term.StyleSyntaxInvalid,
	"control":          term.StyleSyntaxControl,
	"storage":          term.StyleSyntaxStorage,
	"constant":         term.StyleSyntaxConstant,
	"escape":           term.StyleSyntaxEscape,
	"parameter":        term.StyleSyntaxParameter,
	"property":         term.StyleSyntaxProperty,
	"self":             term.StyleSyntaxSelf,
	"namespace":        term.StyleSyntaxNamespace,
	"decorator":        term.StyleSyntaxDecorator,
	"link":             term.StyleSyntaxLink,
	"code":             term.StyleSyntaxCode,
	"interpolation":    term.StyleSyntaxInterpolation,
	"selector":         term.StyleSyntaxSelector,
	"readonlyVariable": term.StyleSyntaxReadonlyVariable,
}

func applyBracketColors(m *term.StyleMap, colors []string, tc config.TerminalColors) {
	slots := []term.Style{
		term.StyleBracketColor1, term.StyleBracketColor2, term.StyleBracketColor3,
		term.StyleBracketColor4, term.StyleBracketColor5, term.StyleBracketColor6,
	}
	for i, c := range colors {
		if i >= len(slots) {
			break
		}
		if strings.HasPrefix(c, "#") {
			m[slots[i]] = m[slots[i]].Foreground(tcell.GetColor(c))
		} else if ref, ok := syntaxStyleNames[c]; ok {
			m[slots[i]] = m[ref]
		} else if hex := tc.ColorByName(c); hex != "" {
			m[slots[i]] = m[slots[i]].Foreground(tcell.GetColor(hex))
		}
	}
}

func firstRune(s string, fallback rune) rune {
	for _, r := range s {
		return r
	}
	return fallback
}

func BuildBorderSet(bc config.BorderChars) term.BorderSet {
	d := term.SingleBorderSet()
	cross := d.Cross
	for _, preset := range []term.BorderSet{term.DoubleBorderSet(), term.BoldBorderSet(), term.AsciiBorderSet(), term.NoneBorderSet()} {
		if firstRune(bc.Horizontal, d.Horizontal) == preset.Horizontal && firstRune(bc.Vertical, d.Vertical) == preset.Vertical {
			cross = preset.Cross
			break
		}
	}
	return term.BorderSet{
		Horizontal:  firstRune(bc.Horizontal, d.Horizontal),
		Vertical:    firstRune(bc.Vertical, d.Vertical),
		TopLeft:     firstRune(bc.TopLeft, d.TopLeft),
		TopRight:    firstRune(bc.TopRight, d.TopRight),
		BottomLeft:  firstRune(bc.BottomLeft, d.BottomLeft),
		BottomRight: firstRune(bc.BottomRight, d.BottomRight),
		TopTee:      firstRune(bc.TopTee, d.TopTee),
		BottomTee:   firstRune(bc.BottomTee, d.BottomTee),
		LeftTee:     firstRune(bc.LeftTee, d.LeftTee),
		RightTee:    firstRune(bc.RightTee, d.RightTee),
		Cross:       firstRune(bc.Cross, cross),
	}
}

func applyStyleDef(m *term.StyleMap, idx term.Style, def config.StyleDef) {
	if def.Fg == "" && def.Bg == "" && !def.Bold && !def.Italic {
		return
	}
	s := m[idx]
	if def.Fg != "" {
		s = s.Foreground(tcell.GetColor(def.Fg))
	}
	if def.Bg != "" {
		s = s.Background(tcell.GetColor(def.Bg))
	}
	if def.Bold {
		s = s.Bold(true)
	}
	if def.Italic {
		s = s.Italic(true)
	}
	m[idx] = s
}

func applyDiagStyle(m *term.StyleMap, idx term.Style, def config.StyleDef) {
	c := color.XTerm9
	if def.Fg != "" {
		c = tcell.GetColor(def.Fg)
	}
	m[idx] = tcell.StyleDefault.Underline(tcell.UnderlineStyleCurly, c)
}

func BuildTerminalPalettePtr(theme config.ThemeConfig, opts ...StyleMapOption) *ui.TerminalColorPalette {
	p := BuildTerminalPalette(theme, opts...)
	return &p
}

func BuildTerminalPalette(theme config.ThemeConfig, opts ...StyleMapOption) ui.TerminalColorPalette {
	var o styleMapOptions
	for _, fn := range opts {
		fn(&o)
	}

	tc := theme.Terminal
	fg := tc.Foreground
	if fg == "" {
		fg = theme.Default.Fg
	}
	bg := tc.Background
	if bg == "" && !o.transparentBg {
		bg = theme.Default.Bg
	}
	ansi := tc.ANSIPalette()
	selBg := tc.Selection
	if o.terminalSelectionStyle == config.SelectionStyleInvert {
		selBg = ""
	}
	p := ui.TerminalColorPalette{
		Fg:             ui.ParseHexColor(fg),
		Bg:             ui.ParseHexColor(bg),
		SelectionBg:    ui.ParseHexColor(selBg),
		SelectionStyle: o.terminalSelectionStyle,
		Color256:       ui.Build256Palette(),
	}
	for i, hex := range ansi {
		p.ANSI[i] = ui.ParseHexColor(hex)
		p.Color256[i] = p.ANSI[i]
	}
	return p
}
