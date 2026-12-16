package ui

import (
	"github.com/gdamore/tcell/v3"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/scm"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

const mergeFixture = "pre\n<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> topic\nmiddle\n<<<<<<< HEAD\n=======\nnew\n>>>>>>> topic\npost"

func openTestMerge(t *testing.T) (*EditorGroupWidget, *MergeEditorWidget, string) {
	t.Helper()
	return openTestMergeFiles(t, mergeFixture, "pre\nleft\nmiddle\npost", "pre\nright\nmiddle\nnew\npost")
}

func openTestMergeFiles(t *testing.T, worktree, current, incoming string) (*EditorGroupWidget, *MergeEditorWidget, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte(worktree), 0600); err != nil {
		t.Fatal(err)
	}
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	if err := g.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	inputs := scm.ConflictInputs{Current: scm.FileContent{Content: current, Exists: true}, Incoming: scm.FileContent{Content: incoming, Exists: true}}
	if !g.OpenMerge(inputs, config.MergeTwo, func(string, func()) { t.Error("unexpected overwrite") }, nil) {
		t.Fatal("open merge")
	}
	t.Cleanup(g.EndMerge)
	return g, g.MergeEditor(), path
}

func TestMergeHeaderPadding(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.SetRect(Rect{W: 60, H: 16})
	grid := makeGrid(60, 16)
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		g.SwitchMergeView(layout)
		m.Render(NewRenderSurface(grid, m.GetRect()))
		checkbox := icons.Active(icons.MergeUnchecked)
		for k, title := range []string{checkbox + " Incoming", checkbox + " Current", " Results"} {
			r := m.pane(k).GetRect()
			for col, ch := range []rune(title) {
				if got := grid[r.Y-1][r.X+col].Ch; got != ch {
					t.Fatalf("%s header %q column %d: got %q, want %q", layout, title, col, got, ch)
				}
			}
		}
	}
}

func TestBulkMergeControls(t *testing.T) {
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		t.Run(layout, func(t *testing.T) {
			g, m, _ := openTestMerge(t)
			g.SwitchMergeView(layout)
			g.SetRect(Rect{X: 2, Y: 1, W: 120, H: 24})
			grid := makeGrid(124, 26)
			render := func() { g.Render(NewRenderSurface(grid, g.GetRect())) }
			render()
			click := func(r Rect, hint string) {
				t.Helper()
				if got, _ := g.MergeHeaderHintAt(r.X, r.Y); got != hint || g.PointerShapeAt(r.X, r.Y) != term.PointerHand {
					t.Fatalf("header at %+v: got hint %q, want %q", r, got, hint)
				}
				wantStyle := term.StyleDefault
				if r == m.reset.GetRect() {
					wantStyle = term.StyleButtonFilled
				}
				if cell := grid[r.Y][r.X]; cell.Style != wantStyle {
					t.Fatalf("header button at %+v has style %v, want %v", r, cell.Style, wantStyle)
				}
				m.HandleEvent(tcell.NewEventMouse(r.X, r.Y, tcell.Button1, 0))
				m.HandleEvent(tcell.NewEventMouse(r.X, r.Y, tcell.ButtonNone, 0))
				render()
			}
			for side, button := range m.acceptAll {
				if r, pane := button.GetRect(), m.sources[side].GetRect(); r.X != pane.X+bookmarkColumn || r.Y != pane.Y-1 ||
					grid[r.Y][r.X].Ch != icons.Rune(icons.MergeUnchecked) || grid[r.Y][r.X+1].Ch != ' ' {
					t.Fatalf("source header and checkbox column are misaligned: %+v %+v", r, pane)
				}
			}
			m.preview.Cursor.Line, m.preview.Cursor.Col = 0, 3
			g.PasteText("!")
			before := slices.Clone(g.ActiveBuffer().Lines)
			click(m.acceptAll[0].GetRect(), "Accept All Incoming Changes")
			if m.acceptAll[0].Config.Icon != icons.MergeChecked || m.acceptAll[1].Config.Icon != icons.MergeUnchecked {
				t.Fatal("header checkboxes do not reflect the selected side")
			}
			incoming := []string{"pre!", "right", "middle", "new", "post"}
			if m.Remaining() != 0 || !slices.Equal(g.ActiveBuffer().Lines, incoming) {
				t.Fatal("bulk incoming", g.ActiveBuffer().Lines)
			}
			m.ApplyAction("current")
			render()
			if m.acceptAll[0].Config.Icon != icons.MergeChecked || m.acceptAll[1].Config.Icon != icons.MergeUnchecked {
				t.Fatal("header checkboxes must match all the rows on their side, including combined selections")
			}
			m.ApplyAction("incoming")
			render()
			if m.acceptAll[0].Config.Icon != icons.MergeUnchecked {
				t.Fatal("clearing one row left the source header checked")
			}
			g.Undo()
			g.Undo()
			render()
			click(m.acceptAll[1].GetRect(), "Accept All Current Changes")
			current := []string{"pre!", "left", "middle", "post"}
			if !slices.Equal(g.ActiveBuffer().Lines, current) {
				t.Fatal("bulk current", g.ActiveBuffer().Lines)
			}
			version := g.ActiveBuffer().Version()
			click(m.acceptAll[1].GetRect(), "Accept All Current Changes")
			if version != g.ActiveBuffer().Version() {
				t.Fatal("accepting the same side added an edit")
			}
			g.Undo()
			if !slices.Equal(g.ActiveBuffer().Lines, incoming) {
				t.Fatal("undo did not restore incoming")
			}
			render()
			click(m.reset.GetRect(), "Reset all conflict choices")
			if m.Remaining() != 2 || !slices.Equal(g.ActiveBuffer().Lines, before) || m.CanReset() ||
				m.acceptAll[0].Config.Icon != icons.MergeUnchecked || m.acceptAll[1].Config.Icon != icons.MergeUnchecked {
				t.Fatal("reset changed surrounding edits or left choices", g.ActiveBuffer().Lines)
			}
			g.Undo()
			if m.Remaining() != 0 || !slices.Equal(g.ActiveBuffer().Lines, incoming) {
				t.Fatal("undo did not restore pre-reset choices")
			}
		})
	}
}

