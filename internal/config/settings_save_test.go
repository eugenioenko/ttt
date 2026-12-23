package config

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
)

func withTempConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	OverrideConfigDir = dir
	t.Cleanup(func() { OverrideConfigDir = "" })
	return dir
}

func TestNormalizeGitPollInterval(t *testing.T) {
	for _, invalid := range []int{0, -1} {
		s := DefaultSettings()
		s.Git.PollInterval = invalid
		normalizeSettings(&s)
		if s.Git.PollInterval != 5 {
			t.Errorf("normalized git.pollInterval from %d to %d, want 5", invalid, s.Git.PollInterval)
		}
	}
}

func TestSaveSettingsPreservesEmptyRootMarkers(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"lsp":{"servers":{
		"python":{"command":["pyright-langserver"],"rootMarkers":[]},
		"go":{"command":["gopls"]}
	}}}`))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveSettingsFile(path, s); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSettingsFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if markers := got.LSP.Servers["python"].RootMarkers; markers == nil || len(markers) != 0 {
		t.Errorf("explicit empty rootMarkers = %#v, want []", markers)
	}
	if markers := got.LSP.Servers["go"].RootMarkers; markers != nil {
		t.Errorf("omitted rootMarkers = %#v, want nil", markers)
	}
}

func TestSaveSettingsRoundTrips(t *testing.T) {
	withTempConfigDir(t)

	s := DefaultSettings()
	s.Editor.TabBarStyle = "auto-hide"
	s.Editor.TabSize = 7
	s.Editor.RestoreTabs = true
	s.Editor.WordWrap = true
	s.Sidebar.PanelOrder = []string{"changes", "plugin.todo", "explorer"}
	s.Sidebar.Width = 22
	s.Sidebar.CommitHistoryHeight = 17
	s.Git.FileView = GitFileViewTree
	s.Git.PollInterval = 30
	s.Appearance.Icons = IconsNone
	enabled := false
	s.Editor.SyntaxHighlight = &enabled
	s.Welcome.RecentFolders = &enabled
	s.Appearance.PointerShapes = &enabled
	s.Terminal.Shell = "/bin/zsh"
	s.Terminal.CtrlVPastes = false
	s.Editor.SelectionStyle = SelectionStyleInvert
	s.Terminal.SelectionStyle = SelectionStyleInvert

	if err := SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	got := LoadSettings()
	if !got.Editor.RestoreTabs {
		t.Error("editor.restoreTabs did not round-trip")
	}
	if got.Editor.TabBarStyle != "auto-hide" {
		t.Errorf("tabBarStyle = %q, want auto-hide", got.Editor.TabBarStyle)
	}
	if got.Editor.TabSize != 7 {
		t.Errorf("tabSize = %d, want 7", got.Editor.TabSize)
	}
	if !got.Editor.WordWrap {
		t.Error("wordWrap did not round-trip")
	}
	if !slices.Equal(got.Sidebar.PanelOrder, []string{"changes", "plugin.todo", "explorer"}) {
		t.Errorf("sidebar.panelOrder = %v", got.Sidebar.PanelOrder)
	}
	if got.Sidebar.Width != 22 {
		t.Errorf("sidebar.width = %d, want 22", got.Sidebar.Width)
	}
	if got.Sidebar.CommitHistoryHeight != 17 {
		t.Errorf("sidebar.commitHistoryHeight = %d, want 17", got.Sidebar.CommitHistoryHeight)
	}
	if got.Git.FileView != GitFileViewTree {
		t.Errorf("git.fileView = %q, want %q", got.Git.FileView, GitFileViewTree)
	}
	if got.Git.PollInterval != 30 {
		t.Errorf("git.pollInterval = %d, want 30", got.Git.PollInterval)
	}
	if got.Appearance.Icons != IconsNone {
		t.Errorf("appearance.icons = %q; \"none\" did not round-trip", got.Appearance.Icons)
	}
	if got.Editor.IsSyntaxHighlightEnabled() {
		t.Error("syntaxHighlight=false did not round-trip; tri-state pointer lost")
	}
	if got.Welcome.IsRecentFoldersEnabled() {
		t.Error("welcome.recentFolders=false did not round-trip; tri-state pointer lost")
	}
	if got.Appearance.PointerShapesEnabled() {
		t.Error("appearance.pointerShapes=false did not round-trip; tri-state pointer lost")
	}
	if got.Terminal.Shell != "/bin/zsh" {
		t.Errorf("shell = %q, want /bin/zsh", got.Terminal.Shell)
	}
	if got.Terminal.CtrlVPastes {
		t.Error("terminal.ctrlVPastes=false did not round-trip")
	}
	if got.Editor.SelectionStyle != SelectionStyleInvert {
		t.Errorf("editor.selectionStyle = %q, want %q", got.Editor.SelectionStyle, SelectionStyleInvert)
	}
	if got.Terminal.SelectionStyle != SelectionStyleInvert {
		t.Errorf("terminal.selectionStyle = %q, want %q", got.Terminal.SelectionStyle, SelectionStyleInvert)
	}
}

func TestLoadTerminalCtrlVPastes(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, tt := range []struct {
		name string
		json string
		want bool
	}{
		{"no terminal settings", `{}`, true},
		{"existing terminal settings", `{"terminal":{"scrollback":2000}}`, true},
		{"enabled", `{"terminal":{"ctrlVPastes":true}}`, true},
		{"disabled", `{"terminal":{"ctrlVPastes":false}}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tt.json), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := LoadSettings().Terminal.CtrlVPastes; got != tt.want {
				t.Errorf("CtrlVPastes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExplorerUseTrashSettings(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, tc := range []struct {
		json string
		want bool
	}{
		{`{}`, true},
		{`{"explorer":{"showHidden":false}}`, true},
		{`{"explorer":{"useTrash":true}}`, true},
		{`{"explorer":{"useTrash":false}}`, false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.json), 0o600); err != nil {
			t.Fatal(err)
		}
		s := LoadSettings()
		if s.Explorer.UseTrash != tc.want {
			t.Fatalf("%s: useTrash = %v, want %v", tc.json, s.Explorer.UseTrash, tc.want)
		}
		if err := SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		if got := LoadSettings().Explorer.UseTrash; got != tc.want {
			t.Fatalf("useTrash round trip = %v, want %v", got, tc.want)
		}
	}
}

