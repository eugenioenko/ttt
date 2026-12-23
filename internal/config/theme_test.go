package config

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config/themes"
)

func testColorLuminance(color string) float64 {
	b, err := hex.DecodeString(strings.TrimPrefix(color, "#"))
	if err != nil || len(b) != 3 {
		return -1
	}
	channel := func(v byte) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(b[0]) + 0.7152*channel(b[1]) + 0.0722*channel(b[2])
}

func testColorContrast(fg, bg string) float64 {
	a, b := testColorLuminance(fg), testColorLuminance(bg)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

func TestDefaultTheme(t *testing.T) {
	th := DefaultTheme()
	if th.Tabs.Active.Fg != "#ffffff" {
		t.Fatalf("expected ActiveTab.Fg '#ffffff', got '%s'", th.Tabs.Active.Fg)
	}
	if th.Tabs.Active.Bold != true {
		t.Fatal("expected ActiveTab.Bold true")
	}
	if th.Border.Fg != "#555555" {
		t.Fatalf("expected Border.Fg '#555555', got '%s'", th.Border.Fg)
	}
	if !th.Diff.CollapsedEmphasis.Bold {
		t.Fatal("expected collapsed diff emphasis to default to bold")
	}
}

func TestThemePartialJSON(t *testing.T) {
	th := DefaultTheme()
	requireNoError(t, json.Unmarshal([]byte(`{"statusBar": {"fg": "yellow", "bg": "#ff0000"}}`), &th))
	th.ResolveColors()

	if th.StatusBar.Fg != "yellow" {
		t.Fatalf("expected StatusBar.Fg 'yellow', got '%s'", th.StatusBar.Fg)
	}
	if th.StatusBar.Bg != "#ff0000" {
		t.Fatalf("expected StatusBar.Bg '#ff0000', got '%s'", th.StatusBar.Bg)
	}
	if th.Tabs.Active.Fg != "#ffffff" {
		t.Fatalf("ActiveTab.Fg should still be '#ffffff', got '%s'", th.Tabs.Active.Fg)
	}
}

func TestThemeHexColors(t *testing.T) {
	th := ThemeConfig{}
	requireNoError(t, json.Unmarshal([]byte(`{"editor": {"lineNumber": {"fg": "#808080"}}}`), &th))

	if th.Editor.LineNumber.Fg != "#808080" {
		t.Fatalf("expected '#808080', got '%s'", th.Editor.LineNumber.Fg)
	}
}

func TestBundledThemesLoad(t *testing.T) {
	entries, err := themes.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("failed to read embedded themes: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one bundled theme")
	}

	for _, e := range entries {
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			data, err := themes.FS.ReadFile(name)
			if err != nil {
				t.Fatalf("failed to read %s: %v", name, err)
			}
			th := DefaultTheme()
			if err := json.Unmarshal(data, &th); err != nil {
				t.Fatalf("failed to parse %s: %v", name, err)
			}
			var source ThemeConfig
			if err := json.Unmarshal(data, &source); err != nil {
				t.Fatalf("failed to inspect %s: %v", name, err)
			}
			if source.Terminal.Background != "" {
				t.Errorf("%s: terminal.background = %q, want empty to preserve terminal transparency", name, source.Terminal.Background)
			}
			th.ResolveColors()

			// After resolving, verify critical fields are non-empty
			if th.Default.Fg == "" {
				t.Errorf("%s: Default.Fg is empty after resolve", name)
			}
			expectedHoverBg := source.Diff.CollapsedHover.Bg
			if source.Diff.CollapsedHover == (StyleDef{}) && source.Diff.Collapsed != (StyleDef{}) {
				expectedHoverBg = source.Diff.Collapsed.Bg
			}
			if expectedHoverBg == "" {
				expectedHoverBg = th.Editor.ActiveLine.Bg
			}
			if th.Diff.CollapsedHover.Bg != expectedHoverBg {
				t.Errorf("%s: collapsed hover background = %q, want %q from explicit or inherited source", name, th.Diff.CollapsedHover.Bg, expectedHoverBg)
			}
			emphasisBg := th.Diff.CollapsedEmphasis.Bg
			if emphasisBg == "" {
				emphasisBg = th.Default.Bg
			}
			if ratio := testColorContrast(th.Diff.CollapsedEmphasis.Fg, emphasisBg); ratio < 4.5 {
				t.Errorf("%s: collapsed emphasis contrast %.2f:1 (%s on %s), want >=4.5:1", name, ratio, th.Diff.CollapsedEmphasis.Fg, emphasisBg)
			}
		})
	}
}

