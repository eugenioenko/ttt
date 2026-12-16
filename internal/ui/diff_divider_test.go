package ui

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestDiffDividerResize(t *testing.T) {
	for _, editable := range []bool{false, true} {
		name := "readonly"
		if editable {
			name = "editable"
		}
		t.Run(name, func(t *testing.T) {
			old := []string{strings.Repeat("old ", 25), "tail"}
			cur := []string{strings.Repeat("new ", 25), "tail"}
			f := newLiveDiffFixture(t, old, cur, DiffModeSplit, 100, 20)
			d := f.d
			if !editable {
				d = NewDiffEditorWidget("test.txt", diff.FileDiff{}, old, cur, true)
			}
			d.SetWrapMode(DiffWrapOn)
			r := Rect{X: 7, Y: 3, W: 100, H: 20}
			render := func() {
				grid := makeGrid(120, 25)
				d.SetRect(r)
				d.Render(NewRenderSurface(grid, r))
			}
			render()
			x, y := d.right.GetRect().X-1, r.Y+1
			if d.PointerShapeAt(x, y) != term.PointerEWResize {
				t.Fatal("missing resize pointer")
			}
			if d.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0)) != EventCaptured {
				t.Fatal("divider press did not capture")
			}
			d.HandleEvent(tcell.NewEventMouse(x+15, y, tcell.Button1, 0))
			render()
			if got := d.right.GetRect().X; got != x+16 {
				t.Fatalf("right pane starts at %d, want %d", got, x+16)
			}
			if d.left.Viewport.Width != d.right.Viewport.Width || d.left.layout().total() != d.right.layout().total() {
				t.Fatal("resizing lost wrapped row alignment")
			}
			d.HandleEvent(tcell.NewEventMouse(-100, -100, tcell.ButtonNone, 0))
			if d.OwnsPointerCapture() {
				t.Fatal("release outside widget retained capture")
			}
			textX := d.right.GetRect().X + d.right.GutterWidth()
			d.HandleEvent(tcell.NewEventMouse(textX, r.Y, tcell.Button1, 0))
			d.HandleEvent(tcell.NewEventMouse(textX+3, r.Y, tcell.Button1, 0))
			d.HandleEvent(tcell.NewEventMouse(textX+3, r.Y, tcell.ButtonNone, 0))
			if text := d.SelectedText(); text != "new" {
				t.Fatalf("selection after resizing = %q, want new", text)
			}
			d.HandleEvent(tcell.NewEventMouse(x+15, y, tcell.Button1, 0))
			d.HandleEvent(tcell.NewEventMouse(1000, y, tcell.Button1, 0))
			render()
			if d.right.GetRect().W != 10 {
				t.Fatalf("minimum pane width = %d, want 10", d.right.GetRect().W)
			}
			if !d.CancelPointerCapture() || d.OwnsPointerCapture() {
				t.Fatal("cancel did not release divider")
			}
			r.W = 12
			render()
			if d.left.GetRect().W < 1 || d.right.GetRect().W < 1 {
				t.Fatal("terminal resize hid a pane")
			}
			d.SetMode(DiffModeUnified)
			render()
			if d.PointerShapeAt(d.divider.line.X, r.Y) == term.PointerEWResize {
				t.Fatal("unified mode retained a divider")
			}
		})
	}
}

func TestCommitDetailDividerSharedAcrossFiles(t *testing.T) {
	d := NewCommitDetailWidget("/repo", "full", "abc1234", false)
	fd := diff.Parse("--- a/f.txt\n+++ b/f.txt\n@@ -1,1 +1,1 @@\n-" + strings.Repeat("old ", 25) + "\n+" + strings.Repeat("new ", 25) + "\n")
	d.SetDetail("Subject", []CommitDetailFile{{Path: "a.txt", Diff: fd}, {Path: "b.txt", Diff: fd}}, "")
	d.SetWrapMode(DiffWrapOn)
	renderDetail(d, 100, 40)
	v := d.Files[0].view
	x, y := v.divider.line.X, v.divider.line.Y
	before := d.totalVisualRows
	if d.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0)) != EventCaptured {
		t.Fatal("embedded divider press did not capture")
	}
	d.HandleEvent(tcell.NewEventMouse(x+20, y, tcell.Button1, 0))
	renderDetail(d, 100, 40)
	if d.totalVisualRows <= before {
		t.Fatal("resize did not recalculate wrapped rows")
	}
	for _, file := range d.Files {
		if got := file.view.right.GetRect().X; got != x+21 {
			t.Fatalf("%s right pane starts at %d, want %d", file.Path, got, x+21)
		}
		if file.view.left.layout().total() != file.view.right.layout().total() {
			t.Fatal("embedded panes lost wrapped row alignment")
		}
	}
	if d.layoutRightStart != x+21+d.gutterW {
		t.Fatal("scrollbar geometry did not follow the split")
	}
	if d.PointerShapeAt(-100, -100) != term.PointerEWResize || !d.OwnsPointerCapture() {
		t.Fatal("drag lost pointer capture outside diff")
	}
	d.HandleEvent(tcell.NewEventMouse(-100, -100, tcell.ButtonNone, 0))
	renderDetail(d, 100, 40)
	if d.OwnsPointerCapture() {
		t.Fatal("release retained capture")
	}
	v = d.Files[1].view
	x, y = v.divider.line.X, v.divider.line.Y
	d.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	if !d.CancelPointerCapture() || d.OwnsPointerCapture() {
		t.Fatal("cancel retained divider capture")
	}
	d.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	renderDetail(d, 100, 40)
	if !d.OwnsPointerCapture() {
		t.Fatal("mode-change fixture did not start a divider drag")
	}
	d.SetMode(DiffModeUnified)
	if d.OwnsPointerCapture() || d.PointerShapeAt(x, y) == term.PointerEWResize {
		t.Fatal("mode change retained divider capture or resize pointer")
	}
	for _, file := range d.Files {
		if file.view.divider.dragging {
			t.Fatal("mode change retained a child divider drag")
		}
	}
	renderDetail(d, 100, 40)
	d.SetMode(DiffModeSplit)
	renderDetail(d, 100, 40)
	if got := d.Files[0].view.divider.line.X; got != x {
		t.Fatalf("split position lost after mode change: %d, want %d", got, x)
	}
}
