package app

import (
	"os"
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/icons"
)

func breakpointSourceFixture() (*App, *buffer.Buffer, *debugBreakpoint) {
	b := &buffer.Buffer{Lines: []string{"one", "two", "three", "four", "five"}}
	point := &debugBreakpoint{savedLine: 4, runtimeLine: 4}
	a := &App{}
	a.debugger.points = map[string]debugPoints{"source": {4: {point}}}
	a.trackDebugSource("source", b)
	return a, b, point
}

func TestDebugReplacementBufferUsesNewSavedLineCount(t *testing.T) {
	a, _, _ := breakpointSourceFixture()
	b := &buffer.Buffer{Lines: make([]string, 10)}
	a.updateDebugSource("source", b)
	if got := a.debugSavedLine("source", 8); got != 8 {
		t.Fatalf("replacement buffer saved line = %d, want 8", got)
	}
}

func TestDebugExecutionMappingSurvivesSaveAndDiscard(t *testing.T) {
	a, b, p := breakpointSourceFixture()
	a.debugger.run = &debugRun{points: make(chan map[string][]int, 1)}
	a.debugger.edited = make(map[string]bool)
	a.debugger.file, a.debugger.line = "source", 4
	b.Splice(1, 0, "inserted", "inserted")
	a.updateDebugSource("source", b)
	a.saveDebugSource("source", b)
	if a.debugger.displayLine != 6 || p.savedLine != 6 || p.runtimeLine != 4 {
		t.Fatalf("after save: marker=%d point=%+v", a.debugger.displayLine, p)
	}
	b.Splice(0, 0, "unsaved")
	a.updateDebugSource("source", b)
	if a.debugger.displayLine != 7 || a.debugSavedLine("source", 7) != 6 {
		t.Fatal("new edits did not use the saved baseline")
	}
	a.rememberClosedDebugSource("source")
	if a.debugger.displayLine != 6 {
		t.Fatalf("discard lost saved runtime mapping: %d", a.debugger.displayLine)
	}
	a.debugger.line = 5
	a.updateDebugExecutionLine("source")
	if a.debugger.displayLine != 7 {
		t.Fatalf("new adapter stop lost runtime mapping: %d", a.debugger.displayLine)
	}
}

func TestDebugExternalReloadInvalidatesAndClampsBreakpoint(t *testing.T) {
	a, path := splitReviewApp(t)
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\nfive"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.EditorGroup.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	p := &debugBreakpoint{savedLine: 4, runtimeLine: 4}
	a.debugger.points = map[string]debugPoints{path: {4: {p}}}
	a.trackDebugSource(path, a.EditorGroup.ActiveBuffer())
	if err := os.WriteFile(path, []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	a.reloadFile(path)
	last := len(a.EditorGroup.ActiveBuffer().Lines)
	if a.debugger.points[path].at(last) != p || !p.confirm || p.runtimeLine != 0 || p.savedLine != last {
		t.Fatalf("external reload left stale breakpoint: %+v, positions=%v", p, a.debugger.points[path])
	}
}

func TestDebugExternalReloadDiscardsUnsavedExecutionDisplacement(t *testing.T) {
	a, path := splitReviewApp(t)
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour\nfive"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.EditorGroup.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	b := a.EditorGroup.ActiveBuffer()
	a.trackDebugSource(path, b)
	a.debugger.run = &debugRun{points: make(chan map[string][]int, 1)}
	t.Cleanup(func() { a.debugger.run = nil })
	a.debugger.edited = make(map[string]bool)
	a.debugger.file, a.debugger.line = path, 4
	b.Splice(1, 0, "inserted", "inserted")
	a.updateDebugSource(path, b)
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\nfour changed\nfive"), 0600); err != nil {
		t.Fatal(err)
	}
	a.reloadFile(path)
	if a.debugger.displayLine != 4 || a.debugRuntimeBufferLine(path, 4) != 4 {
		t.Fatalf("external reload retained discarded displacement: %d", a.debugger.displayLine)
	}
}