func TestBundledThemeSemanticDiffForegroundsMeetNormalTextContrast(t *testing.T) {
	entries, err := themes.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := themes.FS.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		theme := DefaultTheme()
		if err := json.Unmarshal(data, &theme); err != nil {
			t.Fatal(err)
		}
		theme.ResolveColors()
		for _, pair := range []struct{ name, fg, bg string }{
			{"added", theme.Diff.GutterAdded.Fg, theme.Diff.Added.Bg},
			{"deleted", theme.Diff.GutterDeleted.Fg, theme.Diff.Deleted.Bg},
			{"current", theme.Diff.CurrentMarker.Fg, theme.Diff.CurrentMarker.Bg},
			{"incoming", theme.Diff.IncomingMarker.Fg, theme.Diff.IncomingMarker.Bg},
		} {
			if ratio := testColorContrast(pair.fg, pair.bg); ratio < 4.5 {
				t.Errorf("%s %s contrast %.2f:1 (%s on %s), want >=4.5:1", entry.Name(), pair.name, ratio, pair.fg, pair.bg)
			}
		}
	}
}

func TestMergeSideColors(t *testing.T) {
	theme := DefaultTheme()
	theme.Default.Bg = "#101010"
	theme.Terminal.Green = "#10d810"
	theme.Terminal.Blue = "#1010d8"
	theme.ResolveColors()
	for _, side := range []struct {
		name                  string
		content, marker       StyleDef
		accent, light, strong string
	}{
		{"current", theme.Diff.Current, theme.Diff.CurrentMarker, "#10d810", "#102e10", "#104c10"},
		{"incoming", theme.Diff.Incoming, theme.Diff.IncomingMarker, "#1010d8", "#10102e", "#10104c"},
	} {
		if side.content.Fg != side.accent || side.content.Bg != side.light || side.marker.Bg != side.strong {
			t.Errorf("%s: content %+v, marker %+v, want accent %s and backgrounds %s, %s", side.name, side.content, side.marker, side.accent, side.light, side.strong)
		}
	}
}

func TestMergeSideThemeOverrides(t *testing.T) {
	theme := DefaultTheme()
	requireNoError(t, json.Unmarshal([]byte(`{"diff":{"current":{"fg":"#ffffff"},"incoming":{"bg":"#123456"}}}`), &theme))
	theme.ResolveColors()
	if theme.Diff.CurrentMarker.Fg != "#ffffff" || theme.Diff.Current.Bg != "#414141" || theme.Diff.CurrentMarker.Bg != "#626262" {
		t.Errorf("current accent override: content %+v, marker %+v", theme.Diff.Current, theme.Diff.CurrentMarker)
	}
	if theme.Diff.Incoming.Bg != "#123456" || theme.Diff.Incoming.Fg != theme.Terminal.Blue {
		t.Errorf("incoming background override: %+v", theme.Diff.Incoming)
	}
}

func TestContrastSafeForegroundPreservesSemanticChannel(t *testing.T) {
	for _, test := range []struct {
		name       string
		foreground string
		background string
		semantic   func(themeRGB) bool
	}{
		{"added", "#73c991", "#e8f5e8", func(color themeRGB) bool { return color.g > color.r && color.g > color.b }},
		{"deleted", "#f14c4c", "#f5e8e8", func(color themeRGB) bool { return color.r > color.g && color.r > color.b }},
	} {
		t.Run(test.name, func(t *testing.T) {
			resolved := contrastSafeForeground(test.foreground, test.background, "#000000")
			if ratio := testColorContrast(resolved, test.background); ratio < 4.5 {
				t.Fatalf("resolved contrast = %.2f:1 (%s on %s)", ratio, resolved, test.background)
			}
			color, ok := parseThemeRGB(resolved)
			if !ok || !test.semantic(color) {
				t.Fatalf("resolved color %s lost %s semantic channel", resolved, test.name)
			}
		})
	}
}

