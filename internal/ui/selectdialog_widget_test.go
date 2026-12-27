package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/fileicons"
	"github.com/eugenioenko/ttt/v2/internal/term"

	"github.com/gdamore/tcell/v3"
)

func defaultShortcut(commandID string) string {
	for _, binding := range config.DefaultKeybindings() {
		if binding.Command == commandID {
			return binding.Key
		}
	}
	return ""
}

func helpTestCommands() []command.Command {
	return []command.Command{
		{
			ID:       "file.quickOpen",
			Title:    "Open Anything From the Workspace",
			Shortcut: defaultShortcut("file.quickOpen"),
			Keywords: []string{"file", "navigate", "open"},
		},
		{
			ID:       "sidebar.search",
			Title:    "Search Everywhere",
			Shortcut: defaultShortcut("sidebar.search"),
			Keywords: []string{"sidebar", "search", "workspace"},
		},
		{ID: "tab.closeAllSaved", Title: "Close All Saved Tabs"},
	}
}

func testCommands() []command.Command {
	return []command.Command{
		{ID: "file.save", Title: "File: Save"},
		{ID: "file.open", Title: "File: Open"},
		{ID: "editor.split", Title: "Split Editor Right"},
		{ID: "sidebar.toggle", Title: "View: Toggle Sidebar"},
	}
}

func TestPaletteFileResultsShowThemedIconsWithoutChangingLabels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewSelectDialogWidget(nil)
	p.SetFiles([]PaletteFile{{Rel: "Dockerfile", Abs: path}})
	p.Icons = config.IconsNerdFont
	p.Input.SetText("")
	p.Items = append(p.Items, PaletteItem{Label: "other.txt", ID: filepath.Join(dir, "other.txt")})
	p.Selected = 1

	grid := makeGrid(80, 24)
	p.Render(NewRenderSurface(grid, Rect{W: 80, H: 24}))
	row := grid[p.boxY+3]
	icon := []rune(fileicons.ForFile("Dockerfile").Glyph)[0]
	if row[p.boxX+2].Ch != icon || row[p.boxX+2].Style != term.StyleFileIconBlue {
		t.Fatalf("palette file icon = %+v, want Dockerfile blue icon", row[p.boxX+2])
	}
	if p.Items[0].Label != "Dockerfile" || p.Items[0].ID != path {
		t.Fatalf("icon changed file result identity: %+v", p.Items[0])
	}

	p.Icons = config.IconsNone
	p.Render(NewRenderSurface(grid, Rect{W: 80, H: 24}))
	if got := grid[p.boxY+3][p.boxX+2].Ch; got != 'D' {
		t.Fatalf("filename starts at %q with icons disabled, want D", got)
	}
}

func TestPaletteIconsDoNotDecorateCommandMode(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	p.Icons = config.IconsNerdFont
	p.Input.SetText(">")
	grid := makeGrid(80, 24)
	p.Render(NewRenderSurface(grid, Rect{W: 80, H: 24}))

	if got := grid[p.boxY+3][p.boxX+2].Ch; got != 'F' {
		t.Fatalf("command label starts with %q, want F without file icon", got)
	}
}

func TestPaletteFilter(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	if len(p.Items) != 4 {
		t.Fatalf("empty query: expected 4, got %d", len(p.Items))
	}

	// Initial text is "> ", typing appends after it
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "f", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "i", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "l", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "e", 0))

	if len(p.Items) != 2 {
		t.Fatalf("query 'file': expected 2 results, got %d", len(p.Items))
	}
}

func TestPaletteNavigation(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	p.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", 0))
	if p.Selected != 1 {
		t.Fatalf("expected selected 1, got %d", p.Selected)
	}

	p.HandleEvent(tcell.NewEventKey(tcell.KeyUp, "", 0))
	if p.Selected != 0 {
		t.Fatalf("expected selected 0, got %d", p.Selected)
	}

	// Wraps to last item
	p.HandleEvent(tcell.NewEventKey(tcell.KeyUp, "", 0))
	if p.Selected != 3 {
		t.Fatalf("expected selected 3 (wrapped), got %d", p.Selected)
	}
}

