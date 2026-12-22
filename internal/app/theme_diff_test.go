package app

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestBuildStyleMapIncludesCollapsedHoverStyle(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Diff.CollapsedHover = config.StyleDef{Fg: "#123456", Bg: "#654321", Bold: true}
	styles := BuildStyleMap(theme)
	style := styles[term.StyleDiffCollapsedHover]
	fg, bg, attrs := style.GetForeground(), style.GetBackground(), style.GetAttributes()
	if fg != tcell.GetColor("#123456") || bg != tcell.GetColor("#654321") || attrs&tcell.AttrBold == 0 {
		t.Fatalf("collapsed hover style = fg %v bg %v attrs %v", fg, bg, attrs)
	}
}

func TestBuildStyleMapIncludesCollapsedEmphasisStyle(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Diff.CollapsedEmphasis = config.StyleDef{Fg: "#abcdef", Bg: "#123456", Bold: true}
	styles := BuildStyleMap(theme)
	style := styles[term.StyleDiffCollapsedEmphasis]
	fg, bg, attrs := style.GetForeground(), style.GetBackground(), style.GetAttributes()
	if fg != tcell.GetColor("#abcdef") || bg != tcell.GetColor("#123456") || attrs&tcell.AttrBold == 0 {
		t.Fatalf("collapsed emphasis style = fg %v bg %v attrs %v", fg, bg, attrs)
	}
}

func TestBuildStyleMapDefaultsCollapsedHoverToActiveLine(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Editor.ActiveLine.Bg = "#123456"
	styles := BuildStyleMap(theme)
	if got := styles[term.StyleDiffCollapsedHover].GetBackground(); got != tcell.GetColor("#123456") {
		t.Fatalf("collapsed hover background = %v, want active-line background", got)
	}
}

func TestBuildStyleMapUsesResolvedSemanticDiffPairing(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Diff.Added.Bg = "#e8f5e8"
	theme.Diff.Deleted.Bg = "#f5e8e8"
	theme.Diff.GutterAdded.Fg = "#73c991"
	theme.Diff.GutterDeleted.Fg = "#f14c4c"
	theme.ResolveColors()
	styles := BuildStyleMap(theme)

	if got, want := styles[term.StyleGutterAdded].GetForeground(), tcell.GetColor(theme.Diff.GutterAdded.Fg); got != want {
		t.Fatalf("rendered added foreground = %v, want resolved %v", got, want)
	}
	if got, want := styles[term.StyleDiffAdded].GetBackground(), tcell.GetColor(theme.Diff.Added.Bg); got != want {
		t.Fatalf("rendered added background = %v, want resolved %v", got, want)
	}
	if got, want := styles[term.StyleGutterDeleted].GetForeground(), tcell.GetColor(theme.Diff.GutterDeleted.Fg); got != want {
		t.Fatalf("rendered deleted foreground = %v, want resolved %v", got, want)
	}
	if got, want := styles[term.StyleDiffDeleted].GetBackground(), tcell.GetColor(theme.Diff.Deleted.Bg); got != want {
		t.Fatalf("rendered deleted background = %v, want resolved %v", got, want)
	}
}

func TestBuildStyleMapIncludesFileIconStyles(t *testing.T) {
	theme := config.DefaultTheme()
	theme.FileIcons.Green = config.StyleDef{Fg: "#00aa00"}
	theme.FileIcons.Magenta = config.StyleDef{Fg: "#aa00aa"}
	styles := BuildStyleMap(theme)
	if got := styles[term.StyleFileIconGreen].GetForeground(); got != tcell.GetColor("#00aa00") {
		t.Fatalf("green file icon foreground = %v", got)
	}
	if got := styles[term.StyleFileIconMagenta].GetForeground(); got != tcell.GetColor("#aa00aa") {
		t.Fatalf("magenta file icon foreground = %v", got)
	}
}

func TestBuildStyleMapScrollMarksUseGutterColorForForegroundAndBackground(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Diff.GutterModified = config.StyleDef{Fg: "#123456"}
	style := BuildStyleMap(theme)[term.StyleScrollMarkModified]
	want := tcell.GetColor("#123456")
	if style.GetForeground() != want || style.GetBackground() != want {
		t.Fatalf("scroll mark style = fg %v bg %v, want both %v", style.GetForeground(), style.GetBackground(), want)
	}
}

func TestBuildStyleMapDefaultsIndentGuideToLineNumber(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Editor.LineNumber.Fg = "#123456"
	theme.Muted.Fg = "#abcdef"
	styles := BuildStyleMap(theme)
	if got := styles[term.StyleIndentGuide].GetForeground(); got != tcell.GetColor("#123456") {
		t.Fatalf("indent guide foreground = %v, want line-number foreground", got)
	}
}

func TestBuildStyleMapIncludesIndentGuideStyle(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Editor.LineNumber.Fg = "#123456"
	theme.Editor.IndentGuide = config.StyleDef{Fg: "#654321"}
	styles := BuildStyleMap(theme)
	if got := styles[term.StyleIndentGuide].GetForeground(); got != tcell.GetColor("#654321") {
		t.Fatalf("indent guide foreground = %v, want theme indentGuide foreground", got)
	}
}

func TestBuildStyleMapIncludesActiveIndentGuideStyle(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Editor.IndentGuide = config.StyleDef{Fg: "#654321"}
	theme.Editor.IndentGuideActive = config.StyleDef{Fg: "#abcdef"}
	styles := BuildStyleMap(theme)
	if got := styles[term.StyleIndentGuideActive].GetForeground(); got != tcell.GetColor("#abcdef") {
		t.Fatalf("active indent guide foreground = %v, want theme indentGuideActive foreground", got)
	}
}

func TestResolveColorsDerivesActiveIndentGuide(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Default.Fg = "#ffffff"
	theme.Editor.LineNumber.Fg = "#808080"
	theme.ResolveColors()
	if got := theme.Editor.IndentGuideActive.Fg; got != "#b9b9b9" {
		t.Fatalf("active indent guide fg = %q, want the guide brightened toward the text color", got)
	}

	custom := config.DefaultTheme()
	custom.Default.Fg = "#ffffff"
	custom.Editor.LineNumber.Fg = "#808080"
	custom.Editor.IndentGuide = config.StyleDef{Fg: "#333333"}
	custom.Editor.IndentGuideActive = config.StyleDef{Fg: "#00ff00"}
	custom.ResolveColors()
	if got := custom.Editor.IndentGuideActive.Fg; got != "#00ff00" {
		t.Fatalf("explicit active indent guide fg = %q, want it kept", got)
	}
}

func TestPanelTabsReadableOnPanelBackground(t *testing.T) {
	theme := config.DefaultTheme()
	theme.Default = config.StyleDef{Fg: "#eeeeee", Bg: "#111111"}
	theme.Tabs.Active = config.StyleDef{Fg: "#111111", Bg: "#eeeeee", Bold: true}
	theme.Tabs.Inactive = theme.Tabs.Active
	styles := BuildStyleMap(theme)
	for _, id := range []term.Style{term.StylePanelTabActive, term.StylePanelTabInactive, term.StylePanelTabFocus} {
		if styles[id].GetForeground() != styles[term.StyleDefault].GetForeground() || styles[id].GetBackground() != styles[term.StyleDefault].GetBackground() {
			t.Fatalf("panel tab %v did not fall back to panel colors", id)
		}
	}
}