func TestBulkMergeProtectsManualEdits(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.preview.Cursor.Line, m.preview.Cursor.Col = 1, 4
	g.PasteText(" edit")
	m.flushProjection()
	before := slices.Clone(g.ActiveBuffer().Lines)
	var replace func()
	m.confirm = func(_ string, apply func()) { replace = apply }
	for _, action := range []string{"reset", "acceptAllIncoming"} {
		replace = nil
		m.ApplyAction(action)
		if replace == nil || !slices.Equal(g.ActiveBuffer().Lines, before) {
			t.Fatalf("%s did not wait for confirmation", action)
		}
		replace()
		g.Undo()
		if !slices.Equal(g.ActiveBuffer().Lines, before) || !m.session.blocks[0].custom {
			t.Fatalf("undo %s lost manual edits", action)
		}
	}
}

func TestBulkMergeAcceptsEmptyFile(t *testing.T) {
	raw := strings.Repeat("<<<<<<< HEAD\n=======\nincoming\n>>>>>>> topic\n", 2)
	g, m, _ := openTestMergeFiles(t, strings.TrimSuffix(raw, "\n"), "", "incoming\nincoming")
	m.ApplyAction("acceptAllCurrent")
	if m.Remaining() != 0 || !slices.Equal(g.ActiveBuffer().Lines, []string{""}) {
		t.Fatal("expected empty editable result", g.ActiveBuffer().Lines)
	}
	m.ApplyAction("reset")
	if strings.Join(g.ActiveBuffer().Lines, "\n") != strings.TrimSuffix(raw, "\n") {
		t.Fatal("reset lost adjacent empty conflicts")
	}
}