func TestPaletteExecute(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	executed := ""
	p.OnExecute = func(id string) { executed = id }

	p.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))

	if executed != "file.open" {
		t.Fatalf("expected 'file.open', got '%s'", executed)
	}
}

func TestPaletteDismiss(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	dismissed := false
	p.OnDismiss = func() { dismissed = true }

	p.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", 0))

	if !dismissed {
		t.Fatal("palette should have been dismissed")
	}
}

func TestPaletteAlwaysConsumes(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	result := p.HandleEvent(tcell.NewEventKey(tcell.KeyF1, "", 0))
	if result != EventConsumed {
		t.Fatal("palette should consume all events (modal)")
	}
}

func TestPaletteBackspace(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	// Initial text is ">", type "sp" → ">sp"
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "s", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "p", 0))
	if p.Input.Text() != ">sp" {
		t.Fatalf("expected text '>sp', got '%s'", p.Input.Text())
	}

	p.HandleEvent(tcell.NewEventKey(tcell.KeyBackspace2, "", 0))
	if p.Input.Text() != ">s" {
		t.Fatalf("expected text '>s' after backspace, got '%s'", p.Input.Text())
	}
}

func TestPaletteFuzzyFilter(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	// Type "fs" which should fuzzy match "File: Save" (F + S at word boundaries)
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "f", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "s", 0))

	found := false
	for _, item := range p.Items {
		if item.ID == "file.save" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected fuzzy query 'fs' to match 'File: Save', got %d results", len(p.Items))
	}
}

func TestPaletteFuzzyFilterInitials(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	// Type "se" which should fuzzy match "Split Editor Right" (s...e in Editor)
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "s", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "e", 0))

	found := false
	for _, item := range p.Items {
		if item.ID == "editor.split" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected fuzzy query 'se' to match 'Split Editor Right'")
	}
}

func TestPaletteFuzzyScoreOrdering(t *testing.T) {
	cmds := []command.Command{
		{ID: "a", Title: "View: Toggle Sidebar"},
		{ID: "b", Title: "To Do List"},
		{ID: "c", Title: "Top Level"},
	}
	p := NewSelectDialogWidget(cmds)

	// Type "to" - "Toggle Sidebar" and "Top Level" start with "to" (substring at position 0),
	// "To Do List" starts with "To" too. All are substring matches.
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "t", 0))
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "o", 0))

	if len(p.Items) < 3 {
		t.Fatalf("expected at least 3 results, got %d", len(p.Items))
	}
}

func TestPaletteModeSwitch(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())

	if p.mode != paletteCommandMode {
		t.Fatal("expected command mode initially")
	}

	// Clear input to switch to file mode
	p.Input.Clear()
	if p.mode != paletteFileMode {
		t.Fatal("expected file mode after clearing input")
	}

	// Type ">" to switch back to command mode
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, ">", 0))
	if p.mode != paletteCommandMode {
		t.Fatal("expected command mode after typing '>'")
	}
	if len(p.Items) != 4 {
		t.Fatalf("expected 4 commands, got %d", len(p.Items))
	}
}

func testCommandsWithKeywords() []command.Command {
	return []command.Command{
		{ID: "fold.toggle", Title: "Toggle Fold", Keywords: []string{"editor", "collapse", "expand", "hide", "lines"}},
		{ID: "fold.collapseAll", Title: "Fold All", Keywords: []string{"editor", "collapse", "expand", "hide", "lines"}},
		{ID: "fold.expandAll", Title: "Unfold All", Keywords: []string{"editor", "collapse", "expand", "hide", "lines"}},
		{ID: "editor.undo", Title: "Undo", Keywords: []string{"editor", "revert"}},
		{ID: "editor.redo", Title: "Redo", Keywords: []string{"editor"}},
		{ID: "search.find", Title: "Find", Keywords: []string{"search", "find", "locate"}},
		{ID: "search.replace", Title: "Find and Replace", Keywords: []string{"search", "find", "replace", "substitute"}},
		{ID: "terminal.toggle", Title: "Terminal: Toggle Terminal", Keywords: []string{"terminal", "shell", "console", "bash"}},
		{ID: "settings.open", Title: "Preferences: Open Settings", Keywords: []string{"preferences", "settings", "configuration", "options"}},
	}
}

