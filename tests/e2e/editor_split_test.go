package e2e

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/app"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestEditorSplitUntitledBuffersAreIndependentAndNumbered(t *testing.T) {
	h := newTestHarness(t, 160, 44)
	defer h.stop()
	h.exec("editor.split")
	h.exec("editor.splitDown")
	h.exec("editor.splitDown")
	groups := h.app.EditorSplit.Groups()
	if len(groups) != 4 {
		t.Fatalf("groups = %d, want 4", len(groups))
	}
	for i, want := range []string{"untitled", "untitled-2", "untitled-3", "untitled-4"} {
		group := groups[i]
		if group.TabCount() != 1 || group.ActiveFilePath() != want {
			t.Fatalf("group %d: tabs %d, name %q, want one %q", i, group.TabCount(), group.ActiveFilePath(), want)
		}
		for _, other := range groups[:i] {
			if group.ActiveBuffer() == other.ActiveBuffer() || group.Editor.Undo == other.Editor.Undo {
				t.Fatal("new split shared a buffer or undo history")
			}
		}
	}
	h.typeText("only here")
	for _, group := range groups[:3] {
		if group.ActiveBuffer().Lines[0] != "" {
			t.Fatal("typing in one untitled changed another group")
		}
	}
	h.app.Root.SetFocus(groups[0])
	h.exec("file.new")
	if groups[0].ActiveFilePath() != "untitled-5" {
		t.Fatalf("new file reused another group's name: %q", groups[0].ActiveFilePath())
	}
}

func TestEditorSplitMiddleClickClosesClickedGroupTab(t *testing.T) {
	for _, clickLeft := range []bool{false, true} {
		t.Run(map[bool]string{false: "right", true: "left"}[clickLeft], func(t *testing.T) {
			h := newTestHarness(t, 140, 32)
			defer h.stop()
			left := h.app.EditorGroup
			if err := left.OpenFile(filepath.Join(h.dir, "alpha.txt")); err != nil {
				t.Fatal(err)
			}
			h.exec("editor.split")
			right := h.app.EditorGroup
			if err := right.OpenFile(filepath.Join(h.dir, "beta.txt")); err != nil {
				t.Fatal(err)
			}
			clicked, keep := right, left
			if clickLeft {
				clicked, keep = left, right
			}
			h.app.Root.SetFocus(keep)
			h.redraw()
			path := keep.ActiveFilePath()
			r := clicked.TabBar.GetRect()
			h.app.Root.HandleEvent(tcell.NewEventMouse(r.X+4, r.Y+1, tcell.Button3, 0))
			h.app.Root.HandleEvent(tcell.NewEventMouse(r.X+4, r.Y+1, tcell.ButtonNone, 0))
			h.redraw()
			if len(h.app.EditorSplit.Groups()) != 1 || h.app.EditorGroup != keep || keep.TabCount() != 1 || keep.ActiveFilePath() != path {
				t.Fatal("middle-click closed a tab in the wrong editor group")
			}
		})
	}
}

func TestEditorSplitUntitledPlaceholderLifecycle(t *testing.T) {
	for _, state := range []string{"untouched", "edited", "undone", "saved"} {
		t.Run(state, func(t *testing.T) {
			h := newTestHarness(t, 140, 32)
			defer h.stop()
			h.exec("editor.splitDown")
			group := h.app.EditorGroup
			buf := group.ActiveBuffer()
			if state != "untouched" {
				h.typeText("draft")
			}
			if state == "undone" {
				h.exec("editor.undo")
				if buf.Dirty || buf.Lines[0] != "" {
					t.Fatal("undo did not return the document to its initial clean contents")
				}
			}
			if state == "saved" && !group.SaveAs(filepath.Join(h.dir, "draft.txt")) {
				t.Fatal("could not save untitled document")
			}
			originalPath := group.ActiveFilePath()
			path := filepath.Join(h.dir, "alpha.txt")
			if err := group.OpenFile(path); err != nil {
				t.Fatal(err)
			}
			if group.ActiveFilePath() != path {
				t.Fatal("opened file did not become active")
			}
			if state == "untouched" {
				if group.TabCount() != 1 || group.BufferForPath(originalPath) != nil {
					t.Fatal("opening a file kept the untouched placeholder")
				}
			} else if group.TabCount() != 2 || group.BufferForPath(originalPath) != buf {
				t.Fatal("opening a file replaced a document that had been edited")
			}
		})
	}
}

