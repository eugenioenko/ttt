package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/gdamore/tcell/v3"
)

func TestMarkdownPreviewToggleClickAndCommands(t *testing.T) {
	clipboard.DisableSystem()
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	path := filepath.Join(h.dir, "preview.md")
	content := "**preview marker**\n\n"
	for i := 0; i < 45; i++ {
		content += fmt.Sprintf("row %02d\n\n", i)
	}
	requireNoError(t, os.WriteFile(path, []byte(content), 0644))
	h.openFile(path)
	h.redraw()
	g := h.app.EditorGroup
	h.assertContains("  Preview")
	h.assertContains("⋮")
	r := g.TabBar.PreviewButton.GetRect()
	h.click(r.X+1, r.Y)
	if g.IsEditorActive() || !strings.Contains(h.screenText(), "preview marker") || strings.Contains(h.screenText(), "**preview marker**") {
		t.Fatalf("click did not show rendered Markdown: rect=%+v editor=%v\n%s", r, g.IsEditorActive(), h.screenText())
	}
	h.assertContains("✓ Preview   ⋮")
	before := g.ActiveBuffer().Version()
	h.pressRune('x')
	h.pressCtrl(tcell.KeyCtrlZ)
	if g.ActiveBuffer().Version() != before {
		t.Fatal("preview edited underlying source")
	}
	h.pressKey(tcell.KeyEnd, 0)
	h.assertContains("row 44")
	h.exec("editor.selectAll")
	h.exec("editor.copy")
	if got := clipboard.Get(); !strings.Contains(got, "preview marker") || strings.Contains(got, "**preview marker**") {
		t.Fatalf("preview copy returned %q", got)
	}
	h.exec("editor.toggleMarkdownPreview")
	if !g.IsEditorActive() {
		t.Fatal("command did not restore source")
	}
	h.assertContains("**preview marker**")
	h.pressRune('X')
	h.exec("editor.toggleMarkdownPreview")
	h.assertContains("Xpreview marker")
	h.exec("file.save")
	saved, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(saved), "X**preview marker**") {
		t.Fatalf("preview save returned %q: %v", saved, err)
	}
	h.exec("editor.toggleMarkdownPreview")
	h.pressCtrl(tcell.KeyCtrlZ)
	if g.ActiveBuffer().Lines[0] != "**preview marker**" {
		t.Fatal("toggle lost source undo")
	}
}