func TestTerminalPaddingSettings(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, tt := range []struct {
		name string
		json string
		want int
	}{
		{"missing", `{}`, 1},
		{"existing", `{"terminal":{"scrollback":2000}}`, 1},
		{"zero", `{"terminal":{"padding_x":0}}`, 0},
		{"custom", `{"terminal":{"padding_x":2}}`, 2},
		{"negative", `{"terminal":{"padding_x":-1}}`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tt.json), 0o644); err != nil {
				t.Fatal(err)
			}
			s := LoadSettings()
			if s.Terminal.PaddingX != tt.want {
				t.Fatalf("padding = %d, want %d", s.Terminal.PaddingX, tt.want)
			}
			if err := SaveSettings(s); err != nil {
				t.Fatal(err)
			}
			if got := LoadSettings().Terminal.PaddingX; got != tt.want {
				t.Fatalf("round-tripped padding = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestQuitSaveAllSettings(t *testing.T) {
	withTempConfigDir(t)
	for _, enabled := range []bool{false, true} {
		for _, exception := range []bool{false, true} {
			s := DefaultSettings()
			if s.Editor.SaveAllOnQuit || s.Editor.SaveAllOnQuitExceptUnnamed {
				t.Fatal("both quit settings must default to off")
			}
			s.Editor.SaveAllOnQuit = enabled
			s.Editor.SaveAllOnQuitExceptUnnamed = exception
			if err := SaveSettings(s); err != nil {
				t.Fatal(err)
			}
			got := LoadSettings().Editor
			if got.SaveAllOnQuit != enabled || got.SaveAllOnQuitExceptUnnamed != exception {
				t.Fatalf("quit settings did not round-trip: enabled=%v, exception=%v", enabled, exception)
			}
		}
	}
}

func TestSaveSettingsWritesValidJSON(t *testing.T) {
	dir := withTempConfigDir(t)

	if err := SaveSettings(DefaultSettings()); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("settings.json unreadable: %v", err)
	}
	var probe map[string]any
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Errorf("settings.json is not valid JSON: %v", err)
	}
}