func TestPaletteKeywordMatch(t *testing.T) {
	p := NewSelectDialogWidget(testCommandsWithKeywords())

	// Type "collapse" which should match fold commands via keywords
	for _, r := range "collapse" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	found := false
	for _, item := range p.Items {
		if item.ID == "fold.toggle" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected keyword 'collapse' to match 'Toggle Fold'")
	}
}

func TestPaletteKeywordEditorCategory(t *testing.T) {
	p := NewSelectDialogWidget(testCommandsWithKeywords())

	// Type "editor" which should return editor-related commands via keywords
	for _, r := range "editor" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	if len(p.Items) == 0 {
		t.Fatal("expected 'editor' to return results via keyword matching")
	}

	// All fold commands and editor commands should be in results
	foundFold := false
	foundUndo := false
	for _, item := range p.Items {
		if item.ID == "fold.toggle" {
			foundFold = true
		}
		if item.ID == "editor.undo" {
			foundUndo = true
		}
	}
	if !foundFold {
		t.Fatal("expected 'editor' keyword to match fold.toggle")
	}
	if !foundUndo {
		t.Fatal("expected 'editor' keyword to match editor.undo")
	}
}

func TestPaletteKeywordNotDisplayed(t *testing.T) {
	p := NewSelectDialogWidget(testCommandsWithKeywords())

	// Type "collapse" to trigger keyword match
	for _, r := range "collapse" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	// Verify the label shows the Title, not the keyword
	for _, item := range p.Items {
		if item.ID == "fold.toggle" {
			if item.Label != "Toggle Fold" {
				t.Fatalf("expected label 'Toggle Fold', got '%s'", item.Label)
			}
			return
		}
	}
	t.Fatal("fold.toggle not found in results")
}

func TestPaletteKeywordCollapseMatchesFoldCommands(t *testing.T) {
	p := NewSelectDialogWidget(testCommandsWithKeywords())

	for _, r := range "collapse" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	foldIDs := map[string]bool{"fold.toggle": false, "fold.collapseAll": false, "fold.expandAll": false}
	for _, item := range p.Items {
		if _, ok := foldIDs[item.ID]; ok {
			foldIDs[item.ID] = true
		}
	}
	for id, found := range foldIDs {
		if !found {
			t.Fatalf("expected 'collapse' keyword to match %s", id)
		}
	}
}

func TestPaletteKeywordSubstitute(t *testing.T) {
	p := NewSelectDialogWidget(testCommandsWithKeywords())

	// "substitute" should match Find and Replace via keywords
	for _, r := range "substitute" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	found := false
	for _, item := range p.Items {
		if item.ID == "search.replace" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected keyword 'substitute' to match 'Find and Replace'")
	}
}

func TestPaletteTitleMatchPreferredOverKeyword(t *testing.T) {
	cmds := []command.Command{
		{ID: "a", Title: "Find", Keywords: []string{"search"}},
		{ID: "b", Title: "Search Panel", Keywords: []string{"find"}},
	}
	p := NewSelectDialogWidget(cmds)

	// "find" should match both, but "a" has it in the title (exact substring = higher score)
	for _, r := range "find" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	if len(p.Items) < 2 {
		t.Fatalf("expected at least 2 results, got %d", len(p.Items))
	}
	if p.Items[0].ID != "a" {
		t.Fatalf("expected title match 'Find' (id=a) to rank first, got id=%s", p.Items[0].ID)
	}
}

func TestPaletteTitleMatchRanksAboveKeywordOnly(t *testing.T) {
	cmds := []command.Command{
		{ID: "linenumbers", Title: "Toggle Line Numbers", Keywords: []string{"settings", "preferences"}},
		{ID: "settings", Title: "Preferences: Open Settings", Keywords: []string{"preferences", "configuration"}},
	}
	p := NewSelectDialogWidget(cmds)

	// "settings" is in the title of the second command, but only a keyword of the first.
	// The title match should rank higher.
	for _, r := range "settings" {
		p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
	}

	if len(p.Items) < 2 {
		t.Fatalf("expected at least 2 results, got %d", len(p.Items))
	}
	if p.Items[0].ID != "settings" {
		t.Fatalf("expected title match 'Preferences: Open Settings' (id=settings) to rank first, got id=%s (%s)", p.Items[0].ID, p.Items[0].Label)
	}
}