func TestDeletedBreakpointCollisionsSurviveDiscardAndSave(t *testing.T) {
	for _, removed := range []int{1, 3} {
		for _, save := range []bool{false, true} {
			a, b, _ := breakpointSourceFixture()
			a.debugger.points["source"] = make(debugPoints)
			for line := 2; line <= 5; line++ {
				a.debugger.points["source"][line] = []*debugBreakpoint{{savedLine: line, runtimeLine: line}}
			}
			b.Splice(1, removed)
			a.updateDebugSource("source", b)
			if got := savedDebugPoints(a.debugger.points["source"]); len(got) != 4 {
				t.Fatalf("deleting %d lines lost breakpoints: %+v", removed, got)
			}
			if save {
				a.saveDebugSource("source", b)
			} else {
				a.resetDebugSource("source", nil)
			}
			points := savedDebugPoints(a.debugger.points["source"])
			if len(points) != 4 {
				t.Fatalf("save=%v lost breakpoints: %+v", save, points)
			}
			if got := savedDebugPoints(a.restoreDebugPoints("source", points)); !reflect.DeepEqual(got, points) {
				t.Fatalf("restoring persisted collisions changed breakpoints: %+v", got)
			}
			pending := 0
			for i, p := range points {
				if !save && p.Line != i+2 {
					t.Fatalf("discard lost saved position: %+v", points)
				}
				if p.NeedsConfirmation {
					pending++
				}
			}
			if pending != removed {
				t.Fatalf("confirmation count=%d, want %d", pending, removed)
			}
		}
	}
}

func TestCollidingBreakpointsKeepDistinctSidebarRows(t *testing.T) {
	a, path := splitReviewApp(t)
	a.ensureDebugPanel()
	a.debugger.points = map[string]debugPoints{path: {2: {{savedLine: 2, confirm: true}, {savedLine: 3, runtimeLine: 3}}}}
	a.refreshDebugPanel()
	ids := make(map[string]bool)
	pending := 0
	for node := range a.debugger.panel.breakNodes {
		ids[node.ID] = true
		if node.IconName == icons.PendingBreakpoint {
			pending++
		}
	}
	if len(ids) != 2 || pending != 1 || !a.debugger.points[path].at(2).confirm {
		t.Fatalf("colliding sidebar rows: ids=%v pending=%d", ids, pending)
	}
}

func TestToggleCollidingBreakpointPreservesSiblings(t *testing.T) {
	for _, confirm := range []bool{true, false} {
		points := make(debugPoints)
		for line := 2; line <= 5; line++ {
			points[2] = append(points[2], &debugBreakpoint{savedLine: line, runtimeLine: line, confirm: confirm && line < 5})
		}
		points.toggle(2, 5, 0)
		want := []config.SavedBreakpoint{{Line: 3}, {Line: 4}, {Line: 5}}
		if confirm {
			want = []config.SavedBreakpoint{{Line: 2}, {Line: 3, NeedsConfirmation: true}, {Line: 4, NeedsConfirmation: true}, {Line: 5}}
			if points[2][0].runtimeLine != 0 {
				t.Fatal("confirmed marker retained its old runtime binding")
			}
		}
		if got := savedDebugPoints(points); !reflect.DeepEqual(got, want) {
			t.Fatalf("confirm=%v persisted %+v, want %+v", confirm, got, want)
		}
	}
}