func TestResolveColors(t *testing.T) {
	th := DefaultTheme()
	// Clear fields that ResolveColors should fill
	th.Diff.Added.Bg = ""
	th.Diff.Deleted.Bg = ""
	th.Diff.Modified.Bg = ""
	th.Diff.CollapsedHover.Bg = ""
	th.Success.Fg = ""
	th.Danger.Fg = ""
	th.Warning.Fg = ""
	th.Conflict.Fg = ""
	th.Input.Item.Bg = ""
	th.Input.Item.Fg = ""
	th.Input.Placeholder.Fg = ""

	th.ResolveColors()

	if th.Diff.Added.Bg == "" {
		t.Error("expected Diff.Added.Bg to be filled by ResolveColors")
	}
	if th.Diff.Deleted.Bg == "" {
		t.Error("expected Diff.Deleted.Bg to be filled by ResolveColors")
	}
	if th.Diff.Modified.Bg == "" {
		t.Error("expected Diff.Modified.Bg to be filled by ResolveColors")
	}
	if th.Diff.CollapsedHover.Bg != th.Editor.ActiveLine.Bg {
		t.Errorf("expected Diff.CollapsedHover background to inherit Editor.ActiveLine, got %+v", th.Diff.CollapsedHover)
	}
	if th.Success.Fg == "" {
		t.Error("expected Success.Fg to be filled by ResolveColors")
	}
	if th.Danger.Fg == "" {
		t.Error("expected Danger.Fg to be filled by ResolveColors")
	}
	if th.Warning.Fg == "" {
		t.Error("expected Warning.Fg to be filled by ResolveColors")
	}
	if th.Conflict.Fg == "" {
		t.Error("expected Conflict.Fg to be filled by ResolveColors")
	}
	if th.Input.Item.Bg == "" {
		t.Error("expected Input.Item.Bg to be filled by ResolveColors")
	}
	if th.Input.Item.Fg == "" {
		t.Error("expected Input.Item.Fg to be filled by ResolveColors")
	}
	if th.Input.Placeholder.Fg == "" {
		t.Error("expected Input.Placeholder.Fg to be filled by ResolveColors")
	}
	if !th.Hover.Bold.Bold {
		t.Error("expected Hover.Bold.Bold to be true after ResolveColors")
	}
}

func TestResolveColorsDerivesStagedVariants(t *testing.T) {
	th := DefaultTheme()
	th.ResolveColors()

	cases := []struct {
		name   string
		live   StyleDef
		staged StyleDef
	}{
		{"Success", th.Success, th.SuccessStaged},
		{"Danger", th.Danger, th.DangerStaged},
		{"Warning", th.Warning, th.WarningStaged},
		{"Conflict", th.Conflict, th.ConflictStaged},
	}
	for _, c := range cases {
		if c.staged.Fg == "" {
			t.Errorf("%s: expected staged Fg to be derived, got empty", c.name)
		}
		if c.staged.Fg == c.live.Fg {
			t.Errorf("%s: expected staged Fg to differ from the live color, both are %q", c.name, c.live.Fg)
		}
		liveLum := testColorLuminance(c.live.Fg)
		stagedLum := testColorLuminance(c.staged.Fg)
		bgLum := testColorLuminance(th.Default.Bg)
		// The staged variant should sit strictly between the live color and the
		// background on the luminance scale, i.e. actually faded toward it.
		if bgLum > liveLum {
			if !(stagedLum > liveLum && stagedLum < bgLum) {
				t.Errorf("%s: staged luminance %v should be between live %v and background %v", c.name, stagedLum, liveLum, bgLum)
			}
		} else {
			if !(stagedLum < liveLum && stagedLum > bgLum) {
				t.Errorf("%s: staged luminance %v should be between live %v and background %v", c.name, stagedLum, liveLum, bgLum)
			}
		}
	}
}

func TestResolveColorsPreservesExisting(t *testing.T) {
	th := DefaultTheme()
	th.Success.Fg = "#custom"
	th.Danger.Fg = "#custom2"
	th.Conflict.Fg = "#custom6"
	th.Diff.Added.Bg = "#custom3"
	th.Diff.CollapsedHover = StyleDef{Fg: "#custom4", Bg: "#custom5", Bold: true}

	th.ResolveColors()

	if th.Success.Fg != "#custom" {
		t.Errorf("expected Success.Fg to remain '#custom', got %q", th.Success.Fg)
	}
	if th.Danger.Fg != "#custom2" {
		t.Errorf("expected Danger.Fg to remain '#custom2', got %q", th.Danger.Fg)
	}
	if th.Conflict.Fg != "#custom6" {
		t.Errorf("expected Conflict.Fg to remain '#custom6', got %q", th.Conflict.Fg)
	}
	if th.Diff.Added.Bg != "#custom3" {
		t.Errorf("expected Diff.Added.Bg to remain '#custom3', got %q", th.Diff.Added.Bg)
	}
	if th.Diff.CollapsedHover.Fg != "#custom4" || th.Diff.CollapsedHover.Bg != "#custom5" || !th.Diff.CollapsedHover.Bold {
		t.Errorf("expected explicit Diff.CollapsedHover to remain unchanged, got %+v", th.Diff.CollapsedHover)
	}
}