func renderPaletteAt(p *SelectDialogWidget, width, height int) [][]term.Cell {
	cells := makeGrid(width, height)
	p.Render(NewRenderSurface(cells, Rect{X: 0, Y: 0, W: width, H: height}))
	return cells
}

func TestCalculatePaletteWidth(t *testing.T) {
	tests := []struct {
		name        string
		screenWidth int
		want        int
	}{
		{name: "zero", screenWidth: 0, want: 1},
		{name: "one", screenWidth: 1, want: 1},
		{name: "two", screenWidth: 2, want: 1},
		{name: "three", screenWidth: 3, want: 1},
		{name: "four", screenWidth: 4, want: 1},
		{name: "smallest safety bound", screenWidth: 5, want: 1},
		{name: "narrow safety bound", screenWidth: 30, want: 26},
		{name: "typical responsive width", screenWidth: 80, want: 48},
		{name: "wide maximum", screenWidth: 200, want: 60},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := calculatePaletteWidth(tt.screenWidth); got != tt.want {
				t.Fatalf("calculatePaletteWidth(%d) = %d, want %d", tt.screenWidth, got, tt.want)
			}

			p := NewSelectDialogWidget(helpTestCommands())
			layout := p.calculateLayout(tt.screenWidth, 24)
			if layout.boxW != tt.want {
				t.Fatalf("calculateLayout(%d, 24) width = %d, want %d", tt.screenWidth, layout.boxW, tt.want)
			}
			renderPaletteAt(p, tt.screenWidth, 24)
			if p.boxW != tt.want {
				t.Fatalf("rendered width at %d columns = %d, want %d", tt.screenWidth, p.boxW, tt.want)
			}
		})
	}
}

func TestPaletteSharedWidthAcrossModeTransitionsAndReopen(t *testing.T) {
	p := NewSelectDialogWidget(helpTestCommands())
	p.files = []PaletteFile{{Rel: "alpha.txt", Abs: "/workspace/alpha.txt"}}

	commandCells := renderPaletteAt(p, 200, 50)
	if p.boxX != 70 || p.boxW != 60 {
		t.Fatalf("command geometry = x:%d width:%d, want x:70 width:60", p.boxX, p.boxW)
	}
	if commandCells[p.boxY][70].Ch != '╔' || commandCells[p.boxY][129].Ch != '╗' {
		t.Fatal("command border does not match its shared layout")
	}

	p.Input.SetText("?")
	p.Selected = 2
	helpCells := renderPaletteAt(p, 200, 50)
	if p.boxX != 70 || p.boxW != 60 {
		t.Fatalf("help geometry = x:%d width:%d, want x:70 width:60", p.boxX, p.boxW)
	}
	if helpCells[p.boxY][70].Ch != '╔' || helpCells[p.boxY][129].Ch != '╗' {
		t.Fatal("help border does not match its shared layout")
	}

	p.Input.SetText(">")
	commandCells = renderPaletteAt(p, 200, 50)
	if p.Selected != 0 || p.scrollOffset != 0 {
		t.Fatalf("command transition retained selection state: selected=%d scroll=%d", p.Selected, p.scrollOffset)
	}
	if p.boxX != 70 || p.boxW != 60 {
		t.Fatalf("command transition geometry = x:%d width:%d, want x:70 width:60", p.boxX, p.boxW)
	}
	if commandCells[p.boxY][70].Ch != '╔' || commandCells[p.boxY][129].Ch != '╗' {
		t.Fatal("command transition border does not match its shared layout")
	}

	p.Input.Clear()
	fileCells := renderPaletteAt(p, 200, 50)
	if p.boxX != 70 || p.boxW != 60 {
		t.Fatalf("file geometry = x:%d width:%d, want x:70 width:60", p.boxX, p.boxW)
	}
	if fileCells[p.boxY][70].Ch != '╔' || fileCells[p.boxY][129].Ch != '╗' {
		t.Fatal("file border does not match its shared layout")
	}

	p.Input.SetText(":")
	goToLineCells := renderPaletteAt(p, 200, 50)
	if p.boxX != 70 || p.boxW != 60 || p.boxH != 3 {
		t.Fatalf("go-to-line geometry = x:%d width:%d height:%d, want x:70 width:60 height:3", p.boxX, p.boxW, p.boxH)
	}
	if goToLineCells[p.boxY][70].Ch != '╔' || goToLineCells[p.boxY][129].Ch != '╗' {
		t.Fatal("go-to-line border does not match its shared layout")
	}

	p.Input.Clear()
	renderPaletteAt(p, 200, 50)
	dismissed := false
	p.OnDismiss = func() { dismissed = true }
	p.HandleEvent(tcell.NewEventMouse(p.boxX-1, p.inputY, tcell.Button1, tcell.ModNone))
	if !dismissed {
		t.Fatal("outside click did not dismiss file mode")
	}

	opened := ""
	p.OnOpenFile = func(path string) { opened = path }
	p.HandleEvent(tcell.NewEventMouse(p.boxX+2, p.boxY+3, tcell.Button1, tcell.ModNone))
	if opened != "/workspace/alpha.txt" {
		t.Fatalf("file row hit target opened %q", opened)
	}

	reopened := NewSelectDialogWidget(helpTestCommands())
	renderPaletteAt(reopened, 200, 50)
	if reopened.Input.Text() != ">" || reopened.boxX != 70 || reopened.boxW != 60 {
		t.Fatalf("reopened command palette = input:%q x:%d width:%d", reopened.Input.Text(), reopened.boxX, reopened.boxW)
	}
}

