package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestFindNavigationKeepsCounterAndCursorTogether(t *testing.T) {
	for _, command := range []string{"search.find", "search.replace"} {
		t.Run(command, func(t *testing.T) {
			h := newTestHarness(t, 90, 20)
			defer h.stop()
			h.exec("file.new")
			pasteText(h, pasteKeys("foo Bar foo\nfoobar FOO\nhello\nline4 foo\n"))
			h.exec(command)
			for _, r := range "foo" {
				h.pressRune(r)
			}

			check := func(current, line, col int, counter string) {
				t.Helper()
				h.assertContains(counter)
				editor := h.app.EditorGroup.Editor
				if editor.SearchActive != current || editor.Cursor.Line != line || editor.Cursor.Col != col {
					t.Fatalf("active=%d cursor=%d:%d, want active=%d cursor=%d:%d", editor.SearchActive, editor.Cursor.Line, editor.Cursor.Col, current, line, col)
				}
			}
			check(0, 0, 0, "1/5")
			h.pressKey(tcell.KeyF3, tcell.ModNone)
			check(1, 0, 8, "2/5")
			h.pressKey(tcell.KeyF3, tcell.ModNone)
			check(2, 1, 0, "3/5")
			h.pressKey(tcell.KeyF3, tcell.ModShift)
			check(1, 0, 8, "2/5")
			h.pressKey(tcell.KeyEnter, tcell.ModNone)
			check(2, 1, 0, "3/5")
			h.pressKey(tcell.KeyUp, tcell.ModNone)
			check(1, 0, 8, "2/5")
			h.pressKey(tcell.KeyF3, tcell.ModShift)
			check(0, 0, 0, "1/5")
			h.pressKey(tcell.KeyF3, tcell.ModShift)
			check(4, 3, 6, "5/5")
			h.pressKey(tcell.KeyF3, tcell.ModNone)
			check(0, 0, 0, "1/5")

			if command == "search.replace" {
				h.pressKey(tcell.KeyTab, tcell.ModNone)
				h.pressKey(tcell.KeyF3, tcell.ModNone)
				check(1, 0, 8, "2/5")
				h.pressKey(tcell.KeyF3, tcell.ModShift)
				check(0, 0, 0, "1/5")
			}

			r := h.app.EditorGroup.Editor.GetRect()
			h.click(r.X+5, r.Y+2)
			h.pressKey(tcell.KeyF3, tcell.ModNone)
			check(1, 0, 8, "2/5")
			h.exec("search.findPrev")
			check(0, 0, 0, "1/5")
			if command == "search.find" {
				h.pressKey(tcell.KeyEscape, tcell.ModNone)
				h.pressKey(tcell.KeyF3, tcell.ModNone)
				editor := h.app.EditorGroup.Editor
				if h.app.Root.HasOverlay() || editor.SearchActive != 1 || editor.Cursor.Line != 0 || editor.Cursor.Col != 8 {
					t.Fatalf("find after closing bar: overlay=%v active=%d cursor=%d:%d", h.app.Root.HasOverlay(), editor.SearchActive, editor.Cursor.Line, editor.Cursor.Col)
				}
			}
		})
	}
}

func TestFindNextClearsRetainedSelection(t *testing.T) {
	h := newTestHarness(t, 90, 20)
	defer h.stop()
	h.exec("file.new")
	pasteText(h, pasteKeys("foo Bar foo"))
	editor := h.app.EditorGroup.Editor
	editor.Selection.Start(0, 0)
	editor.Cursor.Line, editor.Cursor.Col = 0, 3
	editor.Selection.Active = true

	h.exec("search.find")
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	h.pressKey(tcell.KeyF3, tcell.ModNone)

	if editor.Selection.Active {
		t.Fatalf("find next kept the old selection at cursor %d:%d", editor.Cursor.Line, editor.Cursor.Col)
	}
}

func TestGlobalSearchNavigationClearsSelection(t *testing.T) {
	h := newTestHarness(t, 90, 20)
	defer h.stop()
	path := filepath.Join(t.TempDir(), "target.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta gamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.app.EditorGroup.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	editor := h.app.EditorGroup.Editor
	editor.Selection.Start(0, 0)
	editor.Cursor.Line, editor.Cursor.Col = 0, 5
	editor.Selection.Active = true

	h.app.NavigateToSearchMatch(path, 2, 5)

	if editor.Selection.Active {
		t.Fatalf("search navigation kept the old selection at cursor %d:%d", editor.Cursor.Line, editor.Cursor.Col)
	}
}

func TestFindNavigationWithZeroOrOneMatch(t *testing.T) {
	for _, command := range []string{"search.find", "search.replace"} {
		for _, query := range []string{"", "missing", "foo"} {
			t.Run(command+"/"+query, func(t *testing.T) {
				h := newTestHarness(t, 90, 20)
				defer h.stop()
				h.exec("file.new")
				pasteText(h, pasteKeys("foo"))
				h.exec(command)
				for _, r := range query {
					h.pressRune(r)
				}
				cursor := *h.app.EditorGroup.Editor.Cursor
				for _, mod := range []tcell.ModMask{tcell.ModNone, tcell.ModShift} {
					h.pressKey(tcell.KeyF3, mod)
					if query == "foo" {
						h.assertContains("1/1")
					} else if query != "" {
						h.assertContains("0/0")
					} else {
						h.assertNotContains("0/0")
					}
					if got := *h.app.EditorGroup.Editor.Cursor; got != cursor {
						t.Fatalf("cursor = %+v, want %+v", got, cursor)
					}
				}
			})
		}
	}
}

func TestFindAndReplaceBeyondTenThousandMatches(t *testing.T) {
	h := newTestHarness(t, 100, 25)
	defer h.stop()
	h.exec("file.new")
	text := strings.Repeat("d\n", 10000) + "debug"
	pasteText(h, pasteKeys(text))
	h.exec("search.find")
	h.pressRune('d')
	h.assertContains("1/10001")
	h.pressKey(tcell.KeyUp, tcell.ModNone)
	h.assertContains("10001/10001")
	if line := h.app.EditorGroup.Editor.Cursor.Line; line != 10000 {
		t.Fatalf("last match landed on line %d", line)
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	h.pressKey(tcell.KeyF3, tcell.ModNone)
	editor := h.app.EditorGroup.Editor
	if editor.Cursor.Line != 0 || len(editor.SearchMatches) != 10001 {
		t.Fatalf("F3 restored %d matches at line %d", len(editor.SearchMatches), editor.Cursor.Line)
	}
	h.exec("search.find")
	for _, r := range "debug" {
		h.pressRune(r)
	}
	h.assertContains("1/1")
	if editor.Cursor.Line != 10000 {
		t.Fatalf("refined query landed on line %d", editor.Cursor.Line)
	}

	h.exec("search.replace")
	bar := h.app.Root.TopOverlayWidget().(*ui.ReplaceBarWidget)
	bar.SearchInput.SetText("d")
	bar.ReplaceInput.SetText("x")
	h.redraw()
	h.assertContains("1/10001")
	hit := bar.ReplaceInput.ActionHits[1]
	h.click(hit.X, hit.Y)
	if got := editorText(h); got != strings.ReplaceAll(text, "d", "x") {
		t.Fatal("Replace All missed a match")
	}
}