func TestEditorSplitMoreMenuAndEditing(t *testing.T) {
	for _, closeRight := range []bool{false, true} {
		t.Run(map[bool]string{false: "close from left", true: "close from right"}[closeRight], func(t *testing.T) {
			h := newTestHarness(t, 140, 32)
			defer h.stop()
			left := h.app.EditorGroup
			alpha, beta := filepath.Join(h.dir, "alpha.txt"), filepath.Join(h.dir, "beta.txt")
			if err := left.OpenFile(alpha); err != nil {
				t.Fatal(err)
			}
			left.CommitActiveTab()
			if err := left.OpenFile(beta); err != nil {
				t.Fatal(err)
			}
			h.app.FocusEditor()
			h.pressRune('R')
			buf, stack := left.ActiveBuffer(), left.Editor.Undo
			chooseEditorMore(t, h, "Split Right")
			right := h.app.EditorGroup
			if left == right || len(h.app.EditorSplit.Groups()) < 2 || right.ActiveBuffer() == buf || right.Editor.Undo == stack || right.ActiveBuffer().Lines[0] != "" {
				t.Fatal("split did not create an independent empty document")
			}
			if err := right.OpenFile(beta); err != nil {
				t.Fatal(err)
			}
			if right.TabCount() != 1 || right.ActiveBuffer() != buf || right.Editor.Undo != stack {
				t.Fatal("opening the shared document did not replace the empty placeholder")
			}
			if left.ActiveFilePath() != beta || right.ActiveFilePath() != beta {
				t.Fatal("split lost the open files")
			}
			if left.GetRect().Y != right.GetRect().Y || left.GetRect().H != right.GetRect().H {
				t.Fatal("split groups are not aligned")
			}
			if delta := left.GetRect().W - right.GetRect().W; delta < -1 || delta > 1 {
				t.Fatal("split did not start in equal halves")
			}
			h.exec("editor.undo")
			if buf.Lines[0] != "b" {
				t.Fatalf("undo after moving tab = %q", buf.Lines[0])
			}
			h.pressRune('R')
			left.SwitchToTabByPath(alpha)
			r := left.Editor.GetRect()
			h.click(r.X+left.Editor.GutterWidth(), r.Y)
			h.pressRune('L')
			if h.app.EditorGroup != left || left.ActiveBuffer().Lines[0] != "La" || right.ActiveBuffer().Lines[0] != "Rb" {
				t.Fatal("clicking the left group did not route edits to it")
			}
			h.exec("focus.nextGroup")
			if h.app.EditorGroup != right || h.app.Root.Focused != right {
				t.Fatal("focus cycling did not reach the right group")
			}
			if !closeRight {
				h.exec("focus.prevGroup")
			}
			chooseEditorMore(t, h, "Close Split")
			if len(h.app.EditorSplit.Groups()) > 1 || h.app.EditorGroup.TabCount() != 2 {
				t.Fatal("closing split did not merge both groups")
			}
			if h.app.EditorGroup.BufferForPath(alpha).Lines[0] != "La" || h.app.EditorGroup.BufferForPath(beta).Lines[0] != "Rb" {
				t.Fatal("closing split lost edits")
			}
			h.exec("editor.split")
			h.exec("editor.closeSplit")
			if h.app.EditorGroup.TabCount() != 2 {
				t.Fatal("repeated split changed the tab count")
			}
		})
	}
}