func TestMergeReviewedProgressInResultsHeader(t *testing.T) {
	g, m, _ := openTestMerge(t)
	check := func(width int, suffix string) {
		t.Helper()
		m.SetRect(Rect{W: width, H: 20})
		grid := makeGrid(width, 20)
		m.Render(NewRenderSurface(grid, m.GetRect()))
		r := m.preview.GetRect()
		var header strings.Builder
		for _, cell := range grid[r.Y-1][r.X : r.X+r.W] {
			header.WriteRune(cell.Ch)
		}
		progress := header.String()
		if r := m.finish.GetRect(); r.W != 0 {
			before, after, found := strings.Cut(progress, "Finish")
			if !found || strings.TrimSpace(after) != "" {
				t.Fatalf("Finish must end the Results header: %q", header.String())
			}
			progress = before
			if reset := m.reset.GetRect(); reset.W != 0 {
				var resetFound bool
				progress, _, resetFound = strings.Cut(progress, icons.Active(icons.Undo))
				cell := grid[reset.Y][reset.X]
				if !resetFound || reset.X+reset.W > r.X || (cell.Style != term.StyleButtonFilled && cell.BgStyle != term.StyleButtonFilled) {
					t.Fatalf("missing filled reset button before Finish: %q %+v", before, cell)
				}
			}
			cell := grid[r.Y][r.X]
			if cell.Style != term.StyleButtonFilled {
				t.Fatalf("enabled Finish style = %+v", cell)
			}
		}
		if !strings.HasPrefix(header.String(), " Results ") || !strings.HasSuffix(strings.TrimRight(progress, " "), " "+suffix) {
			t.Fatalf("unexpected Results header %q", header.String())
		}
	}
	check(90, "0/2 reviewed")
	m.Navigate(1)
	check(90, "0/2 reviewed")
	if got := g.mergePositionLabel(); got != "2/2" {
		t.Fatalf("after navigation, position = %s", got)
	}
	m.ApplyAction("incoming")
	if got := g.mergePositionLabel(); got != "2/2" {
		t.Fatalf("after resolving, position = %s", got)
	}
	g.SwitchMergeView(config.MergeThree)
	check(120, "1/2 reviewed")
	check(60, "1/2")
	m.Navigate(-1)
	m.ApplyAction("current")
	check(120, "2/2 reviewed")
	m.ApplyAction("current")
	check(120, "1/2 reviewed")
	g.Undo()
	check(120, "2/2 reviewed")
}

func TestNarrowMergeToolbarKeepsNavigation(t *testing.T) {
	g, _, _ := openTestMerge(t)
	g.SetRect(Rect{W: 14, H: 10})
	bar := MergeToolbar{
		Group:    func() *EditorGroupWidget { return g },
		Position: func() ToolbarCorner { return ToolbarTopRight },
	}
	bar.render(NewRenderSurface(makeGrid(14, 10), g.GetRect()), Rect{})
	var actions []string
	for _, btn := range bar.buttons {
		actions = append(actions, btn.action)
		if btn.hit.W == 0 {
			t.Fatalf("%s has no clickable cells", btn.action)
		}
	}
	if !slices.Equal(actions, []string{"previous", "next", "actions"}) {
		t.Fatalf("narrow toolbar actions = %v", actions)
	}
}

func TestMergeCheckboxPreservesScroll(t *testing.T) {
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		t.Run(layout, func(t *testing.T) {
			prefix := strings.Repeat(strings.Repeat("x", 90)+"\n", 8)
			g, m, _ := openTestMergeFiles(t, prefix+mergeFixture, prefix+"pre\nleft\nmiddle\npost", prefix+"pre\nright\nmiddle\nnew\npost")
			g.SwitchMergeView(layout)
			m.SetRect(Rect{W: 120, H: 24})
			surface := NewRenderSurface(makeGrid(120, 24), m.GetRect())
			top := [3]int{6, 7, 5}
			for k := range top {
				m.pane(k).Viewport.TopLine = top[k]
				m.pane(k).Viewport.LeftCol = 4
			}
			m.Render(surface)
			incoming := m.sources[0]
			x := incoming.GetRect().X
			y := incoming.GetRect().Y + m.anchor(0, 1) - top[0]
			click := func() {
				m.HandleEvent(tcell.NewEventMouse(x, y, tcell.Button1, 0))
				m.Render(surface)
				m.HandleEvent(tcell.NewEventMouse(x, y, tcell.ButtonNone, 0))
				m.Render(surface)
			}
			checkScroll := func() {
				t.Helper()
				for k, want := range top {
					v := m.pane(k).Viewport
					if v.TopLine != want || v.LeftCol != 4 {
						t.Fatalf("pane %d scrolled to (%d, %d), want (%d, 4)", k, v.TopLine, v.LeftCol, want)
					}
				}
			}
			click()
			if m.active != 1 || m.session.blocks[1].choice != mergeIncoming || m.preview.Buf.Lines[m.anchor(2, 1)] != "new" {
				t.Fatal("click did not apply the second conflict to Result")
			}
			checkScroll()
			m.preview.Viewport.TopLine = len(m.preview.Buf.Lines) - 1
			m.Render(surface)
			click()
			if m.session.blocks[1].choice != 0 {
				t.Fatal("second click at the same position did not clear the checkbox")
			}
			top[2] = len(m.preview.Buf.Lines) - 1
			checkScroll()
			m.Navigate(-1)
			for k := range top {
				if m.pane(k).Viewport.TopLine != m.anchor(k, 0)-2 {
					t.Fatalf("previous conflict did not scroll pane %d", k)
				}
			}
		})
	}
}