func TestPaletteHelpStartsWithOrientationTopics(t *testing.T) {
	p := NewSelectDialogWidget(helpTestCommands())
	p.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "?", tcell.ModNone))

	if p.mode != paletteHelpMode || p.Input.Text() != "?" {
		t.Fatalf("expected question-mark help mode, got mode=%d input=%q", p.mode, p.Input.Text())
	}
	if len(p.Items) == 0 {
		t.Fatal("expected orientation topics")
	}
	for _, item := range p.Items {
		if item.kind != paletteHelpTopicItem {
			t.Fatalf("empty help should show topics, not %q", item.ID)
		}
	}
	if p.Items[0].Description == "" {
		t.Fatal("expected the selected topic to have orientation detail")
	}
}

func TestPaletteHelpSearchDerivesCommandsAndShortcuts(t *testing.T) {
	p := NewSelectDialogWidget(helpTestCommands())
	p.Input.SetText("?Open Anything")

	if len(p.Items) == 0 {
		t.Fatal("expected command search result")
	}
	got := p.Items[0]
	if got.ID != "file.quickOpen" {
		t.Fatalf("expected derived command ID, got %q", got.ID)
	}
	if got.Label != "Open Anything From the Workspace" {
		t.Fatalf("expected registered title, got %q", got.Label)
	}
	if got.Detail != defaultShortcut("file.quickOpen") {
		t.Fatalf("expected shortcut derived from DefaultKeybindings, got %q", got.Detail)
	}
}

func TestPaletteHelpTopicKeyboardAndMouseNavigation(t *testing.T) {
	p := NewSelectDialogWidget(helpTestCommands())
	p.Input.SetText("?")
	p.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))

	if p.activeHelpTopic != "workspace" {
		t.Fatalf("expected workspace topic after Enter, got %q", p.activeHelpTopic)
	}
	if len(p.Items) == 0 || p.Items[0].kind != paletteCommandItem {
		t.Fatal("expected topic to drill into commands")
	}

	p.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if p.activeHelpTopic != "" || len(p.Items) != len(paletteHelpTopics) {
		t.Fatal("expected Escape to return to help topics")
	}

	p.Render(NewRenderSurface(makeGrid(80, 24), Rect{X: 0, Y: 0, W: 80, H: 24}))
	p.HandleEvent(tcell.NewEventMouse(p.boxX+2, p.boxY+4, tcell.Button1, tcell.ModNone))
	if p.activeHelpTopic != "panels" {
		t.Fatalf("expected second topic click to open panels help, got %q", p.activeHelpTopic)
	}

	dismissed := false
	p.OnDismiss = func() { dismissed = true }
	p.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if dismissed {
		t.Fatal("first Escape from a topic should not dismiss the palette")
	}
	p.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if !dismissed {
		t.Fatal("second Escape should dismiss help")
	}
}

