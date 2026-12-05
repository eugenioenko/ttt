package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestMarkdownPreviewFind(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	h := newSearchRefreshHarness(t)
	a := h.app
	a.Keybindings = config.DefaultKeybindings()
	a.RebindKeys()
	path := filepath.Join(t.TempDir(), "readme.md")
	source := "# First **needle**\n\n" + strings.Repeat("filler\n\n", 40) + "last **needle**\n"
	requireNoError(t, os.WriteFile(path, []byte(source), 0644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	before := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n")
	h.exec("editor.toggleMarkdownPreview")
	render := func() [][]term.Cell { grid := a.Renderer.NextFrame(80, 24); a.Root.Render(grid); return grid }
	hasActive := func(grid [][]term.Cell) bool {
		for _, row := range grid {
			for _, cell := range row {
				if cell.Style == term.StyleSearchActive {
					return true
				}
			}
		}
		return false
	}
	render()
	h.pressKey(tcell.KeyCtrlF, tcell.ModCtrl)
	bar, ok := a.Root.TopOverlayWidget().(*ui.FindBarWidget)
	if !ok {
		t.Fatal("Ctrl+F did not open Find")
	}
	bar.Input.SetText("needle")
	if len(bar.Matches) != 2 || !hasActive(render()) {
		t.Fatal("preview did not search and highlight rendered text")
	}
	h.exec("search.findNext")
	if bar.Current != 1 || !hasActive(render()) {
		t.Fatal("next match did not scroll into view")
	}
	h.exec("search.findNext")
	if bar.Current != 0 || !hasActive(render()) {
		t.Fatal("next match did not wrap")
	}
	h.exec("search.findPrev")
	if bar.Current != 1 || !hasActive(render()) {
		t.Fatal("previous match did not wrap")
	}
	bar.Input.SetText("First needle")
	if len(bar.Matches) != 1 {
		t.Fatal("formatting interrupted search")
	}
	bar.Input.SetText("**")
	if len(bar.Matches) != 0 {
		t.Fatal("matched hidden Markdown markers")
	}
	bar.Input.SetText("needle")
	bar.Options.CaseSensitive = true
	bar.Input.SetText("NEEDLE")
	if len(bar.Matches) != 0 {
		t.Fatal("case option ignored")
	}
	bar.Options.UseRegex = true
	bar.Input.SetText("n[a-z]+")
	if len(bar.Matches) != 2 {
		t.Fatal("regex option ignored")
	}
	h.pressKey(tcell.KeyEscape, 0)
	if hasActive(render()) {
		t.Fatal("dismiss retained highlights")
	}
	h.exec("search.findNext")
	if !hasActive(render()) {
		t.Fatal("closed-bar navigation did not restore highlights")
	}
	h.exec("search.replace")
	bar, ok = a.Root.TopOverlayWidget().(*ui.FindBarWidget)
	if !ok || bar.CanReplace() {
		t.Fatal("preview allowed replacement")
	}
	if strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n") != before || a.EditorGroup.Editor.Cursor.Line != 0 {
		t.Fatal("preview search changed source or cursor")
	}
	bar.Input.SetText("needle")
	h.exec("editor.toggleMarkdownPreview")
	h.exec("search.findNext")
	if len(bar.Matches) != 2 || a.EditorGroup.Editor.Cursor.Col != 7 {
		t.Fatalf("source search used rendered offsets: %+v", a.EditorGroup.Editor.Cursor)
	}
	h.exec("editor.toggleMarkdownPreview")
	h.exec("search.findNext")
	if len(bar.Matches) != 2 || !hasActive(render()) {
		t.Fatal("search did not return to preview")
	}
}