func TestSaveSettingsConcurrentReadersSeeValidJSON(t *testing.T) {
	dir := withTempConfigDir(t)
	path := filepath.Join(dir, "settings.json")
	oldSettings := DefaultSettings()
	oldSettings.Editor.TabSize = 3
	oldData, err := json.Marshal(oldSettings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, oldData, 0o644); err != nil {
		t.Fatal(err)
	}
	newSettings := DefaultSettings()
	newSettings.Editor.TabSize = 9
	newData, err := json.Marshal(newSettings)
	if err != nil {
		t.Fatal(err)
	}
	staged := make(chan struct{})
	continueRename := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(continueRename) }) }
	defer release()
	saveDone := make(chan error, 1)
	go func() {
		saveDone <- writeFileAtomicallyWithRename(path, newData, 0o644, func(from, to string) error {
			close(staged)
			<-continueRename
			return renameSettingsFile(from, to)
		})
	}()
	select {
	case <-staged:
	case err := <-saveDone:
		t.Fatalf("settings save failed before staging: %v", err)
	}
	assertTabSize := func(want int) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read settings: %v", err)
		}
		var got Settings
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("settings are invalid JSON: %v", err)
		}
		if got.Editor.TabSize != want {
			t.Fatalf("tabSize = %d, want %d", got.Editor.TabSize, want)
		}
	}
	assertTabSize(oldSettings.Editor.TabSize)
	release()
	if err := <-saveDone; err != nil {
		t.Fatalf("save settings: %v", err)
	}
	assertTabSize(newSettings.Editor.TabSize)
}

func TestSaveSettingsPreservesSymlinkAndPermissions(t *testing.T) {
	dir := withTempConfigDir(t)
	target := filepath.Join(dir, "settings-target.json")
	link := filepath.Join(dir, "settings.json")
	targetMode := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		targetMode = 0o600
	}
	if err := os.WriteFile(target, []byte(`{}`), targetMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	want := DefaultSettings()
	want.Editor.TabSize = 7
	if err := SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("settings symlink was replaced: info=%v err=%v", info, err)
	}
	targetInfo, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && targetInfo.Mode().Perm() != 0o600 {
		t.Errorf("target permissions = %o, want 600", targetInfo.Mode().Perm())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var got Settings
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Editor.TabSize != want.Editor.TabSize {
		t.Errorf("target tabSize = %d, want %d", got.Editor.TabSize, want.Editor.TabSize)
	}
}