func TestEditorSplitDivider(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	h.exec("editor.split")
	h.redraw()
	layout := h.app.EditorSplit
	split := layout.Split
	x, y := split.DividerScreenX(), split.GetRect().Y+4
	assertEditorDividerSkipsTabs(t, h, x)
	tabs := layout.Groups()[0].TabBar.GetRect()
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, tabs.Y+1, tcell.Button1, 0))
	if split.OwnsPointerCapture() {
		t.Fatal("tab-bar gap captured a resize drag")
	}
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
	h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
	h.redraw()
	if split.DividerScreenX() != x {
		t.Fatal("dragging the tab-bar gap resized the split")
	}
	if shape := h.app.Root.PointerShapeAt(x, y); shape != term.PointerEWResize {
		t.Fatalf("divider did not show the resize pointer: %q", shape)
	}
	for _, event := range []*tcell.EventMouse{
		tcell.NewEventMouse(x, y, tcell.Button1, 0),
		tcell.NewEventMouse(x+12, y, tcell.Button1, 0),
		tcell.NewEventMouse(x+12, y, tcell.ButtonNone, 0),
	} {
		h.app.Root.HandleEvent(event)
		h.redraw()
	}
	if split.DividerScreenX() != x+12 || split.OwnsPointerCapture() {
		t.Fatalf("divider ended at %d, want %d, captured %v", split.DividerScreenX(), x+12, split.OwnsPointerCapture())
	}
	assertEditorDividerSkipsTabs(t, h, split.DividerScreenX())
	h.exec("editor.closeSplit")
	h.redraw()
	if len(layout.Groups()) != 1 || layout.Group.GetRect().W != layout.GetRect().W {
		t.Fatal("closing split did not restore the full editor width")
	}
}

func assertEditorDividerSkipsTabs(t *testing.T, h *testHarness, x int) {
	t.Helper()
	cells, width, _ := h.screen.GetContents()
	for _, group := range h.app.EditorSplit.Groups() {
		tabs := group.TabBar.GetRect()
		if tabs.Y != h.app.EditorSplit.GetRect().Y {
			continue
		}
		for y := tabs.Y; y < tabs.Y+tabs.H; y++ {
			want := " "
			if y == tabs.Y+tabs.H-1 {
				want = string(h.app.Borders.TopTee)
			}
			if got := cells[y*width+x].Str; got != want {
				t.Fatalf("divider at (%d, %d) = %q, want %q", x, y, got, want)
			}
			if h.app.Root.PointerShapeAt(x, y) == term.PointerEWResize {
				t.Fatalf("tab-bar gap showed a resize pointer at (%d, %d)", x, y)
			}
		}
	}
}

func TestEditorSplitExistingFileAndQuit(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	path := filepath.Join(h.dir, "alpha.txt")
	left := h.app.EditorGroup
	if err := left.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	h.exec("editor.split")
	right := h.app.EditorGroup
	if err := right.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	h.pressRune('x')
	h.app.Root.SetFocus(left)
	if err := left.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	if h.app.EditorGroup != left || left.BufferForPath(path) != right.ActiveBuffer() {
		t.Fatal("opening an existing file did not share its buffer in the focused group")
	}
	h.app.Root.SetFocus(left)
	if err := left.OpenFile(filepath.Join(h.dir, "beta.txt")); err != nil {
		t.Fatal(err)
	}
	h.exec("editor.quit")
	if !h.app.Root.HasOverlay() || !*h.app.Running {
		t.Fatal("quit ignored unsaved edits in the inactive group")
	}
	h.pressKey(tcell.KeyEscape, 0)
	if err := left.OpenFile(filepath.Join(h.dir, "beta.txt")); err != nil {
		t.Fatal(err)
	}
	h.pressRune('y')
	h.app.Settings.Editor.SaveAllOnQuit = true
	h.app.Settings.Editor.SaveAllOnQuitExceptUnnamed = false
	h.exec("editor.quit")
	h.pressRune('s')
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "xa\n" || *h.app.Running {
		t.Fatalf("save all and quit = %q, %v, running %v", content, err, *h.app.Running)
	}
	if content, err := os.ReadFile(filepath.Join(h.dir, "beta.txt")); err != nil || string(content) != "yb\n" {
		t.Fatalf("save all missed the other group: %q, %v", content, err)
	}
	h.app.CloseEditorSplit()
}

