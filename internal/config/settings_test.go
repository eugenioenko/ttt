package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestThemeAutoReloadRoundTrip(t *testing.T) {
	dir := withTempConfigDir(t)
	if DefaultSettings().Appearance.ThemeAutoReload {
		t.Fatal("auto reload must default off")
	}
	path := filepath.Join(dir, "settings.json")
	requireNoError(t, os.WriteFile(path, []byte(`{"appearance":{"themeAutoReload":true}}`), 0600))
	s, err := ReadSettings()
	requireNoError(t, err)
	if !s.Appearance.ThemeAutoReload {
		t.Fatal("appearance.themeAutoReload was ignored")
	}
	requireNoError(t, SaveSettings(s))
	saved, err := ReadSettingsObject(path)
	requireNoError(t, err)
	appearance, _ := saved["appearance"].(map[string]any)
	if appearance["themeAutoReload"] != true || saved["themeAutoReload"] != nil {
		t.Fatal("auto reload must be saved only under appearance")
	}
}

func TestDefaultSettings(t *testing.T) {
	s := DefaultSettings()
	if s.Editor.TabSize != 4 {
		t.Fatalf("expected TabSize 4, got %d", s.Editor.TabSize)
	}
	if !s.Editor.InsertSpaces {
		t.Fatal("expected InsertSpaces true")
	}
	if s.Editor.IndentGuides {
		t.Fatal("expected IndentGuides false")
	}
}

