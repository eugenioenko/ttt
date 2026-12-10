package e2e

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestWorkspaceSymbolInvalidTargetsFilteredAndCancelOpensNothing(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()

	main := filepath.Join(h.dir, "main.js")
	if err := os.WriteFile(main, []byte("// main file\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.openFile(main)

	zero := lsp.Position{Line: 0, Character: 0}
	h.app.ShowWorkspaceSymbols([]lsp.WorkspaceSymbol{
		{Name: "evilScheme", Location: lsp.Location{URI: "https://example.com/a.js", Range: lsp.Range{Start: zero, End: zero}}},
		{Name: "evilHost", Location: lsp.Location{URI: "file://./a.js", Range: lsp.Range{Start: zero, End: zero}}},
		{Name: "badPosition", Location: lsp.Location{URI: lsp.FileURI(main), Range: lsp.Range{Start: lsp.Position{Line: -1}, End: zero}}},
		{Name: "goodTarget", Location: lsp.Location{URI: lsp.FileURI(main), Range: lsp.Range{Start: zero, End: zero}}},
	})
	h.redraw()

	h.assertContains("goodTarget")
	h.assertNotContains("evilScheme")
	h.assertNotContains("evilHost")
	h.assertNotContains("badPosition")
	if got := h.app.EditorGroup.ActiveFilePath(); got != main {
		t.Fatalf("listing opened %q before any selection, want %q", got, main)
	}

	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	if h.app.Root.HasOverlay() {
		t.Fatal("workspace symbol picker should close after cancel")
	}
	if got := h.app.EditorGroup.ActiveFilePath(); got != main {
		t.Fatalf("cancel opened %q, active file must stay %q", got, main)
	}
}

func TestWorkspaceSymbolSelectionOpensOutsideWorkspace(t *testing.T) {
	h := newTestHarness(t, 120, 30)
	defer h.stop()

	main := filepath.Join(h.dir, "main.js")
	if err := os.WriteFile(main, []byte("// main file\n"), 0644); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "outside.go")
	if err := os.WriteFile(outside, []byte("package x\nfunc OutsideTarget() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.openFile(main)

	zero := lsp.Position{Line: 0, Character: 0}
	h.app.ShowWorkspaceSymbols([]lsp.WorkspaceSymbol{
		{Name: "evilScheme", Location: lsp.Location{URI: "untitled:Untitled-1", Range: lsp.Range{Start: zero, End: zero}}},
		{Name: "OutsideTarget", Location: lsp.Location{
			URI:   lsp.FileURI(outside),
			Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 18}},
		}},
	})
	h.redraw()
	h.assertContains("OutsideTarget")
	h.assertNotContains("evilScheme")
	if got := h.app.EditorGroup.ActiveFilePath(); got != main {
		t.Fatalf("listing opened %q before selection, want %q", got, main)
	}

	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	if got := h.app.EditorGroup.ActiveFilePath(); got != outside {
		t.Fatalf("selection opened %q, want legitimate outside-workspace target %q", got, outside)
	}
	cursor := h.app.EditorGroup.Editor.Cursor
	if cursor.Line != 1 || cursor.Col != 5 {
		t.Fatalf("expected cursor at 1:5 in outside.go, got %d:%d", cursor.Line, cursor.Col)
	}
}

// TestWorkspaceSymbolSelectionOfSpecialFileRefused explicitly selects a
// syntactically valid file URI whose target the editor's established
// file-open policy denies (a character device: internal/ui refuses special
// files in OpenFile). The picker may list it — FilePathFromURI accepts the
// URI — but selection must refuse and open nothing. POSIX only: on Windows
// /dev/null does not exist and the URI/open rules differ (unit-proved for
// the helper only; no Windows selection-path run on this host).
func TestWorkspaceSymbolSelectionOfSpecialFileRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("special-file selection refusal fixture is POSIX (/dev/null); Windows selection path not run on this host")
	}
	fi, err := os.Stat("/dev/null")
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		t.Skip("/dev/null is not a character device on this host")
	}
	h := newTestHarness(t, 120, 30)
	defer h.stop()

	main := filepath.Join(h.dir, "main.js")
	if err := os.WriteFile(main, []byte("// main file\nsecond line\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.openFile(main)

	zero := lsp.Position{Line: 0, Character: 0}
	h.app.ShowWorkspaceSymbols([]lsp.WorkspaceSymbol{
		{Name: "devNullTarget", Location: lsp.Location{URI: "file:///dev/null", Range: lsp.Range{Start: zero, End: zero}}},
	})
	h.redraw()
	h.assertContains("devNullTarget")
	if got := h.app.EditorGroup.ActiveFilePath(); got != main {
		t.Fatalf("listing opened %q before selection, want %q", got, main)
	}

	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	h.redraw()
	if h.app.Root.HasOverlay() {
		t.Fatal("workspace symbol picker should close after selection")
	}
	if got := h.app.EditorGroup.ActiveFilePath(); got != main {
		t.Fatalf("policy-denied selection opened %q, want refusal with active file still %q", got, main)
	}
	h.assertContains("Cannot open")
	h.assertContains("/dev/null")
	cursor := h.app.EditorGroup.Editor.Cursor
	if cursor.Line != 0 {
		t.Fatalf("cursor moved to line %d after refused selection, want unchanged line 0", cursor.Line)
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