func chooseEditorMore(t *testing.T, h *testHarness, label string) {
	t.Helper()
	h.redraw()
	r := h.app.EditorGroup.TabBar.MoreButton.GetRect()
	h.click(r.X+1, r.Y)
	menu, ok := h.app.Root.Focused.(*ui.ContextMenuWidget)
	if !ok {
		t.Fatalf("More menu = %T", h.app.Root.Focused)
	}
	index := -1
	for i, item := range menu.Items {
		if item.Label == label {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatalf("More menu = %T, want first item %q", h.app.Root.Focused, label)
	}
	for menu.Selected != index {
		h.pressKey(tcell.KeyDown, 0)
	}
	h.pressKey(tcell.KeyEnter, 0)
}

func TestEditorSplitFourGroupsAndDirectionalFocus(t *testing.T) {
	h := newTestHarness(t, 180, 50)
	defer h.stop()
	leftTop := h.app.EditorGroup
	h.exec("editor.split")
	rightTop := h.app.EditorGroup
	h.exec("editor.splitDown")
	rightBottom := h.app.EditorGroup
	h.exec("focus.editorLeft")
	if h.app.EditorGroup != leftTop {
		t.Fatal("left focus did not reach the adjacent group")
	}
	h.exec("editor.splitDown")
	leftBottom := h.app.EditorGroup
	if len(h.app.EditorSplit.Groups()) != 4 {
		t.Fatal("split did not create four groups")
	}
	h.exec("focus.editorUp")
	if h.app.EditorGroup != leftTop {
		t.Fatal("up focus did not reach the adjacent group")
	}
	h.exec("focus.editorRight")
	if h.app.EditorGroup != rightTop {
		t.Fatal("right focus did not reach the adjacent group")
	}
	h.exec("focus.editorDown")
	if h.app.EditorGroup != rightBottom {
		t.Fatal("down focus did not reach the adjacent group")
	}
	h.pressCtrl(tcell.KeyCtrlK)
	h.pressKey(tcell.KeyLeft, 0)
	if h.app.EditorGroup != leftBottom {
		t.Fatal("directional focus chord did not reach the left group")
	}
	if !leftBottom.TabBar.GroupActive || rightBottom.TabBar.GroupActive || !rightTop.TabBar.ShowGroupFocus {
		t.Fatal("active group indication did not follow focus")
	}
	h.exec("editor.equalizeGroups")
	if delta := leftTop.GetRect().H - leftBottom.GetRect().H; delta < -1 || delta > 1 {
		t.Fatal("equalizing did not balance row heights")
	}
	crossX := leftTop.GetRect().X + leftTop.GetRect().W
	assertEditorDividerSkipsTabs(t, h, crossX)
	groupCount, activeCount := 0, 0
	var inspect func(*app.DebugWidgetNode)
	inspect = func(node *app.DebugWidgetNode) {
		if node.Type == "EditorGroup" {
			groupCount++
			if node.Props["active_group"] == true {
				activeCount++
			}
		}
		for _, child := range node.Children {
			inspect(child)
		}
	}
	inspect(h.app.BuildDebugState().WidgetTree)
	if groupCount != 4 || activeCount != 1 {
		t.Fatalf("debug reported %d groups, %d active", groupCount, activeCount)
	}

	for len(h.app.EditorSplit.Groups()) > 1 {
		h.exec("editor.closeSplit")
	}
}

func TestEditorSplitCloseLastSharedView(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	left := h.app.EditorGroup
	alpha, beta := filepath.Join(h.dir, "alpha.txt"), filepath.Join(h.dir, "beta.txt")
	requireNoError(t, left.OpenFile(alpha))
	h.exec("editor.split")
	if err := h.app.EditorGroup.OpenFile(alpha); err != nil {
		t.Fatal(err)
	}
	right := h.app.EditorGroup
	if left.ActiveBuffer() != right.ActiveBuffer() || len(h.app.EditorSplit.Groups()) != 2 {
		t.Fatal("opening an existing file did not share the document")
	}
	h.pressRune('x')
	h.exec("tab.close")
	if len(h.app.EditorSplit.Groups()) != 1 || h.app.Root.HasOverlay() || !left.ActiveBuffer().Dirty {
		t.Fatal("closing one shared view lost the document or kept an empty group")
	}
	h.exec("editor.split")
	if err := h.app.EditorGroup.OpenFile(beta); err != nil {
		t.Fatal(err)
	}
	if h.app.EditorGroup.ActiveFilePath() != beta || left.ActiveFilePath() != alpha {
		t.Fatal("opening another file in a split replaced the original document")
	}
	h.exec("editor.closeSplit")
	left.SwitchToTabByPath(alpha)
	h.app.Root.SetFocus(left)
	h.exec("tab.close")
	if !h.app.Root.HasOverlay() {
		t.Fatal("closing the last dirty view did not ask to save")
	}
	h.pressKey(tcell.KeyEscape, 0)
}

func TestEditorSplitReloadSettingsAndSharedUndo(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	path := filepath.Join(h.dir, "alpha.txt")
	left := h.app.EditorGroup
	requireNoError(t, left.OpenFile(path))
	h.exec("editor.split")
	if err := h.app.EditorGroup.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	right := h.app.EditorGroup
	if err := os.WriteFile(path, []byte("external\n"), 0644); err != nil {
		t.Fatal(err)
	}
	h.app.HandleFileChanged(path)
	h.redraw()
	if right.ActiveBuffer().Lines[0] != "external" || left.Editor.Undo != right.Editor.Undo {
		t.Fatal("external reload split the shared document or undo history")
	}
	h.pressRune('x')
	h.app.Root.SetFocus(left)
	h.exec("editor.undo")
	if right.ActiveBuffer().Lines[0] != "external" || left.ActiveBuffer().Dirty {
		t.Fatal("undo in the other group did not restore the reloaded document")
	}
	s := *h.app.Settings
	s.Editor.LineNumbers = false
	s.Editor.IndentGuides = true
	h.app.ApplySettings(s)
	if left.Editor.LineNumbers || right.Editor.LineNumbers || !left.Editor.IndentGuides || !right.Editor.IndentGuides {
		t.Fatal("live settings were applied to only one group")
	}
}

func TestEditorSplitInheritsKeyboardModifierPreference(t *testing.T) {
	h := newTestHarness(t, 140, 32)
	defer h.stop()
	h.app.Root.SetControlModifiers(tcell.ModMeta)
	h.exec("editor.split")
	h.typeText("one two")
	h.pressKey(tcell.KeyLeft, tcell.ModMeta)
	if _, col := h.app.EditorGroup.ActiveCursor(); col != 4 {
		t.Fatalf("word movement in the new group ignored Super preference: col %d", col)
	}
	h.app.Root.SetControlModifiers(tcell.ModCtrl)
	h.pressKey(tcell.KeyEnd, 0)
	h.pressKey(tcell.KeyLeft, tcell.ModCtrl)
	if _, col := h.app.EditorGroup.ActiveCursor(); col != 4 {
		t.Fatalf("new group did not follow changed modifier preference: col %d", col)
	}
}

func TestEditorSplitBorderHighlightIsOptionalAndLeavesTabNamesAlone(t *testing.T) {
	h := newTestHarness(t, 160, 42)
	defer h.stop()
	left := h.app.EditorGroup
	h.exec("editor.split")
	right := h.app.EditorGroup
	check := func(group *ui.EditorGroupWidget, border term.Style) {
		t.Helper()
		cells := h.renderer.NextFrame(h.app.Root.Width, h.app.Root.Height)
		h.app.Root.Render(cells)
		r := group.TabBar.GetRect()
		if cells[r.Y][r.X].Style != border {
			t.Fatalf("tab border style = %v, want %v", cells[r.Y][r.X].Style, border)
		}
		if cells[r.Y+1][r.X+2].Style != term.StyleActiveTab {
			t.Fatal("split focus changed the tab name background")
		}
	}
	check(left, term.StyleBorder)
	check(right, term.StyleBorderActive)
	s := *h.app.Settings
	s.Appearance.HighlightActiveGroupBorder = false
	h.app.ApplySettings(s)
	check(right, term.StyleBorder)
	if !left.Editor.Passive || right.Editor.Passive {
		t.Fatal("turning border highlighting off changed active-line ownership")
	}
	s.Appearance.HighlightActiveGroupBorder = true
	h.app.ApplySettings(s)
	check(left, term.StyleBorder)
	check(right, term.StyleBorderActive)
	h.app.Root.SetFocus(left)
	check(left, term.StyleBorderActive)
	check(right, term.StyleBorder)
	h.exec("editor.splitDown")
	check(h.app.EditorGroup, term.StyleBorderActive)
	s.Appearance.HighlightActiveGroupBorder = false
	h.app.ApplySettings(s)
	for _, group := range h.app.EditorSplit.Groups() {
		check(group, term.StyleBorder)
	}
}

func TestEditorSplitGroupLimit(t *testing.T) {
	h := newTestHarness(t, 240, 100)
	defer h.stop()
	for count := 1; count < ui.MaxEditorGroups; count *= 2 {
		for _, group := range h.app.EditorSplit.Groups() {
			h.app.Root.SetFocus(group)
			r := group.GetRect()
			if r.W >= 2*r.H {
				h.exec("editor.split")
			} else {
				h.exec("editor.splitDown")
			}
		}
	}
	h.exec("editor.split")
	h.exec("editor.splitDown")
	if got := len(h.app.EditorSplit.Groups()); got != 16 {
		t.Fatalf("groups = %d, want 16", got)
	}
}

func TestEditorSplitHorizontalDragFollowsVisibleBorder(t *testing.T) {
	for _, style := range []string{"extended", "hidden", "auto-hide"} {
		t.Run(style, func(t *testing.T) {
			h := newTestHarness(t, 140, 44)
			defer h.stop()
			h.exec("editor.split")
			h.exec("editor.splitDown")
			layout := h.app.EditorSplit.Second
			bottom := layout.Second.Group
			for _, group := range h.app.EditorSplit.Groups() {
				group.TabBar.SetStyle(style)
			}
			h.redraw()
			tabs := bottom.TabBar.GetRect()
			x, y := tabs.X+tabs.W-6, tabs.Y+tabs.H-1
			if got := h.app.Root.PointerShapeAt(x, y); got != term.PointerNSResize {
				t.Fatalf("visible border pointer = %q, want vertical resize", got)
			}
			if tabs.H > 1 {
				if h.app.Root.PointerShapeAt(x, tabs.Y) == term.PointerNSResize {
					t.Fatal("invisible header boundary is still a resize target")
				}
				for _, row := range []int{tabs.Y + 1, y} {
					h.click(tabs.X+3, row)
					if layout.Split.OwnsPointerCapture() || h.app.EditorGroup != bottom {
						t.Fatal("tab click started a resize or failed to activate its group")
					}
				}
			}
			h.app.Root.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
			if !layout.Split.Dragging() {
				t.Fatal("visible border press did not start resizing")
			}
			for _, target := range []int{y, y + 3, y - 2} {
				h.app.Root.HandleEvent(tcell.NewEventMouse(x, target, tcell.Button1, 0))
				h.redraw()
				tabs = bottom.TabBar.GetRect()
				if got := tabs.Y + tabs.H - 1; got != target {
					t.Fatalf("border jumped to row %d, want pointer row %d", got, target)
				}
			}
			h.app.Root.HandleEvent(tcell.NewEventMouse(x, y-2, tcell.ButtonNone, 0))
			if h.app.Root.PointerCaptureActive() {
				t.Fatal("divider retained capture after release")
			}
			for _, group := range h.app.EditorSplit.Groups() {
				if group.Editor.Selection.Active {
					t.Fatal("resizing selected editor text")
				}
			}
		})
	}
}
