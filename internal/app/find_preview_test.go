package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestFindPreviewStreamsAndCancels(t *testing.T) {
	for _, command := range []string{"search.find", "search.replace"} {
		t.Run(command, func(t *testing.T) {
			h := newSearchRefreshHarness(t)
			a := h.app
			editor := a.EditorGroup.Editor
			editor.Buf.SetText(strings.Repeat("debug\n", 4200))
			var work, delivery []func()
			a.tasks.post = func(fn func()) error { delivery = append(delivery, fn); return nil }
			clock := gitGutterTestClock{now: time.Unix(0, 0)}
			a.findPreview.scan = NewTask[ui.FindResults](a, asynctask.TaskOptions{Run: func(fn func()) { work = append(work, fn) }})
			a.findPreview.indicator = NewTask[struct{}](a, asynctask.TaskOptions{
				Delay: findCancelDelay, Clock: &clock, Run: func(fn func()) { fn() },
			})
			next := func(queue *[]func()) {
				t.Helper()
				if len(*queue) == 0 {
					t.Fatal("expected a queued task")
				}
				fn := (*queue)[0]
				*queue = (*queue)[1:]
				fn()
			}
			h.exec(command)
			surface := a.Root.TopOverlayWidget()
			var input *widgets.InputWidget
			var bar *ui.FindBarSearch
			switch w := surface.(type) {
			case *ui.FindBarWidget:
				input, bar = w.Input, &w.FindBarSearch
			case *ui.ReplaceBarWidget:
				input, bar = w.SearchInput, &w.FindBarSearch
			}
			render := func() { a.Root.Render(a.Renderer.NextFrame(80, 24)) }
			input.SetText("d")
			next(&work)
			next(&delivery)
			if len(bar.Matches) == 0 || len(bar.Matches) == 4200 {
				t.Fatalf("first batch = %d", len(bar.Matches))
			}
			bar.NavigateMatch(1)
			before := len(bar.Matches)
			next(&work)
			next(&delivery)
			if len(bar.Matches) <= before || editor.Cursor.Line != 1 || editor.SearchActive != 1 {
				t.Fatalf("second batch = %d, cursor = %d, active = %d", len(bar.Matches), editor.Cursor.Line, editor.SearchActive)
			}
			clock.advance(findCancelDelay - time.Millisecond)
			render()
			if input.Actions[0].Label != "Aa" {
				t.Fatal("stop appeared early")
			}
			clock.advance(time.Millisecond)
			next(&delivery)
			render()
			if len(input.ActionHits) != 3 || input.Actions[0].Label != string(icons.Rune(icons.DebugStop)) || input.Actions[1].Label != "Aa" {
				t.Fatalf("slow search actions = %+v", input.Actions)
			}
			count := len(bar.Matches)
			next(&work)
			hit := input.ActionHits[0]
			a.Root.HandleEvent(tcell.NewEventMouse(hit.X, hit.Y, tcell.Button1, tcell.ModNone))
			a.Root.HandleEvent(tcell.NewEventMouse(hit.X, hit.Y, tcell.ButtonNone, tcell.ModNone))
			next(&delivery)
			render()
			if a.findPreview.current != nil || len(bar.Matches) != count || input.Text() != "d" || input.Actions[0].Label != "Aa" {
				t.Fatal("cancel did not retain the published results")
			}
			bar.NavigateMatch(1)
			if editor.Cursor.Line != 2 {
				t.Fatal("cancelled matches lost navigation")
			}
			input.SetText("de")
			next(&work)
			input.SetText("missing")
			next(&delivery)
			if len(editor.SearchMatches) != 0 || editor.SearchQuery != "missing" {
				t.Fatal("superseded query delivered matches")
			}
			next(&work)
			h.pressKey(tcell.KeyEscape, tcell.ModNone)
			next(&delivery)
			if a.findPreview.current != nil || editor.SearchQuery != "" || a.findBar() != nil {
				t.Fatal("dismissed search delivered results")
			}
		})
	}
}

func TestFindPreviewRejectsBatchFromBeforeEdit(t *testing.T) {
	h := newSearchRefreshHarness(t)
	a := h.app
	var work, deliver func()
	a.tasks.post = func(fn func()) error { deliver = fn; return nil }
	a.findPreview.scan = NewTask[ui.FindResults](a, asynctask.TaskOptions{Run: func(fn func()) { work = fn }})
	h.exec("search.find")
	bar := a.Root.TopOverlayWidget().(*ui.FindBarWidget)
	bar.Input.SetText("foo")
	a.EditorGroup.Editor.ExecCommand(&undo.DeleteSelectionCommand{StartLine: 0, EndLine: 1})
	work()
	deliver()
	if len(bar.Matches) != 0 {
		t.Fatalf("published matches from old buffer version: %+v", bar.Matches)
	}
	bar.Refresh()
	work()
	deliver()
	if len(bar.Matches) != 1 || bar.Matches[0].Line != 0 {
		t.Fatalf("refreshed matches = %+v", bar.Matches)
	}
}