func TestMergeCheckboxAppearanceAndPointer(t *testing.T) {
	g, m, _ := openTestMerge(t)
	g.SetRect(Rect{X: 2, Y: 1, W: 100, H: 25})
	grid := makeGrid(104, 28)
	surface := NewRenderSurface(grid, g.GetRect())
	for _, layout := range []string{config.MergeTwo, config.MergeThree} {
		g.SwitchMergeView(layout)
		g.Render(surface)
		for side, p := range m.sources {
			x := p.GetRect().X
			y := p.GetRect().Y + m.anchor(side, 0) - p.Viewport.TopLine
			if got := grid[y][x].Style; got != term.StyleDefault {
				t.Fatalf("%s side %d checkbox style = %v, want editor foreground", layout, side, got)
			}
			for _, tc := range []struct {
				x, y int
				want string
			}{
				{x, y, term.PointerHand},
				{x, y - 1, term.PointerDefault},
				{x + p.GutterWidth(), y, term.PointerText},
			} {
				if got := g.PointerShapeAt(tc.x, tc.y); got != tc.want {
					t.Fatalf("%s side %d at (%d,%d): got %q, want %q", layout, side, tc.x, tc.y, got, tc.want)
				}
			}
		}
		m.ApplyAction("incoming")
	}
}