func TestPaletteHelpRelevanceFloorRejectsFuzzyNoise(t *testing.T) {
	commands := []command.Command{
		{ID: "editor.undo", Title: "Undo", Shortcut: defaultShortcut("editor.undo")},
		{ID: "multicursor.undoCursor", Title: "Undo Last Cursor", Shortcut: defaultShortcut("multicursor.undoCursor")},
		{ID: "changes.discard", Title: "Git: Discard Changes", Keywords: []string{"git", "changes", "revert", "restore", "undo"}},
		{ID: "sourceAction.formatDocument", Title: "Source Action: Format Document"},
		{ID: "about", Title: "About TTT Editor"},
		{ID: "multicursor.selectNext", Title: "Add Next Occurrence"},
		{ID: "editor.indentation", Title: "Change Indentation"},
	}
	p := NewSelectDialogWidget(commands)
	p.Input.SetText("?undo")

	if len(p.Items) != 2 {
		labels := make([]string, len(p.Items))
		for i, item := range p.Items {
			labels[i] = item.Label
		}
		t.Fatalf("expected only two relevant undo matches, got %d: %v", len(p.Items), labels)
	}
	if p.Items[0].ID != "editor.undo" || p.Items[1].ID != "multicursor.undoCursor" {
		t.Fatalf("unexpected undo result order: %q, %q", p.Items[0].ID, p.Items[1].ID)
	}

	p.Input.SetText("?revert")
	if len(p.Items) != 1 || p.Items[0].ID != "changes.discard" {
		t.Fatalf("expected exact keyword-only match, got %#v", p.Items)
	}
}

func TestPaletteHelpNoMatchesRendersGuidance(t *testing.T) {
	p := NewSelectDialogWidget(helpTestCommands())
	p.Input.SetText("?qxzvjk")
	if len(p.Items) != 0 {
		t.Fatalf("expected no matches, got %d", len(p.Items))
	}

	cells := makeGrid(80, 24)
	p.Render(NewRenderSurface(cells, Rect{X: 0, Y: 0, W: 80, H: 24}))
	var rendered strings.Builder
	for _, row := range cells {
		for _, cell := range row {
			if cell.Ch == 0 {
				rendered.WriteByte(' ')
			} else {
				rendered.WriteRune(cell.Ch)
			}
		}
		rendered.WriteByte('\n')
	}
	text := rendered.String()
	if !strings.Contains(text, `No help entries match "qxzvjk"`) {
		t.Fatalf("missing no-results message:\n%s", text)
	}
	if !strings.Contains(text, "Try > for all commands") {
		t.Fatalf("missing command-mode hint:\n%s", text)
	}
}

func TestTruncatePaletteDetailUsesDisplayWidth(t *testing.T) {
	if got := TruncateLeft("prefix界界", 4); got != "…界" {
		t.Fatalf("expected width-safe tail, got %q", got)
	}
}

func TestSelectDialogWidgetFocusedInput(t *testing.T) {
	p := NewSelectDialogWidget(nil)
	var holder InputHolder = p
	if holder.FocusedInput() != p.Input {
		t.Fatalf("FocusedInput() = %v, want %v", holder.FocusedInput(), p.Input)
	}
}

func TestPalettePluginDisplayTitle(t *testing.T) {
	commands := []command.Command{
		{ID: "demo.open", Title: "Open Dashboard", DisplayTitle: "My Plugin: Open Dashboard", Shortcut: "Alt+J"},
		{ID: "core.refresh", Title: "Refresh"},
	}
	p := NewSelectDialogWidget(commands)
	for _, query := range []string{"", "My Plugin", "Open Dashboard", "My Plugin: Open Dashboard"} {
		p.filterCommands(query)
		if len(p.Items) == 0 || p.Items[0].Label != "My Plugin: Open Dashboard" || p.Items[0].ID != "demo.open" || p.Items[0].Detail != "Alt+J" {
			t.Fatalf("query %q: %+v", query, p.Items)
		}
		if p.Selected != 0 {
			t.Fatal("selection not reset")
		}
	}
	p.filterCommands("Refresh")
	if len(p.Items) != 1 || p.Items[0].Label != "Refresh" {
		t.Fatalf("core: %+v", p.Items)
	}
	_, help := buildPaletteHelpItems(commands)
	for _, item := range help {
		if item.ID == "demo.open" && (item.Label != "My Plugin: Open Dashboard" || !strings.Contains(strings.Join(item.searchText, " "), "My Plugin")) {
			t.Fatalf("help: %+v", item)
		}
	}
}