func TestResolveColorsMigratesLegacyCollapsedStyle(t *testing.T) {
	theme := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"diff":{"collapsed":{"fg":"#123456","bg":"#654321","bold":true}}}`), &theme); err != nil {
		t.Fatal(err)
	}
	theme.ResolveColors()
	if got := theme.Diff.CollapsedHover; got != (StyleDef{Fg: "#123456", Bg: "#654321", Bold: true}) {
		t.Fatalf("migrated collapsed hover style = %+v", got)
	}
	if got := theme.Diff.CollapsedEmphasis; got.Fg == "#123456" || got.Bg == "#654321" {
		t.Fatalf("legacy collapsed field leaked into new emphasis contract: %+v", got)
	}
}

func TestResolveColorsKeepsCollapsedEmphasisIndependentFromLegacyCollapsed(t *testing.T) {
	theme := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"diff":{"collapsed":{"bg":"#111111"},"collapsedEmphasis":{"fg":"#ffffff","bg":"#222222","italic":true}}}`), &theme); err != nil {
		t.Fatal(err)
	}
	theme.ResolveColors()
	want := StyleDef{Fg: "#ffffff", Bg: "#222222", Bold: true, Italic: true}
	if got := theme.Diff.CollapsedEmphasis; got != want {
		t.Fatalf("collapsed emphasis = %+v, want %+v", got, want)
	}
}

