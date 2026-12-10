package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/lsp"

	"github.com/gdamore/tcell/v3"
)

func TestOutlineChordOpensOutline(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()

	path := writeOutlineFile(t, h)
	h.openFile(path)

	h.pressCtrl(tcell.KeyCtrlK)
	h.pressRune('g')

	if h.app.Sidebar.ActivePanel != "outline" {
		t.Fatalf("expected active panel 'outline' after ctrl+k g, got %q", h.app.Sidebar.ActivePanel)
	}
	h.assertContains("Section One")
}

// Without an LSP server for the file, ctrl+k g opens the fallback outline
// and activating a symbol still jumps to its line (SYM-73-1 fallback branch).
func TestOutlineChordFallbackJumpsOnActivate(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()

	path := writeOutlineFile(t, h)
	h.openFile(path)

	h.pressCtrl(tcell.KeyCtrlK)
	h.pressRune('g')

	if h.app.Sidebar.ActivePanel != "outline" {
		t.Fatalf("expected active panel 'outline' after ctrl+k g, got %q", h.app.Sidebar.ActivePanel)
	}
	if h.app.Root.Focused != h.app.Symbols.Adapter {
		t.Fatal("expected outline panel focused after ctrl+k g")
	}

	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyDown, tcell.ModNone)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if got := h.app.EditorGroup.Editor.Cursor.Line; got != 6 {
		t.Fatalf("expected cursor at line 6 (Section Two) after activating fallback symbol, got %d", got)
	}
	if h.app.Root.Focused != h.app.EditorGroup {
		t.Error("expected editor focused after activating a symbol")
	}
}

func TestWorkspaceSymbolSelectionJumpsToUnopenedFile(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()

	other := filepath.Join(h.dir, "other.js")
	if err := os.WriteFile(other, []byte("// other file\n// second line\nfunction fakeWorkspaceTarget() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(h.dir, "main.js")
	if err := os.WriteFile(main, []byte("// main file\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.openFile(main)

	// Outline content for the active file must survive a workspace search.
	h.app.ApplySymbols([]lsp.DocumentSymbol{
		{Name: "mainOutlineSymbol", SelectionRange: lsp.Range{Start: lsp.Position{Line: 0}}},
	})

	h.app.ShowWorkspaceSymbols([]lsp.WorkspaceSymbol{{
		Name:          "fakeWorkspaceTarget",
		Kind:          lsp.SKFunction,
		ContainerName: "FakeContainer",
		Location: lsp.Location{
			URI:   lsp.FileURI(other),
			Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 9}},
		},
	}})
	h.redraw()

	h.assertContains("fakeWorkspaceTarget")
	h.assertContains("FakeContainer")
	h.assertContains("other.")
	if got := h.app.Symbols.Tree.Config.Items; len(got) != 1 || got[0].Label != "mainOutlineSymbol" {
		t.Fatalf("workspace search replaced outline content: %+v", got)
	}
	if h.app.EditorGroup.ActiveFilePath() != main {
		t.Fatalf("active file changed before selection: %q", h.app.EditorGroup.ActiveFilePath())
	}

	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	if got := h.app.EditorGroup.ActiveFilePath(); got != other {
		t.Fatalf("expected selection to open %q, active file is %q", other, got)
	}
	cursor := h.app.EditorGroup.Editor.Cursor
	if cursor.Line != 2 || cursor.Col != 9 {
		t.Fatalf("expected cursor at 2:9 in other.js, got %d:%d", cursor.Line, cursor.Col)
	}
}