func paletteItemIDs(p *SelectDialogWidget) []string {
	ids := make([]string, len(p.Items))
	for i, item := range p.Items {
		ids[i] = item.ID
	}
	return ids
}

func TestPaletteRecentCommandsLeadUnfilteredList(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	p.Selected = 2
	p.SetRecentCommands([]string{"sidebar.toggle", "plugin.unloaded", "file.open", "sidebar.toggle"})

	want := []string{"sidebar.toggle", "file.open", "file.save", "editor.split"}
	if got := paletteItemIDs(p); !slices.Equal(got, want) {
		t.Fatalf("unfiltered order = %v, want %v", got, want)
	}
	if p.Selected != 0 {
		t.Fatalf("selected = %d, want the most recent command at 0", p.Selected)
	}

	p.SetRecentCommands(nil)
	want = []string{"file.save", "file.open", "editor.split", "sidebar.toggle"}
	if got := paletteItemIDs(p); !slices.Equal(got, want) {
		t.Fatalf("order without recent commands = %v, want %v", got, want)
	}
}

func TestPaletteRecentCommandsDoNotReorderQueryResults(t *testing.T) {
	plain := NewSelectDialogWidget(testCommands())
	recent := NewSelectDialogWidget(testCommands())
	recent.SetRecentCommands([]string{"file.open", "sidebar.toggle"})

	for _, query := range []string{"file", "e", "toggle"} {
		plain.filterCommands(query)
		recent.filterCommands(query)
		if got, want := paletteItemIDs(recent), paletteItemIDs(plain); !slices.Equal(got, want) {
			t.Fatalf("query %q order = %v, want fuzzy order %v", query, got, want)
		}
	}
}

func TestPaletteRecentCommandsLeaveOtherModesAlone(t *testing.T) {
	p := NewSelectDialogWidget(testCommands())
	p.Input.SetText("?")
	topics := paletteItemIDs(p)

	p.SetRecentCommands([]string{"sidebar.toggle"})
	if got := paletteItemIDs(p); p.mode != paletteHelpMode || !slices.Equal(got, topics) {
		t.Fatalf("help mode=%v items=%v, want help topics %v", p.mode, got, topics)
	}
}

func TestPaletteNoResults(t *testing.T) {
	for _, query := range []string{">zzzqqq", "zzzqqq"} {
		p := NewSelectDialogWidget(helpTestCommands())
		p.SetFiles([]PaletteFile{{Rel: "main.go"}})
		p.Input.SetText(query)
		cells := makeGrid(80, 24)
		p.Render(NewRenderSurface(cells, Rect{W: 80, H: 24}))
		for i, ch := range "No results" {
			cell := cells[p.boxY+3][p.boxX+2+i]
			if cell.Ch != ch || cell.Style != term.StyleMuted {
				t.Fatalf("%q: expected muted no-results message at offset %d, got %+v", query, i, cell)
			}
		}
		unexpected := func(id string) { t.Fatalf("%q activated %q", query, id) }
		p.OnExecute = unexpected
		p.OnOpenFile = unexpected
		p.OnSelectionChange = unexpected
		p.OnDismiss = func() { t.Fatalf("%q dismissed the palette", query) }
		for _, key := range []tcell.Key{tcell.KeyUp, tcell.KeyDown, tcell.KeyEnter} {
			p.HandleEvent(tcell.NewEventKey(key, "", 0))
		}
		p.HandleEvent(tcell.NewEventMouse(p.boxX+2, p.boxY+3, tcell.Button1, tcell.ModNone))
		if len(p.Items) != 0 {
			t.Fatalf("%q: message became selectable", query)
		}
	}
}