func TestMergeBlockChoicesUndoAndPartialSave(t *testing.T) {
	g, m, path := openTestMerge(t)
	if g.IsDirty() || m.Remaining() != 2 {
		t.Fatal("opening a merge changed the file")
	}
	m.ApplyAction("current")
	m.ApplyAction("incoming")
	if !slices.Equal(m.preview.Buf.Lines, []string{"pre", "right", "left", "middle", "post"}) {
		t.Fatal(m.preview.Buf.Lines)
	}
	m.ApplyAction("swap")
	if got := m.preview.Buf.Lines[1:3]; !slices.Equal(got, []string{"left", "right"}) {
		t.Fatal(got)
	}
	m.Navigate(1)
	m.ApplyAction("current")
	if !m.CanComplete() {
		t.Fatal("empty side still unresolved")
	}
	g.Undo()
	if m.Remaining() != 1 || !g.Save() {
		t.Fatal("undo did not restore second conflict")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "pre\nleft\nright\nmiddle\n<<<<<<< HEAD\n=======\nnew\n>>>>>>> topic\npost" {
		t.Fatalf("partial save: %q, %v", data, err)
	}
	g.Redo()
	if !m.CanComplete() {
		t.Fatal("redo failed")
	}
}

func TestSaveMergeResultKeepsPartialResolutionOnUndo(t *testing.T) {
	g, m, path := openTestMerge(t)
	g.SwitchMergeView(config.MergeText)
	if g.SaveMergeResult(g.ActiveBuffer().SaveLines) {
		t.Fatal("saved Text with unresolved markers")
	}
	g.SwitchMergeView(config.MergeThree)
	m.preview.Cursor.Line, m.preview.Cursor.Col = 1, 4
	g.PasteText(" edited ")
	before := slices.Clone(g.ActiveBuffer().Lines)
	if _, count, ready := g.MergeToolbarState(); !ready || count != 2 {
		t.Fatalf("Complete Merge availability = %t, remaining = %d", ready, count)
	}
	if !g.SaveMergeResult(g.ActiveBuffer().SaveLines) {
		t.Fatal("could not finish with pending blocks")
	}
	want := "pre\nleft edited \nmiddle\npost"
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want || strings.Join(g.ActiveBuffer().Lines, "\n") != want {
		t.Fatalf("buffer %q, disk %q, error %v", g.ActiveBuffer().Lines, data, err)
	}
	g.Undo()
	if !slices.Equal(g.ActiveBuffer().Lines, before) || m.Remaining() != 2 {
		t.Fatalf("undo lost the partial resolution: %q", g.ActiveBuffer().Lines)
	}
}

func TestMergeManualEditsShareFileHistory(t *testing.T) {
	g, m, path := openTestMerge(t)
	m.ApplyAction("incoming")
	m.preview.Cursor.Line, m.preview.Cursor.Col = 1, 5
	g.PasteText("!")
	m.flushProjection()
	if m.Remaining() != 2 || !g.Save() {
		t.Fatal("manual edit did not reopen block")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "<<<<<<< HEAD\nleft\n||||||| ttt:edited-result\nright!\n=======\nright\n>>>>>>> topic") {
		t.Fatalf("saved custom result: %q, %v", data, err)
	}
	warned := false
	m.confirm = func(string, func()) { warned = true }
	m.ApplyAction("current")
	if !warned || m.preview.Buf.Lines[1] != "right!" {
		t.Fatal("manual edit overwritten")
	}
	m.ApplyAction("manual")
	if m.Remaining() != 1 || g.Editor.Buf.Lines[1] != "right!" {
		t.Fatal("manual resolution lost")
	}
	g.Undo()
	g.Undo()
	m.project()
	if m.Remaining() != 1 || m.preview.Buf.Lines[1] != "right" {
		t.Fatal("undo failed", g.Editor.Buf.Lines)
	}
}

func TestMergeCrossBlockEditCanUndo(t *testing.T) {
	g, m, _ := openTestMerge(t)
	before := slices.Clone(g.Editor.Buf.Lines)
	m.preview.Buf.Splice(0, 4, "replacement")
	m.flushProjection()
	if !slices.Equal(m.preview.Buf.Lines, []string{"replacement"}) {
		t.Fatal("projection", m.preview.Buf.Lines)
	}
	g.Undo()
	m.project()
	if !slices.Equal(g.Editor.Buf.Lines, before) || !m.session.valid {
		t.Fatal("undo", g.Editor.Buf.Lines, m.session.blocks)
	}
}

func TestMergeDeletingDuplicateContextKeepsConflict(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.preview.Buf.SetLine(0, "left")
	m.flushProjection()
	m.preview.Buf.Splice(0, 1)
	m.flushProjection()
	if g.Editor.Buf.Lines[0] != "<<<<<<< HEAD" || m.session.blocks[0].custom || m.preview.Buf.Lines[0] != "left" {
		t.Fatal(g.Editor.Buf.Lines, m.session.blocks[0])
	}
}

func TestMergeEmptyResultTakesTyping(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, []byte("<<<<<<< HEAD\n=======\nincoming\n>>>>>>> topic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	if !g.OpenMerge(scm.ConflictInputs{Current: scm.FileContent{Exists: true}, Incoming: scm.FileContent{Exists: true, Content: "incoming"}}, config.MergeTwo, nil, nil) {
		t.Fatal("open")
	}
	defer g.EndMerge()
	m := g.MergeEditor()
	g.SwitchMergeView(config.MergeText)
	if !g.Editor.resolveConflict(0, 0) || m.session.blocks[0].choice != mergeCurrent {
		t.Fatal("empty Current was not accepted")
	}
	g.Undo()
	g.SwitchMergeView(config.MergeTwo)
	g.PasteText("custom")
	m.flushProjection()
	if !slices.Equal(g.Editor.Buf.Lines, []string{"<<<<<<< HEAD", "||||||| ttt:edited-result", "custom", "=======", "incoming", ">>>>>>> topic"}) {
		t.Fatal(g.Editor.Buf.Lines)
	}
}

func TestMergeReplaceAllKeepsBlockOwnership(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.Navigate(1)
	m.ApplyAction("incoming")
	before := slices.Clone(g.Editor.Buf.Lines)
	g.ReplaceAll("left|new", "replacement", SearchOptions{UseRegex: true})
	want := []string{"pre", "replacement", "middle", "replacement", "post"}
	if !slices.Equal(m.preview.Buf.Lines, want) {
		t.Fatal(m.preview.Buf.Lines)
	}
	for _, b := range m.session.blocks {
		c, ok := gitConflictAt(g.Editor.Buf.Lines, b.start, m.session.markerSize)
		if !ok || !b.custom || !slices.Equal(c.resultLines(g.Editor.Buf.Lines), []string{"replacement"}) {
			t.Fatal(b, g.Editor.Buf.Lines)
		}
	}
	g.Undo()
	if !slices.Equal(before, g.Editor.Buf.Lines) {
		t.Fatal(g.Editor.Buf.Lines)
	}
}

func TestMergeKeyboardFocusAndSearchCleanup(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.ApplyAction("focusNext")
	if m.focus != 0 {
		t.Fatal(m.focus)
	}
	g.SetSearch("right", SearchOptions{}, []FindMatch{{Line: 1, Len: 5}})
	m.HandleEvent(tcell.NewEventKey(tcell.KeyRune, " ", 0))
	if m.focus != 2 || m.session.blocks[0].choice != mergeIncoming || !g.SearchTargetChanged() {
		t.Fatal(m.focus)
	}
	g.SetSearch("left", SearchOptions{}, nil)
	if m.sources[0].SearchMatches != nil || m.sources[0].SearchQuery != "" {
		t.Fatal("stale highlight")
	}
	m.focus = 1
	g.ClearSearch()
	if m.preview.SearchQuery != "" {
		t.Fatal("stale result highlight")
	}
}

func TestMergeCompletionDetectsInsertedAlternateWidthConflict(t *testing.T) {
	g, m, _ := openTestMerge(t)
	m.ApplyAction("incoming")
	m.Navigate(1)
	m.ApplyAction("incoming")
	buf := g.Editor.Buf
	buf.Splice(len(buf.Lines), 0, "<<< HEAD", "example")
	g.SwitchMergeView(config.MergeText)
	if _, _, canComplete := g.MergeToolbarState(); !canComplete || !m.CanComplete() {
		t.Fatal("isolated literal blocked completion")
	}
	buf.Splice(len(buf.Lines), 0, "===", ">>> branch")
	if m.CanComplete() {
		t.Fatal("unresolved alternate width conflict can be staged")
	}
}

func TestInlineMergeChoiceSurvivesToolbarLayoutSwitch(t *testing.T) {
	g, m, _ := openTestMerge(t)
	if !g.SwitchMergeView(config.MergeText) || !g.Editor.resolveConflict(1, 1) || !g.SwitchMergeView(config.MergeThree) {
		t.Fatal("switching views or accepting failed")
	}
	if m.Remaining() != 1 || m.session.blocks[0].choice != mergeIncoming || m.preview.Buf.Lines[1] != "right" {
		t.Fatal(m.session.blocks, m.preview.Buf.Lines)
	}
	g.Undo()
	if m.Remaining() != 2 {
		t.Fatal("lost undo across layout switch")
	}
}

func TestMergeConflictStateTargetsWorkingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("working"), 0600); err != nil {
		t.Fatal(err)
	}
	g := NewEditorGroupWidget(nil, 4, true, "compact")
	g.OpenBufferReadOnly("Snapshot", path, []string{"historical"})
	snapshot := g.active
	if err := g.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	if g.activeTab().ReadOnly || g.ActiveBuffer().Lines[0] != "working" || g.tabs[snapshot].Buf.Lines[0] != "historical" {
		t.Fatal("opening the working file reused the snapshot")
	}
	check := g.BeginFileConflictCheck()
	check(7)
	if !g.HasTextMerge() || g.tabs[snapshot].conflictPath != "" {
		t.Fatal("conflict detection missed the working tab or marked its snapshot")
	}
	g.SetFileConflicted(path, false, 0)
	if g.HasTextMerge() {
		t.Fatal("clearing the working file left the merge toolbar visible")
	}
	g.SetFileConflicted(path, true, 7)
	g.FinishFileMerge(path, "")
	if g.HasTextMerge() || g.tabs[snapshot].conflictPath != "" {
		t.Fatal("staging did not clear the working tab's conflict")
	}
}