func TestKeyboardModifierSettings(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, value := range []string{"", "invalid", ModifierControl, ModifierControlSuper, ModifierSuper} {
		t.Run(value, func(t *testing.T) {
			s := DefaultSettings()
			s.Keyboard.ModifierKey = value
			if err := SaveSettings(s); err != nil {
				t.Fatal(err)
			}
			got := LoadSettings()
			want := value
			if !slices.Contains(KeyboardModifiers, want) {
				want = ModifierControl
			}
			if got.Keyboard.ModifierKey != want {
				t.Fatalf("modifierKey = %q, want %q", got.Keyboard.ModifierKey, want)
			}
			if _, ok := got.Extra["keyboard"]; ok {
				t.Fatal("keyboard was treated as plugin settings")
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().Keyboard.ModifierKey; got != ModifierControl {
		t.Fatalf("missing keyboard settings = %q", got)
	}
}

func TestSettingsPartialJSON(t *testing.T) {
	s := DefaultSettings()
	requireNoError(t, json.Unmarshal([]byte(`{"editor": {"tabSize": 2}}`), &s))

	if s.Editor.TabSize != 2 {
		t.Fatalf("expected TabSize 2, got %d", s.Editor.TabSize)
	}
	if !s.Editor.InsertSpaces {
		t.Fatal("InsertSpaces should still be true (not in JSON)")
	}
}

func TestSettingsEmptyJSON(t *testing.T) {
	s := DefaultSettings()
	requireNoError(t, json.Unmarshal([]byte(`{}`), &s))

	if s.Editor.TabSize != 4 {
		t.Fatalf("expected TabSize 4, got %d", s.Editor.TabSize)
	}
}

func TestIndentGuidesSettingRoundTrips(t *testing.T) {
	s := DefaultSettings()
	s.Editor.IndentGuides = true

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Settings
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if !loaded.Editor.IndentGuides {
		t.Fatal("IndentGuides did not survive settings serialization")
	}
	if !loaded.Editor.IsHighlightFirstIndentGuideEnabled() {
		t.Fatal("expected IsHighlightFirstIndentGuideEnabled true by default")
	}
	disabled := false
	s.Editor.HighlightFirstIndentGuide = &disabled
	data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	loaded = Settings{}
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if loaded.Editor.IsHighlightFirstIndentGuideEnabled() {
		t.Fatal("expected IsHighlightFirstIndentGuideEnabled false after round-trip")
	}
}

func TestNormalizeSidebarPanelOrder(t *testing.T) {
	s := DefaultSettings()
	s.Sidebar.PanelOrder = []string{"changes", "", "explorer", "changes", "plugin.todo"}
	normalizeSettings(&s)
	want := []string{"changes", "explorer", "plugin.todo"}
	if !slices.Equal(s.Sidebar.PanelOrder, want) {
		t.Fatalf("panelOrder = %v, want %v", s.Sidebar.PanelOrder, want)
	}
}

func TestNormalizeSidebarDimensionsRejectsNegative(t *testing.T) {
	s := DefaultSettings()
	s.Sidebar.Width = -5
	s.Sidebar.CommitHistoryHeight = -5
	normalizeSettings(&s)
	if s.Sidebar.Width != 0 {
		t.Errorf("sidebar.width = %d, want 0", s.Sidebar.Width)
	}
	if s.Sidebar.CommitHistoryHeight != 0 {
		t.Errorf("sidebar.commitHistoryHeight = %d, want 0", s.Sidebar.CommitHistoryHeight)
	}
}

func TestNormalizeSettingsValidGutterStyles(t *testing.T) {
	for _, style := range []string{"minimal", "compact", "extended"} {
		s := DefaultSettings()
		s.Editor.GutterStyle = style
		normalizeSettings(&s)
		if s.Editor.GutterStyle != style {
			t.Errorf("expected GutterStyle %q to be preserved, got %q", style, s.Editor.GutterStyle)
		}
	}
}

func TestNormalizeSettingsInvalidGutterStyle(t *testing.T) {
	s := DefaultSettings()
	s.Editor.GutterStyle = "invalid"
	normalizeSettings(&s)
	if s.Editor.GutterStyle != "compact" {
		t.Errorf("expected invalid GutterStyle to become 'compact', got %q", s.Editor.GutterStyle)
	}
}

func TestNormalizeSettingsEmptyGutterStyle(t *testing.T) {
	s := DefaultSettings()
	s.Editor.GutterStyle = ""
	normalizeSettings(&s)
	if s.Editor.GutterStyle != "compact" {
		t.Errorf("expected empty GutterStyle to become 'compact', got %q", s.Editor.GutterStyle)
	}
}

func TestNormalizeSettingsValidSelectionStyles(t *testing.T) {
	for _, style := range SelectionStyles {
		s := DefaultSettings()
		s.Editor.SelectionStyle = style
		s.Terminal.SelectionStyle = style
		normalizeSettings(&s)
		if s.Editor.SelectionStyle != style {
			t.Errorf("expected editor SelectionStyle %q to be preserved, got %q", style, s.Editor.SelectionStyle)
		}
		if s.Terminal.SelectionStyle != style {
			t.Errorf("expected terminal SelectionStyle %q to be preserved, got %q", style, s.Terminal.SelectionStyle)
		}
	}
}

func TestNormalizeSettingsInvalidSelectionStyle(t *testing.T) {
	s := DefaultSettings()
	s.Editor.SelectionStyle = "invalid"
	s.Terminal.SelectionStyle = "invalid"
	normalizeSettings(&s)
	if s.Editor.SelectionStyle != SelectionStyleBackground {
		t.Errorf("expected invalid editor SelectionStyle to become %q, got %q", SelectionStyleBackground, s.Editor.SelectionStyle)
	}
	if s.Terminal.SelectionStyle != SelectionStyleBackground {
		t.Errorf("expected invalid terminal SelectionStyle to become %q, got %q", SelectionStyleBackground, s.Terminal.SelectionStyle)
	}
}

func TestNormalizeSettingsEmptySelectionStyle(t *testing.T) {
	s := DefaultSettings()
	s.Editor.SelectionStyle = ""
	s.Terminal.SelectionStyle = ""
	normalizeSettings(&s)
	if s.Editor.SelectionStyle != SelectionStyleBackground {
		t.Errorf("expected empty editor SelectionStyle to become %q, got %q", SelectionStyleBackground, s.Editor.SelectionStyle)
	}
	if s.Terminal.SelectionStyle != SelectionStyleBackground {
		t.Errorf("expected empty terminal SelectionStyle to become %q, got %q", SelectionStyleBackground, s.Terminal.SelectionStyle)
	}
}

func TestNormalizeSettingsPluginSelectionStyleDefaultsToInvert(t *testing.T) {
	for _, style := range []string{"", "invalid"} {
		s := DefaultSettings()
		s.Plugins.SelectionStyle = style
		normalizeSettings(&s)
		if s.Plugins.SelectionStyle != SelectionStyleInvert {
			t.Errorf("plugins SelectionStyle %q became %q, want %q", style, s.Plugins.SelectionStyle, SelectionStyleInvert)
		}
	}
	s := DefaultSettings()
	s.Plugins.SelectionStyle = SelectionStyleBackground
	normalizeSettings(&s)
	if s.Plugins.SelectionStyle != SelectionStyleBackground {
		t.Errorf("plugins SelectionStyle %q was not preserved", SelectionStyleBackground)
	}
}

func TestLSPSettingsIsEnabled(t *testing.T) {
	// nil Enabled means default (true)
	s := LSPSettings{}
	if !s.IsEnabled() {
		t.Error("expected IsEnabled() true when Enabled is nil")
	}

	// explicit true
	enabled := true
	s.Enabled = &enabled
	if !s.IsEnabled() {
		t.Error("expected IsEnabled() true when Enabled is true")
	}

	// explicit false
	disabled := false
	s.Enabled = &disabled
	if s.IsEnabled() {
		t.Error("expected IsEnabled() false when Enabled is false")
	}
}

func TestWelcomeSettingsRecentFoldersEnabled(t *testing.T) {
	s := WelcomeSettings{}
	if !s.IsRecentFoldersEnabled() {
		t.Error("recent folders should default to enabled")
	}

	enabled := true
	s.RecentFolders = &enabled
	if !s.IsRecentFoldersEnabled() {
		t.Error("recent folders should be enabled when explicitly true")
	}

	disabled := false
	s.RecentFolders = &disabled
	if s.IsRecentFoldersEnabled() {
		t.Error("recent folders should be disabled when explicitly false")
	}
}

func TestAppearanceSettingsPointerShapesEnabled(t *testing.T) {
	s := AppearanceSettings{}
	if !s.PointerShapesEnabled() {
		t.Error("pointer shapes should default to enabled when nil")
	}

	enabled := true
	s.PointerShapes = &enabled
	if !s.PointerShapesEnabled() {
		t.Error("pointer shapes should be enabled when explicitly true")
	}

	disabled := false
	s.PointerShapes = &disabled
	if s.PointerShapesEnabled() {
		t.Error("pointer shapes should be disabled when explicitly false")
	}
}

func TestLSPSettingsShouldNotifyAvailability(t *testing.T) {
	// nil means default (true)
	s := LSPSettings{}
	if !s.ShouldNotifyAvailability() {
		t.Error("expected ShouldNotifyAvailability() true when nil")
	}

	yes := true
	s.NotifyAvailability = &yes
	if !s.ShouldNotifyAvailability() {
		t.Error("expected ShouldNotifyAvailability() true when explicitly true")
	}

	no := false
	s.NotifyAvailability = &no
	if s.ShouldNotifyAvailability() {
		t.Error("expected ShouldNotifyAvailability() false when explicitly false")
	}
}

func TestEditorSettingsIsGitGutterEnabled(t *testing.T) {
	// nil means default (true)
	e := EditorSettings{}
	if !e.IsGitGutterEnabled() {
		t.Error("expected IsGitGutterEnabled() true when nil")
	}

	yes := true
	e.GitGutter = &yes
	if !e.IsGitGutterEnabled() {
		t.Error("expected IsGitGutterEnabled() true when explicitly true")
	}

	no := false
	e.GitGutter = &no
	if e.IsGitGutterEnabled() {
		t.Error("expected IsGitGutterEnabled() false when explicitly false")
	}
}

func TestDefaultEditorSettings(t *testing.T) {
	e := DefaultEditorSettings()
	if e.TabSize != 4 {
		t.Errorf("expected TabSize 4, got %d", e.TabSize)
	}
	if !e.InsertSpaces {
		t.Error("expected InsertSpaces true")
	}
	if !e.LineNumbers {
		t.Error("expected LineNumbers true")
	}
	if !e.InsertFinalNewline {
		t.Error("expected InsertFinalNewline true")
	}
	if e.GutterStyle != "compact" {
		t.Errorf("expected GutterStyle 'compact', got %q", e.GutterStyle)
	}
	if e.BracketPairColorization {
		t.Error("expected BracketPairColorization false by default")
	}
	if e.DiffMode != DiffModeSplit || e.DiffContext != DiffContextChanges || e.DiffWordWrap || e.DiffHighContrast || e.DiffCollapsedEmphasis {
		t.Errorf("legacy diff defaults = mode %q context %q wrap=%v contrast=%v emphasis=%v, want split/changes/false/false/false", e.DiffMode, e.DiffContext, e.DiffWordWrap, e.DiffHighContrast, e.DiffCollapsedEmphasis)
	}
	if !e.IsShowTrailingNewlineEnabled() {
		t.Error("expected ShowTrailingNewline true by default (nil)")
	}
}

func TestLegacySettingsJSONKeepsDiffDefaults(t *testing.T) {
	s := DefaultSettings()
	if err := json.Unmarshal([]byte(`{"editor":{"tabSize":2}}`), &s); err != nil {
		t.Fatal(err)
	}
	normalizeSettings(&s)
	if s.Editor.DiffMode != DiffModeSplit || s.Editor.DiffContext != DiffContextChanges || s.Editor.DiffWordWrap || s.Editor.DiffHighContrast || s.Editor.DiffCollapsedEmphasis {
		t.Fatalf("legacy settings diff presentation = %+v", s.Editor)
	}
}

func TestNormalizeSettingsInvalidDiffPresentation(t *testing.T) {
	s := DefaultSettings()
	s.Editor.DiffMode = "sideways"
	s.Editor.DiffContext = "summary"
	normalizeSettings(&s)
	if s.Editor.DiffMode != DiffModeSplit || s.Editor.DiffContext != DiffContextChanges {
		t.Fatalf("normalized diff presentation = mode %q context %q", s.Editor.DiffMode, s.Editor.DiffContext)
	}
}

func TestDiffPresentationSettingsRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.Editor.DiffMode = DiffModeUnified
	s.Editor.DiffContext = DiffContextFull
	s.Editor.DiffWordWrap = true
	s.Editor.DiffHighContrast = true
	s.Editor.DiffCollapsedEmphasis = true

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	loaded := DefaultSettings()
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	normalizeSettings(&loaded)
	if loaded.Editor.DiffMode != DiffModeUnified || loaded.Editor.DiffContext != DiffContextFull || !loaded.Editor.DiffWordWrap || !loaded.Editor.DiffHighContrast || !loaded.Editor.DiffCollapsedEmphasis {
		t.Fatalf("round-tripped diff presentation = %+v", loaded.Editor)
	}
}

func TestDefaultTerminalSettings(t *testing.T) {
	ts := DefaultTerminalSettings()
	if ts.PaddingX != 1 {
		t.Errorf("expected PaddingX 1, got %d", ts.PaddingX)
	}
	if !ts.CtrlVPastes {
		t.Error("expected CtrlVPastes true by default")
	}
	if ts.Scrollback != 1000 {
		t.Errorf("expected Scrollback 1000, got %d", ts.Scrollback)
	}
	if ts.Shell != "" {
		t.Errorf("expected Shell to be empty by default, got %q", ts.Shell)
	}
}

func TestDefaultAutocompleteSettings(t *testing.T) {
	ac := DefaultAutocompleteSettings()
	if !ac.Enabled {
		t.Error("expected Enabled true")
	}
	if !ac.AutoSuggest {
		t.Error("expected AutoSuggest true")
	}
	if !ac.PathCompletion {
		t.Error("expected PathCompletion true")
	}
	if ac.AbsolutePathCompletion {
		t.Error("expected AbsolutePathCompletion false")
	}
	if ac.Debounce != 150 {
		t.Errorf("expected Debounce 150, got %d", ac.Debounce)
	}
	if !ac.SignatureHelp {
		t.Error("expected SignatureHelp true")
	}
}

func TestDefaultSearchSettings(t *testing.T) {
	ss := DefaultSearchSettings()
	if ss.Debounce != 350 {
		t.Errorf("expected Debounce 350, got %d", ss.Debounce)
	}
}

func TestDefaultExplorerSettings(t *testing.T) {
	es := DefaultExplorerSettings()
	if !es.ShowHidden {
		t.Error("expected ShowHidden true")
	}
	if !es.ShowGitIgnored {
		t.Error("expected ShowGitIgnored true")
	}
}

func TestDefaultLSPSettings(t *testing.T) {
	ls := DefaultLSPSettings()
	if ls.HoverDelay != 500 {
		t.Errorf("expected HoverDelay 500, got %d", ls.HoverDelay)
	}
	if ls.Servers == nil {
		t.Error("expected Servers map to be initialized")
	}
	if len(ls.Servers) != 0 {
		t.Errorf("expected empty Servers map, got %d entries", len(ls.Servers))
	}
}

func TestReferenceSettingsMatchesDefaults(t *testing.T) {
	_, thisFile, _, _ := runtime.Caller(0)
	refPath := filepath.Join(filepath.Dir(thisFile), "..", "..", "config", "settings.json")
	refData, err := os.ReadFile(refPath)
	if err != nil {
		t.Fatalf("failed to read config/settings.json: %v", err)
	}

	s := DefaultSettings()
	generated, _ := json.MarshalIndent(s, "", "  ")
	generated = append(generated, '\n')

	if string(generated) != string(refData) {
		t.Errorf("config/settings.json is out of date with DefaultSettings().\n"+
			"Regenerate it by running DefaultSettings() and saving the output.\n"+
			"Got %d bytes, want %d bytes", len(refData), len(generated))
	}
}

// TestSettingsPreservesPluginKeys verifies that top-level keys outside the core
// schema (e.g. plugin-namespaced "vim") survive a load/marshal roundtrip via the
// Extra catch-all. Without this, ttt.settings.get/set could never read or persist
// plugin settings such as vim.enabled.
func TestSettingsPreservesPluginKeys(t *testing.T) {
	raw := []byte(`{"version":1,"vim":{"enabled":false,"clipboard":true}}`)

	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.Extra["vim"] == nil {
		t.Fatal("expected vim key captured in Extra")
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	vim, ok := m["vim"].(map[string]any)
	if !ok {
		t.Fatalf("vim key not preserved through marshal, got: %s", out)
	}
	if vim["enabled"] != false {
		t.Errorf("expected vim.enabled=false, got %v", vim["enabled"])
	}
	if vim["clipboard"] != true {
		t.Errorf("expected vim.clipboard=true, got %v", vim["clipboard"])
	}
}

// TestSettingsEmptyExtraByteIdentical guards that with no plugin keys present the
// custom MarshalJSON produces exactly the plain struct encoding (field ordering
// preserved), which the settings-roundtrip relies on.
func TestSettingsEmptyExtraByteIdentical(t *testing.T) {
	s := DefaultSettings()
	s.Theme = "default-dark"
	got, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	type alias Settings
	want, err := json.Marshal(alias(s))
	if err != nil {
		t.Fatalf("marshal alias: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("empty-Extra MarshalJSON diverged from struct encoding:\n got: %s\nwant: %s", got, want)
	}
}

func TestDefaultImageSettings(t *testing.T) {
	s := DefaultSettings()
	if s.Image.Protocol != ImageProtocolAuto {
		t.Errorf("expected image protocol %q, got %q", ImageProtocolAuto, s.Image.Protocol)
	}
}

func TestNormalizeImageProtocol(t *testing.T) {
	for _, valid := range []string{ImageProtocolAuto, ImageProtocolKitty, ImageProtocolNone} {
		s := DefaultSettings()
		s.Image.Protocol = valid
		normalizeSettings(&s)
		if s.Image.Protocol != valid {
			t.Errorf("valid protocol %q was rewritten to %q", valid, s.Image.Protocol)
		}
	}
	s := DefaultSettings()
	s.Image.Protocol = "sixel"
	normalizeSettings(&s)
	if s.Image.Protocol != ImageProtocolAuto {
		t.Errorf("invalid protocol should reset to %q, got %q", ImageProtocolAuto, s.Image.Protocol)
	}
}

func TestEveryTopLevelSettingsKeyIsKnown(t *testing.T) {
	data, err := json.Marshal(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for key := range m {
		if !knownSettingsKeys[key] {
			t.Errorf("top-level key %q is missing from knownSettingsKeys and would be treated as a plugin key", key)
		}
	}
}

func TestPanelPositionSurvivesRoundTrip(t *testing.T) {
	first, err := json.Marshal(Settings{Panel: PanelSettings{Position: "right"}})
	if err != nil {
		t.Fatal(err)
	}

	var loaded Settings
	if err := json.Unmarshal(first, &loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Panel.Position = "bottom"

	second, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	var final Settings
	if err := json.Unmarshal(second, &final); err != nil {
		t.Fatal(err)
	}
	if final.Panel.Position != "bottom" {
		t.Fatalf("panel.position = %q after round trip, want \"bottom\"\n%s", final.Panel.Position, second)
	}
}

func TestWordWrapMaxBytes(t *testing.T) {
	var e EditorSettings
	if got := e.WordWrapMaxBytes(); got != 32<<20 {
		t.Errorf("nil LargeFiles: got %d, want %d", got, 32<<20)
	}

	e.LargeFiles = &LargeFileSettings{}
	if got := e.WordWrapMaxBytes(); got != 32<<20 {
		t.Errorf("nil WordWrapMaxMB: got %d, want %d", got, 32<<20)
	}

	zero := 0
	e.LargeFiles.WordWrapMaxMB = &zero
	if got := e.WordWrapMaxBytes(); got != 0 {
		t.Errorf("0 WordWrapMaxMB: got %d, want 0", got)
	}

	neg := -1
	e.LargeFiles.WordWrapMaxMB = &neg
	if got := e.WordWrapMaxBytes(); got != 0 {
		t.Errorf("-1 WordWrapMaxMB: got %d, want 0", got)
	}

	hundred := 100
	e.LargeFiles.WordWrapMaxMB = &hundred
	if got := e.WordWrapMaxBytes(); got != 100<<20 {
		t.Errorf("100 WordWrapMaxMB: got %d, want %d", got, 100<<20)
	}

	withTempConfigDir(t)
	s := DefaultSettings()
	s.Editor.LargeFiles = &LargeFileSettings{WordWrapMaxMB: &zero}
	if err := SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	loaded := LoadSettings()
	if loaded.Editor.LargeFiles == nil || loaded.Editor.LargeFiles.WordWrapMaxMB == nil || *loaded.Editor.LargeFiles.WordWrapMaxMB != 0 {
		t.Fatalf("loaded wordWrapMaxMB = %v, want 0", loaded.Editor.LargeFiles)
	}
	if got := loaded.Editor.WordWrapMaxBytes(); got != 0 {
		t.Errorf("loaded WordWrapMaxBytes() = %d, want 0", got)
	}

	dir := withTempConfigDir(t)
	if err := SaveSettings(DefaultSettings()); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	var editorRaw map[string]json.RawMessage
	if err := json.Unmarshal(raw["editor"], &editorRaw); err != nil {
		t.Fatalf("Unmarshal editor: %v", err)
	}
	if _, ok := editorRaw["largeFiles"]; ok {
		t.Errorf("settings.json contains largeFiles key for default settings: %s", string(data))
	}
}

func TestSidebarTabStyleInvalidFallsBackToLabel(t *testing.T) {
	s := DefaultSettings()
	if s.Sidebar.TabStyle != SidebarTabStyleLabel {
		t.Fatalf("default = %q", s.Sidebar.TabStyle)
	}
	s.Sidebar.TabStyle = "bogus"
	normalizeSettings(&s)
	if s.Sidebar.TabStyle != SidebarTabStyleLabel {
		t.Errorf("normalized = %q", s.Sidebar.TabStyle)
	}
}

func TestSettingsReuseWindowRoundTrip(t *testing.T) {
	original := DefaultSettings()
	original.ReuseWindow = true
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var restored Settings
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if !restored.ReuseWindow {
		t.Fatal("reuseWindow did not survive round trip")
	}
	if _, ok := restored.Extra["reuseWindow"]; ok {
		t.Fatal("reuseWindow was treated as an unknown setting")
	}
}

func TestSystemPluginDirectorySetting(t *testing.T) {
	withTempConfigDir(t)
	s := DefaultSettings()
	if s.Plugins.SystemDir != "" {
		t.Fatal("system plugins must be opt-in")
	}
	s.Plugins.SystemDir = filepath.Join(t.TempDir(), "shared-plugins")
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().Plugins.SystemDir; got != s.Plugins.SystemDir {
		t.Fatalf("systemDir = %q, want %q", got, s.Plugins.SystemDir)
	}
}

func TestFullLineSelectionSetting(t *testing.T) {
	dir := withTempConfigDir(t)
	if DefaultSettings().Editor.FullLineSelection {
		t.Fatal("expected FullLineSelection false by default")
	}
	for _, tc := range []struct {
		json string
		want bool
	}{
		{`{"editor":{}}`, false},
		{`{"editor":{"fullLineSelection":false}}`, false},
		{`{"editor":{"fullLineSelection":true}}`, true},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.json), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := LoadSettings().Editor.FullLineSelection; got != tc.want {
			t.Errorf("%s: FullLineSelection = %v, want %v", tc.json, got, tc.want)
		}
	}

	s := DefaultSettings()
	s.Editor.FullLineSelection = true
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if !LoadSettings().Editor.FullLineSelection {
		t.Fatal("FullLineSelection did not survive save and load")
	}
}

func TestDebugRecipeNumberRoundTrip(t *testing.T) {
	const number = "9007199254740993"
	input := `{"debug":{"adapters":{"custom":{"fileLaunch":{"id":` + number + `},"fileLaunchOverrides":[{"pattern":"*.c","arguments":{"id":` + number + `}}]}}}}`
	var settings Settings
	if err := json.Unmarshal([]byte(input), &settings); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(encoded, []byte(`"id":`+number)) != 2 {
		t.Fatal("lost precision in adapter recipes")
	}
}

func TestPanelRestoreVisibilitySurvivesRoundTrip(t *testing.T) {
	data, err := json.Marshal(Settings{Panel: PanelSettings{RestoreVisibility: true}})
	if err != nil {
		t.Fatal(err)
	}
	var loaded Settings
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if !loaded.Panel.RestoreVisibility {
		t.Fatalf("panel.restoreVisibility lost in round trip\n%s", data)
	}
	if DefaultSettings().Panel.RestoreVisibility {
		t.Fatal("panel.restoreVisibility should default to false")
	}
}

func TestLSPSettingsShouldNotifyMissingServer(t *testing.T) {
	yes, no := true, false
	for _, value := range []*bool{nil, &yes, &no} {
		s := LSPSettings{NotifyMissingServer: value, NotifyAvailability: &no}
		if got, want := s.ShouldNotifyMissingServer(), value == nil || *value; got != want {
			t.Fatalf("ShouldNotifyMissingServer() = %v, want %v", got, want)
		}
	}
}

func TestMouseScrollLinesBounds(t *testing.T) {
	for _, tc := range []struct{ value, want int }{
		{-1, 1}, {0, 1}, {1, 1}, {7, 7}, {20, 20}, {21, 20},
	} {
		s := DefaultSettings()
		s.Editor.MouseScrollLines = tc.value
		normalizeSettings(&s)
		if got := s.Editor.MouseScrollLines; got != tc.want {
			t.Errorf("mouseScrollLines %d normalized to %d, want %d", tc.value, got, tc.want)
		}
	}
}