func TestBreakpointUnsavedShiftDoesNotPersist(t *testing.T) {
	for _, action := range []string{"close", "reload", "save"} {
		t.Run(action, func(t *testing.T) {
			a, b, p := breakpointSourceFixture()
			b.Splice(1, 0, "inserted", "inserted")
			a.updateDebugSource("source", b)
			if a.debugger.points["source"].at(6) != p || p.confirm {
				t.Fatal("breakpoint did not follow insertion")
			}
			if got := savedDebugPoints(a.debugger.points["source"]); !reflect.DeepEqual(got, []config.SavedBreakpoint{{Line: 4}}) {
				t.Fatalf("persisted unsaved position: %v", got)
			}
			want := 4
			switch action {
			case "close":
				a.rememberClosedDebugSource("source")
			case "reload":
				b.SetLines([]string{"one", "two", "three", "four", "five"})
				a.resetDebugSource("source", b)
			case "save":
				a.saveDebugSource("source", b)
				want = 6
			}
			if a.debugger.points["source"].at(want) != p || p.savedLine != want || p.confirm {
				t.Fatalf("%s breakpoint = %+v, points %v", action, p, a.debugger.points["source"])
			}
			if p.runtimeLine != 4 {
				t.Fatal("changed runtime breakpoint")
			}
		})
	}
}

func TestExecutionMarkerFollowsUnsavedEditsAndNewStops(t *testing.T) {
	a, b, _ := breakpointSourceFixture()
	clear(a.debugger.points)
	a.debugger.file, a.debugger.line = "source", 4
	a.updateDebugExecutionLine("source")
	b.Splice(1, 0, "inserted", "inserted")
	a.updateDebugSource("source", b)
	if a.debugger.displayLine != 6 || a.debugger.line != 4 {
		t.Fatalf("marker=%d adapter=%d", a.debugger.displayLine, a.debugger.line)
	}
	a.debugger.line = 5
	a.updateDebugExecutionLine("source")
	if a.debugger.displayLine != 7 {
		t.Fatalf("new stop marker = %d", a.debugger.displayLine)
	}
	b.Splice(5, 2)
	a.updateDebugSource("source", b)
	if a.debugger.displayLine != 5 {
		t.Fatalf("deleted stop marker = %d", a.debugger.displayLine)
	}
	a.resetDebugSource("source", nil)
	if a.debugger.displayLine != 5 {
		t.Fatal("reset retained edit mapping")
	}
}

func TestBreakpointOnInsertedLineNeedsConfirmationWhenUndone(t *testing.T) {
	a, b, _ := breakpointSourceFixture()
	b.Splice(1, 0, "inserted")
	a.updateDebugSource("source", b)
	p := &debugBreakpoint{savedLine: a.debugSavedLine("source", 2), runtimeLine: 2}
	a.debugger.points["source"][2] = []*debugBreakpoint{p}
	b.Splice(1, 1)
	a.updateDebugSource("source", b)
	if a.debugger.points["source"].at(2) != p || !p.confirm || p.runtimeLine != 0 {
		t.Fatalf("removed inserted breakpoint = %+v", p)
	}
	if got := a.debugBufferLine("source", 4); got != 4 {
		t.Fatalf("undo left mapping at %d", got)
	}
}

func TestBreakpointDeleteRequiresConfirmationAfterDiscard(t *testing.T) {
	a, b, p := breakpointSourceFixture()
	b.Splice(3, 1)
	a.updateDebugSource("source", b)
	if !p.confirm || p.runtimeLine != 0 {
		t.Fatalf("deleted breakpoint = %+v", p)
	}
	a.rememberClosedDebugSource("source")
	if a.debugger.points["source"].at(4) != p || !p.confirm {
		t.Fatal("discard lost confirmation state")
	}
}

func TestBreakpointPureShiftDoesNotResendRuntimePoints(t *testing.T) {
	a, b, p := breakpointSourceFixture()
	a.debugger.run = &debugRun{points: make(chan map[string][]int, 1)}
	a.debugger.edited = make(map[string]bool)
	b.Splice(0, 0, "inserted")
	a.updateDebugSource("source", b)
	if p.runtimeLine != 4 || !a.debugger.edited["source"] {
		t.Fatalf("runtime position changed: %+v", p)
	}
	select {
	case points := <-a.debugger.run.points:
		t.Fatalf("resent shifted breakpoints: %v", points)
	default:
	}
}