func TestMergeLayoutAvailabilityTracksMarkerEdits(t *testing.T) {
	g, _, path := openTestMerge(t)
	g.EndMerge()
	g.SetFileConflicted(path, true, 0)
	if g.CanSwitchMergeView() {
		t.Fatal("unverified conflict offered column layouts")
	}
	g.SetFileConflicted(path, true, 7)
	if !g.CanSwitchMergeView() {
		t.Fatal("valid conflict did not offer column layouts")
	}
	g.ActiveBuffer().SetLine(3, "missing separator")
	if g.CanSwitchMergeView() {
		t.Fatal("unparseable conflict offered column layouts")
	}
	g.ActiveBuffer().SetLine(3, "=======")
	if !g.CanSwitchMergeView() {
		t.Fatal("repairing markers did not restore column layouts")
	}
	g.SetFileConflicted(path, true, 9)
	if g.CanSwitchMergeView() {
		t.Fatal("mismatched Git marker width offered column layouts")
	}
}

func TestTextConflictDetectionOnlyAppliesLatestRead(t *testing.T) {
	g, _, path := openTestMerge(t)
	g.EndMerge()
	old := g.BeginFileConflictCheck()
	current := g.BeginFileConflictCheck()
	g.Editor.Buf.SetLines([]string{"resolved"})
	current(0)
	old(7)
	if g.HasTextMerge() {
		t.Fatal("older check reinstated a resolved conflict")
	}
	afterEdit := g.BeginFileConflictCheck()
	g.Editor.Buf.SetLine(0, "user edit")
	afterEdit(7)
	if !g.HasTextMerge() {
		t.Fatal("editing discarded the current check")
	}
	beforeStage := g.BeginFileConflictCheck()
	g.SetFileConflicted(path, false, 0)
	beforeStage(7)
	if g.HasTextMerge() {
		t.Fatal("late check reinstated a staged conflict")
	}
}

