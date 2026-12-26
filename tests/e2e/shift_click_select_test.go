package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func openShiftClickFile(t *testing.T) (*testHarness, *ui.EditorPaneWidget) {
	t.Helper()
	h := newTestHarness(t, 80, 24)
	path := filepath.Join(h.dir, "shift_click.txt")
	if err := os.WriteFile(path, []byte("alpha\nbravo\ncharlie\ndelta\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.openFile(path)
	h.app.FocusEditor()
	h.redraw()
	return h, h.app.EditorGroup.Editor
}

func selectedText(e *ui.EditorPaneWidget) string {
	return e.Selection.Text(e.Buf.Lines, e.Cursor.Line, e.Cursor.Col)
}

func (h *testHarness) shiftClick(x, y int) {
	h.t.Helper()
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, tcell.ModShift))
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, tcell.ModNone))
	h.redraw()
}

func TestShiftClickExtendsSelection(t *testing.T) {
	h, e := openShiftClickFile(t)
	defer h.stop()
	r := e.GetRect()
	x0 := r.X + e.GutterWidth()

	h.click(x0+1, r.Y)
	h.shiftClick(x0+3, r.Y+2)
	if got := selectedText(e); got != "lpha\nbravo\ncha" {
		t.Fatalf("selection after Shift+Click = %q", got)
	}

	// A second Shift+Click keeps the anchor, also when it lands before it.
	h.shiftClick(x0+2, r.Y+1)
	if got := selectedText(e); got != "lpha\nbr" {
		t.Fatalf("selection after second Shift+Click = %q", got)
	}
	h.click(x0+4, r.Y+3)
	h.shiftClick(x0, r.Y)
	if got := selectedText(e); got != "alpha\nbravo\ncharlie\ndelt" {
		t.Fatalf("selection after backward Shift+Click = %q", got)
	}

	// A plain click drops the selection.
	h.click(x0, r.Y+1)
	if got := selectedText(e); got != "" {
		t.Fatalf("selection after plain click = %q, want none", got)
	}
}

func TestShiftClickExtendsKeyboardSelection(t *testing.T) {
	h, e := openShiftClickFile(t)
	defer h.stop()
	r := e.GetRect()
	x0 := r.X + e.GutterWidth()
	h.pressKey(tcell.KeyRight, tcell.ModShift)
	h.shiftClick(x0+2, r.Y+1)
	if got := selectedText(e); got != "alpha\nbr" {
		t.Fatalf("selection = %q", got)
	}
}