func TestFindNavigationWaitsForStreamingMatches(t *testing.T) {
	for _, closed := range []bool{false, true} {
		for _, direction := range []int{1, -1} {
			t.Run(fmt.Sprintf("closed=%v/direction=%d", closed, direction), func(t *testing.T) {
				h := newSearchRefreshHarness(t)
				a := h.app
				defer a.CloseTasks()
				lines := make([]string, 2000)
				for _, line := range []int{0, 600, 1500, 1800} {
					lines[line] = "match"
				}
				editor := a.EditorGroup.Editor
				editor.Buf.SetText(strings.Join(lines, "\n"))
				var work, delivery []func()
				a.tasks.post = func(fn func()) error { delivery = append(delivery, fn); return nil }
				clock := gitGutterTestClock{now: time.Unix(0, 0)}
				a.findPreview.scan = NewTask[ui.FindResults](a, asynctask.TaskOptions{Run: func(fn func()) { work = append(work, fn) }})
				a.findPreview.indicator = NewTask[struct{}](a, asynctask.TaskOptions{Delay: findCancelDelay, Clock: &clock, Run: func(fn func()) { fn() }})
				batch := func() {
					t.Helper()
					if len(work) != 1 {
						t.Fatalf("queued scans = %d, want 1", len(work))
					}
					fn := work[0]
					work = work[1:]
					fn()
					if len(delivery) != 1 {
						t.Fatalf("queued deliveries = %d, want 1", len(delivery))
					}
					fn = delivery[0]
					delivery = delivery[1:]
					fn()
				}
				h.exec("search.find")
				bar := a.Root.TopOverlayWidget().(*ui.FindBarWidget)
				bar.Input.SetText("match")
				batch()
				if closed {
					for len(work) > 0 {
						batch()
					}
					h.pressKey(tcell.KeyEscape, tcell.ModNone)
					editor.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
				}
				command := "search.findNext"
				presses, want := 3, 1800
				if direction < 0 {
					command = "search.findPrev"
					presses, want = 2, 1500
				}
				for i := 0; i < presses; i++ {
					h.exec(command)
				}
				if editor.Cursor.Line != 0 {
					t.Fatalf("wrapped before results arrived: %d", editor.Cursor.Line)
				}
				if len(work) != 1 {
					t.Fatalf("navigation restarted scan: %d jobs", len(work))
				}
				batch()
				if !closed && direction > 0 && editor.Cursor.Line != 600 {
					t.Fatalf("did not use new partial result: %d", editor.Cursor.Line)
				}
				for len(work) > 0 {
					batch()
				}
				if editor.Cursor.Line != want {
					t.Fatalf("cursor = %d, want %d", editor.Cursor.Line, want)
				}
			})
		}
	}
}

func TestClosedFindRescanCanWrapAfterGroupSwitch(t *testing.T) {
	h := newSearchRefreshHarness(t)
	a := h.app
	original := a.EditorGroup
	editor := original.Editor
	editor.Buf.SetText(strings.Repeat("foo\n", 2000))
	matches, _ := ui.FindInLines(editor.Buf.Lines, "foo", ui.SearchOptions{})
	original.SetFindSearch("foo", matches, ui.SearchOptions{})
	original.SetSearchActive(0)
	a.wireFindPreview(&ui.FindBarSearch{})
	editor.ExecCommand(&undo.InsertStringCommand{Line: 0, Col: 0, Text: "X"})
	var work, deliver func()
	a.tasks.post = func(fn func()) error { deliver = fn; return nil }
	a.findPreview.scan = NewTask[ui.FindResults](a, asynctask.TaskOptions{Run: func(fn func()) { work = fn }})
	original.FindNext()
	work()
	deliver()
	if len(editor.SearchMatches) != 256 {
		t.Fatalf("published matches = %d", len(editor.SearchMatches))
	}
	for range 256 {
		original.FindNext()
	}
	a.SplitEditor()
	if a.EditorGroup == original {
		t.Fatal("did not switch groups")
	}
	a.activateEditorGroup(original)
	original.FindNext()
	if editor.SearchActive != 0 || editor.Cursor.Line != 0 {
		t.Fatalf("retired scan did not wrap: active=%d line=%d", editor.SearchActive, editor.Cursor.Line)
	}
}