func TestMergeSourceAlignmentAndNavigation(t *testing.T) {
	context := strings.Repeat("middle\n", 75) + "end"
	raw := "before\n<<<<<<< HEAD\nc\n=======\ni1\ni2\ni3\n>>>>>>> topic\n" + context
	g, m, _ := openTestMergeFiles(t, raw, "before\nc\n"+context, "before\ni1\ni2\ni3\n"+context)
	for _, view := range []string{config.MergeTwo, config.MergeThree} {
		g.SwitchMergeView(view)
		m.SetRect(Rect{W: 100, H: 24})
		m.Render(NewRenderSurface(makeGrid(100, 24), m.GetRect()))
		for side, line := range []int{4, 2} {
			p := m.sources[side]
			row, _ := p.layout().rowOf(line, 0)
			if row != 4 || p.Buf.Lines[line] != "middle" {
				t.Fatalf("%s side %d: context at row %d", view, side, row)
			}
		}
		for _, focus := range []int{0, 1, 2} {
			m.focus = focus
			g.GoToLineCol(60, 3)
			p := m.pane(focus)
			if p.Cursor.Line != 59 || p.Cursor.Col != 2 || p.Viewport.TopLine < 40 {
				t.Fatalf("%s pane %d: goto missed visible cursor", view, focus)
			}
			l, r := m.sources[0], m.sources[1]
			if l.topRow(l.layout()) != r.topRow(r.layout()) {
				t.Fatal("source scroll drifted")
			}
			g.MoveToFileEdge(false, false)
			for i := range 3 {
				if m.pane(i).Viewport.TopLine != 0 {
					t.Fatal("Ctrl+Home left a pane behind", i)
				}
			}
		}
	}
}