func TestResolveColorsPrefersExplicitCollapsedHover(t *testing.T) {
	theme := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"diff":{"collapsed":{"bg":"#legacy"},"collapsedHover":{"bg":"#current"}}}`), &theme); err != nil {
		t.Fatal(err)
	}
	theme.ResolveColors()
	if got := theme.Diff.CollapsedHover.Bg; got != "#current" {
		t.Fatalf("collapsed hover background = %q, want explicit current value", got)
	}
}

func TestDefaultTerminalColors(t *testing.T) {
	tc := DefaultTerminalColors()

	if tc.Black == "" {
		t.Error("expected Black to be set")
	}
	if tc.White == "" {
		t.Error("expected White to be set")
	}
	if tc.Red == "" {
		t.Error("expected Red to be set")
	}
	if tc.BrightWhite == "" {
		t.Error("expected BrightWhite to be set")
	}
}

func TestTerminalColorsANSIPalette(t *testing.T) {
	tc := DefaultTerminalColors()
	palette := tc.ANSIPalette()

	if len(palette) != 16 {
		t.Fatalf("expected 16 colors in palette, got %d", len(palette))
	}

	// Verify palette order: ANSI 0-7 are normal colors, 8-15 are bright
	if palette[0] != tc.Black {
		t.Errorf("palette[0] should be Black, got %q", palette[0])
	}
	if palette[1] != tc.Red {
		t.Errorf("palette[1] should be Red, got %q", palette[1])
	}
	if palette[7] != tc.White {
		t.Errorf("palette[7] should be White, got %q", palette[7])
	}
	if palette[8] != tc.BrightBlack {
		t.Errorf("palette[8] should be BrightBlack, got %q", palette[8])
	}
	if palette[15] != tc.BrightWhite {
		t.Errorf("palette[15] should be BrightWhite, got %q", palette[15])
	}

	// All palette entries should be non-empty
	for i, c := range palette {
		if c == "" {
			t.Errorf("palette[%d] is empty", i)
		}
	}
}

func TestTerminalColorsColorByName(t *testing.T) {
	tc := DefaultTerminalColors()

	tests := []struct {
		name string
		want string
	}{
		{"black", tc.Black},
		{"red", tc.Red},
		{"green", tc.Green},
		{"yellow", tc.Yellow},
		{"blue", tc.Blue},
		{"magenta", tc.Magenta},
		{"cyan", tc.Cyan},
		{"white", tc.White},
		{"brightBlack", tc.BrightBlack},
		{"brightRed", tc.BrightRed},
		{"brightGreen", tc.BrightGreen},
		{"brightYellow", tc.BrightYellow},
		{"brightBlue", tc.BrightBlue},
		{"brightMagenta", tc.BrightMagenta},
		{"brightCyan", tc.BrightCyan},
		{"brightWhite", tc.BrightWhite},
	}

	for _, tt := range tests {
		got := tc.ColorByName(tt.name)
		if got != tt.want {
			t.Errorf("ColorByName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestTerminalColorsColorByNameUnknown(t *testing.T) {
	tc := DefaultTerminalColors()
	got := tc.ColorByName("nonexistent")
	if got != "" {
		t.Errorf("expected empty string for unknown color name, got %q", got)
	}
}

func TestThemeNameFromFile(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"dark.json", "dark"},
		{"one-dark.json", "one-dark"},
		{"theme.txt", ""},
		{"nojson", ""},
		{".json", ""},
	}
	for _, tt := range tests {
		got := themeNameFromFile(tt.input)
		if got != tt.want {
			t.Errorf("themeNameFromFile(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestDefaultThemeBorders(t *testing.T) {
	th := DefaultTheme()
	if th.Borders.Horizontal != "─" {
		t.Errorf("expected Borders.Horizontal '─', got %q", th.Borders.Horizontal)
	}
	if th.Borders.Vertical != "│" {
		t.Errorf("expected Borders.Vertical '│', got %q", th.Borders.Vertical)
	}
	if th.Borders.TopLeft != "╭" {
		t.Errorf("expected Borders.TopLeft '╭', got %q", th.Borders.TopLeft)
	}
}

func TestResolveColorsDefaultsFileIconsToTerminalPalette(t *testing.T) {
	var th ThemeConfig
	if err := json.Unmarshal([]byte(`{
		"terminal": {"red": "#110000", "yellow": "#111100", "green": "#001100", "cyan": "#001111", "blue": "#000011", "magenta": "#110011"},
		"fileIcons": {"blue": {"fg": "#abcdef"}}
	}`), &th); err != nil {
		t.Fatal(err)
	}
	th.ResolveColors()

	want := FileIconStyles{
		Red:     StyleDef{Fg: "#110000"},
		Yellow:  StyleDef{Fg: "#111100"},
		Green:   StyleDef{Fg: "#001100"},
		Cyan:    StyleDef{Fg: "#001111"},
		Blue:    StyleDef{Fg: "#abcdef"},
		Magenta: StyleDef{Fg: "#110011"},
	}
	if th.FileIcons != want {
		t.Fatalf("file icon styles = %+v, want %+v (terminal palette with explicit blue override)", th.FileIcons, want)
	}
}

func TestResolveColorsTerminalSelectionInheritsEditorSelection(t *testing.T) {
	var inherited ThemeConfig
	if err := json.Unmarshal([]byte(`{"editor": {"selection": {"bg": "#123456"}}}`), &inherited); err != nil {
		t.Fatal(err)
	}
	inherited.ResolveColors()
	if inherited.Terminal.Selection != "#123456" {
		t.Errorf("terminal.selection = %q, want it inherited from editor.selection.bg", inherited.Terminal.Selection)
	}

	var explicit ThemeConfig
	if err := json.Unmarshal([]byte(`{"editor": {"selection": {"bg": "#123456"}}, "terminal": {"selection": "#abcdef"}}`), &explicit); err != nil {
		t.Fatal(err)
	}
	explicit.ResolveColors()
	if explicit.Terminal.Selection != "#abcdef" {
		t.Errorf("terminal.selection = %q, want the explicit value", explicit.Terminal.Selection)
	}
}

func TestBundledThemesResolveEveryFileIconColor(t *testing.T) {
	entries, err := themes.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("failed to read embedded themes: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		data, err := themes.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("failed to read %s: %v", name, err)
		}
		th := DefaultTheme()
		if err := json.Unmarshal(data, &th); err != nil {
			t.Fatalf("failed to parse %s: %v", name, err)
		}
		th.ResolveColors()
		for hue, style := range map[string]StyleDef{
			"red": th.FileIcons.Red, "yellow": th.FileIcons.Yellow, "green": th.FileIcons.Green,
			"cyan": th.FileIcons.Cyan, "blue": th.FileIcons.Blue, "magenta": th.FileIcons.Magenta,
		} {
			if style.Fg == "" {
				t.Errorf("%s: fileIcons.%s has no foreground", name, hue)
			}
		}
	}
}

func TestResolveColorsDerivesHighlightStyles(t *testing.T) {
	theme := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"default":{"fg":"#ffffff","bg":"#000000"},"diff":{"gutterBookmark":{"fg":"#6464c8"}},"editor":{"highlightStrong":{"bg":"#123456"}}}`), &theme); err != nil {
		t.Fatal(err)
	}
	theme.ResolveColors()
	if got := theme.Editor.Highlight.Bg; got != "#0f0f1e" {
		t.Errorf("highlight bg = %q, want the default bg mixed toward the bookmark color", got)
	}
	if got := theme.Editor.HighlightStrong.Bg; got != "#123456" {
		t.Errorf("highlightStrong bg = %q, want the explicit value", got)
	}
	if got := theme.Editor.Note; got.Bg != "#0a0a14" || got.Fg != "#ffffff" {
		t.Errorf("note = %+v, want a faint tint with the default fg", got)
	}
}