func TestSaveSettingsThroughDanglingSymlink(t *testing.T) {
	dir := withTempConfigDir(t)
	target := filepath.Join(dir, "settings-target.json")
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	want := DefaultSettings()
	want.Editor.TabSize = 9
	if err := SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("settings symlink was replaced: info=%v err=%v", info, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var got Settings
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Editor.TabSize != want.Editor.TabSize {
		t.Errorf("target tabSize = %d, want %d", got.Editor.TabSize, want.Editor.TabSize)
	}
}

func TestSaveSettingsFailureLeavesExistingFileUntouched(t *testing.T) {
	dir := withTempConfigDir(t)
	path := filepath.Join(dir, "settings.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	want := []byte("preserve me")
	sentinel := filepath.Join(path, "sentinel")
	if err := os.WriteFile(sentinel, want, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomically(path, []byte(`{"ok":true}`), 0o644); err == nil {
		t.Fatal("rename over existing directory unexpectedly succeeded")
	}
	got, err := os.ReadFile(sentinel)
	if err != nil || string(got) != string(want) {
		t.Fatalf("existing destination changed after failed write: %q, err=%v", got, err)
	}
}

// A section whose fields are all false/zero must still be written. With
// `omitzero` on these sections the whole block was dropped, so turning both
// explorer toggles off silently reverted to the defaults on the next load.
func TestAllZeroSectionsSurviveRoundTrip(t *testing.T) {
	withTempConfigDir(t)

	s := DefaultSettings()
	s.Explorer = ExplorerSettings{ShowHidden: false, ShowGitIgnored: false}
	s.Autocomplete = AutocompleteSettings{}
	s.Search = SearchSettings{}

	if err := SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	got := LoadSettings()

	if got.Explorer.ShowHidden || got.Explorer.ShowGitIgnored {
		t.Errorf("explorer flags reverted to defaults: %+v", got.Explorer)
	}
	if got.Autocomplete.Enabled || got.Autocomplete.AutoSuggest || got.Autocomplete.SignatureHelp {
		t.Errorf("autocomplete flags reverted to defaults: %+v", got.Autocomplete)
	}
	if got.Search.Debounce != 0 {
		t.Errorf("search.debounce = %d, want 0", got.Search.Debounce)
	}
}

func TestNormalizeRejectsUnknownEnumValues(t *testing.T) {
	s := DefaultSettings()
	s.Editor.GutterStyle = "bogus"
	s.Editor.BorderStyle = "bogus"
	s.Git.FileView = "bogus"
	s.Appearance.Icons = "bogus"
	normalizeSettings(&s)

	if s.Editor.GutterStyle != "compact" {
		t.Errorf("gutterStyle = %q, want compact", s.Editor.GutterStyle)
	}
	if s.Editor.BorderStyle != "default" {
		t.Errorf("borderStyle = %q, want default", s.Editor.BorderStyle)
	}
	if s.Git.FileView != GitFileViewList {
		t.Errorf("git.fileView = %q, want list", s.Git.FileView)
	}
	if s.Appearance.Icons != IconsNone {
		t.Errorf("appearance.icons = %q, want the none default", s.Appearance.Icons)
	}

	for _, v := range GutterStyles {
		s.Editor.GutterStyle = v
		normalizeSettings(&s)
		if s.Editor.GutterStyle != v {
			t.Errorf("normalize rejected valid gutter style %q", v)
		}
	}
	for _, v := range BorderStyles {
		s.Editor.BorderStyle = v
		normalizeSettings(&s)
		if s.Editor.BorderStyle != v {
			t.Errorf("normalize rejected valid border style %q", v)
		}
	}
	for _, v := range GitFileViews {
		s.Git.FileView = v
		normalizeSettings(&s)
		if s.Git.FileView != v {
			t.Errorf("normalize rejected valid Git file view %q", v)
		}
	}
	for _, v := range IconModes {
		s.Appearance.Icons = v
		normalizeSettings(&s)
		if s.Appearance.Icons != v {
			t.Errorf("normalize rejected valid icon mode %q", v)
		}
	}
}

func TestIconsDefaultToNoneWhenUnset(t *testing.T) {
	dir := withTempConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"explorer": {"showHidden": true}, "git": {"fileView": "tree"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings()
	if got.Appearance.Icons != IconsNone {
		t.Fatalf("icons with no icons key = %q, want none", got.Appearance.Icons)
	}
}

func TestLegacyChevronsMigrateToOverrides(t *testing.T) {
	s := DefaultSettings()
	s.Appearance.Chevrons = &LegacyChevrons{Collapsed: "»", Expanded: "▼"}
	normalizeSettings(&s)
	if s.Appearance.Chevrons != nil {
		t.Errorf("chevrons = %+v, want removed", s.Appearance.Chevrons)
	}
	want := map[string]string{"chevron-right": "»"}
	if !maps.Equal(s.Appearance.Overrides, want) {
		t.Errorf("overrides = %v, want %v (old defaults dropped)", s.Appearance.Overrides, want)
	}
}

func TestDiffSettingsAreAlwaysWritten(t *testing.T) {
	s := DefaultSettings()
	s.Editor.DiffSigns = false
	s.Editor.DiffSignsColor = false
	s.Editor.DiffGutterHighlight = false
	s.Editor.DiffColorGutterNumbers = false
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Editor map[string]json.RawMessage `json:"editor"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"diffSigns", "diffSignsColor", "diffGutterHighlight", "diffColorGutterNumbers", "diffHighContrast", "diffEmphasizeCollapsedRows"} {
		if string(raw.Editor[key]) != "false" {
			t.Errorf("editor.%s = %s, want false written to settings.json", key, raw.Editor[key])
		}
	}
}

func TestDiffGutterSettingsDefaultWhenMissing(t *testing.T) {
	dir := withTempConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"editor": {"tabSize": 2}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := LoadSettings().Editor
	if got.DiffSigns || !got.DiffSignsColor || !got.DiffGutterHighlight || got.DiffColorGutterNumbers {
		t.Errorf("missing keys loaded as diffSigns=%v diffSignsColor=%v diffGutterHighlight=%v diffColorGutterNumbers=%v, want false, true, true, false", got.DiffSigns, got.DiffSignsColor, got.DiffGutterHighlight, got.DiffColorGutterNumbers)
	}
}

func TestHighlightTimeLimitIsHiddenUntilSet(t *testing.T) {
	editorKeys := func(s Settings) map[string]json.RawMessage {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var raw struct {
			Editor map[string]json.RawMessage `json:"editor"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		return raw.Editor
	}
	if v, ok := editorKeys(DefaultSettings())["highlightTimeLimit"]; ok {
		t.Fatalf("default settings wrote editor.highlightTimeLimit = %s; it should stay out of settings.json", v)
	}
	s := DefaultSettings()
	s.Editor.HighlightTimeLimit = 5000
	if v := string(editorKeys(s)["highlightTimeLimit"]); v != "5000" {
		t.Fatalf("editor.highlightTimeLimit = %q, want 5000 written once set", v)
	}
}

func TestAppearanceSettingsPointerShapesExplicitFalseSurvives(t *testing.T) {
	withTempConfigDir(t)

	s := DefaultSettings()
	disabled := false
	s.Appearance.PointerShapes = &disabled
	if err := SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	got := LoadSettings()
	if got.Appearance.PointerShapes == nil || *got.Appearance.PointerShapes != false {
		t.Fatalf("pointerShapes = %v, want explicit false pointer", got.Appearance.PointerShapes)
	}
	if got.Appearance.PointerShapesEnabled() {
		t.Fatal("PointerShapesEnabled() returned true, want false")
	}
}

func TestAppearanceSettingsPointerShapesMissingDefaultsToEnabled(t *testing.T) {
	dir := withTempConfigDir(t)
	raw := []byte(`{"version":1,"appearance":{"icons":"none"}}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), raw, 0644); err != nil {
		t.Fatalf("write settings: %v", err)
	}

	got := LoadSettings()
	if !got.Appearance.PointerShapesEnabled() {
		t.Fatal("missing appearance.pointerShapes must default to enabled")
	}
}

func TestApplicationArgsRoundTrip(t *testing.T) {
	for _, args := range [][]string{nil, {}, {"{file}", "--preview"}} {
		app := Application{Name: "viewer", Command: "viewer", Args: args}
		data, err := json.Marshal(app)
		if err != nil {
			t.Fatal(err)
		}
		var got Application
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Args, args) {
			t.Fatalf("round trip %s changed args: %v", data, got.Args)
		}
	}
}

func TestNativeLinkSettings(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, tc := range []struct {
		json string
		want bool
	}{
		{`{}`, false},
		{`{"links":{}}`, false},
		{`{"links":{"native":true}}`, true},
		{`{"links":{"native":false}}`, false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(tc.json), 0600); err != nil {
			t.Fatal(err)
		}
		s := LoadSettings()
		if s.Links.Native != tc.want || s.Extra["links"] != nil {
			t.Fatalf("%s: links=%+v extra=%v", tc.json, s.Links, s.Extra)
		}
		if err := SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		if LoadSettings().Links.Native != tc.want {
			t.Fatal("links.native did not survive save/load")
		}
	}
}

func TestProviderGracePeriod(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for raw, want := range map[string]int{
		`{"lsp":{}}`:                         100,
		`{"lsp":{"providerGracePeriod":-1}}`: 0,
		`{"lsp":{"providerGracePeriod":0}}`:  0,
		`{"lsp":{"providerGracePeriod":42}}`: 42,
	} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := ReadSettingsFile(path)
		if err != nil || s.LSP.ProviderGracePeriod != want {
			t.Fatalf("%s: got %d, %v", raw, s.LSP.ProviderGracePeriod, err)
		}
		if err := SaveSettingsFile(path, s); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadSettingsFile(path); err != nil || got.LSP.ProviderGracePeriod != want {
			t.Fatalf("roundtrip %s: got %d, %v", raw, got.LSP.ProviderGracePeriod, err)
		}
	}
}