func TestMergeLayoutKeepsActiveConflict(t *testing.T) {
	g, m, _ := openTestMerge(t)
	g.SwitchMergeView(config.MergeText)
	inputs := scm.ConflictInputs{Current: scm.FileContent{Exists: true, Content: "pre\nleft\nmiddle\npost"}, Incoming: scm.FileContent{Exists: true, Content: "pre\nright\nmiddle\nnew\npost"}}
	start := m.session.blocks[1].start
	g.EndMerge()
	g.GoToLine(start + 2)
	if !g.OpenMerge(inputs, config.MergeTwo, nil, nil) {
		t.Fatal("open")
	}
	for _, view := range []string{config.MergeThree, config.MergeText, config.MergeTwo} {
		g.SwitchMergeView(view)
		if g.mergePositionLabel() != "2/2" {
			t.Fatalf("%s: %s", view, g.mergePositionLabel())
		}
	}
}

func TestPartialMergeSaveReopensDraftWithOriginalSides(t *testing.T) {
	for _, base := range []string{"", "||||||| ancestor\nbase\nbase two\n"} {
		original := "<<<<<<< HEAD\nours\n" + base + "=======\ntheirs\n>>>>>>> topic"
		raw := "pre\n" + original + "\npost"
		g, m, path := openTestMergeFiles(t, raw, "pre\nours\npost", "pre\ntheirs\npost")
		m.ApplyAction("incoming")
		m.preview.Cursor.Line, m.preview.Cursor.Col = 1, 6
		g.PasteText(" draft")
		if !g.Save() {
			t.Fatal("save")
		}
		disk, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		group, reopened, _ := openTestMergeFiles(t, string(disk), "pre\nours\npost", "pre\ntheirs\npost")
		if !reopened.session.blocks[0].custom || reopened.preview.Buf.Lines[1] != "theirs draft" || strings.Join(reopened.session.blocks[0].original, "\n") != original {
			t.Fatal("reopen lost draft or original", reopened.preview.Buf.Lines, reopened.session.blocks[0])
		}
		reopened.confirm = func(_ string, f func()) { f() }
		reopened.ApplyAction("current")
		if reopened.preview.Buf.Lines[1] != "ours" {
			t.Fatal(reopened.preview.Buf.Lines)
		}
		group.Undo()
		group.SwitchMergeView(config.MergeText)
		group.EndMerge()
		if !group.Editor.resolveConflict(1, 0) || group.Editor.Buf.Lines[1] != "ours" {
			t.Fatal("text accepted draft as current")
		}
		group.Undo()
		if !group.Editor.resolveConflict(1, 1) || group.Editor.Buf.Lines[1] != "theirs" {
			t.Fatal("text lost incoming")
		}
	}
}

func TestSaveCleanupAroundMergeBlocks(t *testing.T) {
	raw := strings.ReplaceAll(mergeFixture, "pre\n", "pre  \n") + "  "
	g, m, _ := openTestMergeFiles(t, raw, "pre\nleft\nmiddle\npost", "pre\nright\nmiddle\nnew\npost")
	g.ActiveBuffer().TrimTrailingWhitespace = true
	if !g.Save() || !m.CanComplete() {
		t.Fatal("context cleanup invalidated conflict choices")
	}
	m.ApplyAction("incoming")
	if m.preview.Buf.Lines[1] != "right" || m.preview.Buf.Lines[0] != "pre" || m.preview.Buf.Lines[len(m.preview.Buf.Lines)-1] != "post" {
		t.Fatal(m.preview.Buf.Lines)
	}
}

func TestUnsupportedConflictHidesToolbarWithoutHidingMarkers(t *testing.T) {
	g, _, path := openTestMerge(t)
	g.EndMerge()
	if !g.HasTextMerge() {
		t.Fatal("unverified text markers should be detected")
	}
	g.BeginFileConflictCheck()(0)
	if view, _, _ := g.MergeToolbarState(); view != "" {
		t.Fatal("unsupported conflict offered merge controls")
	}
	if len(g.Editor.conflictBlocks()) != 2 {
		t.Fatal("unsupported conflict lost inline markers")
	}
	g.SetFileConflicted(path, true, 7)
	if !g.HasTextMerge() || !g.CanSwitchMergeView() {
		t.Fatal("supported conflict did not restore merge controls")
	}
	g.SetFileConflicted(path, true, 0)
	if g.HasTextMerge() {
		t.Fatal("unsupported gutter result restored merge controls")
	}
	g.SetFileConflicted(path, false, 0)
	if !g.HasTextMerge() {
		t.Fatal("clearing repository conflict state suppressed ordinary text detection")
	}
}