func TestResolveColorsBorderHoverFallsBackToActiveBorder(t *testing.T) {
	theme := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"borderActive":{"fg":"#6464c8"}}`), &theme); err != nil {
		t.Fatal(err)
	}
	theme.ResolveColors()
	if got := theme.BorderHover.Fg; got != "#6464c8" {
		t.Errorf("borderHover fg = %q, want the active border color", got)
	}

	explicit := DefaultTheme()
	if err := json.Unmarshal([]byte(`{"borderHover":{"fg":"#abcdef"}}`), &explicit); err != nil {
		t.Fatal(err)
	}
	explicit.ResolveColors()
	if got := explicit.BorderHover.Fg; got != "#abcdef" {
		t.Errorf("borderHover fg = %q, want the explicit value", got)
	}
}

func TestButtonFilledAndInverseFallbacks(t *testing.T) {
	theme := ThemeConfig{
		Default: StyleDef{Fg: "#ffffff", Bg: "#000000"},
		Editor:  EditorStyles{ActiveLine: StyleDef{Bg: "#222222"}},
	}
	theme.ResolveColors()
	if theme.Button.Filled.Bg != "#222222" || theme.Button.Filled.Fg != "#ffffff" {
		t.Errorf("filled = %+v, want the active line background and default text", theme.Button.Filled)
	}
	if theme.Button.Inverse.Bg != "#ffffff" || theme.Button.Inverse.Fg != "#000000" {
		t.Errorf("inverse = %+v, want the default colors swapped", theme.Button.Inverse)
	}

	bare := ThemeConfig{Default: StyleDef{Fg: "#ffffff", Bg: "#000000"}}
	bare.ResolveColors()
	if bg := bare.Button.Filled.Bg; bg == "" || bg == "#000000" {
		t.Errorf("filled bg without an active line = %q, want a shade off the background", bg)
	}

	custom := ThemeConfig{
		Default: StyleDef{Fg: "#ffffff", Bg: "#000000"},
		Button:  ButtonStyles{Filled: StyleDef{Bg: "#123456"}},
	}
	custom.ResolveColors()
	if custom.Button.Filled.Bg != "#123456" {
		t.Errorf("a theme's button.filled should win, got %q", custom.Button.Filled.Bg)
	}
}

func TestBundledThemesDistinguishParametersAndReadonlyVariables(t *testing.T) {
	entries, err := themes.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		t.Run(name, func(t *testing.T) {
			data, err := themes.FS.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			var th ThemeConfig
			if err := json.Unmarshal(data, &th); err != nil {
				t.Fatal(err)
			}
			if len(th.TokenColors) > 0 {
				t.Skip("follows its VS Code original")
			}
			th.ResolveColors()
			s := th.Syntax
			if s.Parameter == s.Variable {
				t.Error("parameter looks the same as variable")
			}
			for slot, style := range map[string]StyleDef{"variable": s.Variable, "type": s.Type, "function": s.Function} {
				if strings.EqualFold(s.ReadonlyVariable.Fg, style.Fg) {
					t.Errorf("readonlyVariable has the same color as %s: %s", slot, style.Fg)
				}
			}
			for surface, bg := range map[string]string{"background": th.Default.Bg, "active line": th.Editor.ActiveLine.Bg} {
				if ratio := testColorContrast(s.ReadonlyVariable.Fg, bg); ratio < 4.5 {
					t.Errorf("readonlyVariable contrast on the %s is %.2f:1, want >=4.5:1", surface, ratio)
				}
			}
		})
	}
}
