package app

import (
	"os"
	"reflect"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/buffer"
)

func breakpointSourceFixture() (*App, *buffer.Buffer, *debugBreakpoint) {
	b := &buffer.Buffer{Lines: []string{"one", "two", "three", "four", "five"}}
	point := &debugBreakpoint{savedLine: 4, runtimeLine: 4}
	a := &App{}
	a.debugger.points = map[string]map[int]*debugBreakpoint{"source": {4: point}}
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
	a.debugger.points = map[string]map[int]*debugBreakpoint{path: {4: p}}
	a.trackDebugSource(path, a.EditorGroup.ActiveBuffer())
	if err := os.WriteFile(path, []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	a.reloadFile(path)
	last := len(a.EditorGroup.ActiveBuffer().Lines)
	if a.debugger.points[path][last] != p || !p.confirm || p.runtimeLine != 0 || p.savedLine != last {
		t.Fatalf("external reload left stale breakpoint: %+v, positions=%v", p, a.debugger.points[path])
	}
}

func TestBreakpointUnsavedShiftDoesNotPersist(t *testing.T) {
	for _, action := range []string{"close", "reload", "save"} {
		t.Run(action, func(t *testing.T) {
			a, b, p := breakpointSourceFixture()
			b.Splice(1, 0, "inserted", "inserted")
			a.updateDebugSource("source", b)
			if a.debugger.points["source"][6] != p || p.confirm {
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
			if a.debugger.points["source"][want] != p || p.savedLine != want || p.confirm {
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
	a.debugger.points["source"][2] = p
	b.Splice(1, 1)
	a.updateDebugSource("source", b)
	if a.debugger.points["source"][2] != p || !p.confirm || p.runtimeLine != 0 {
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
	if a.debugger.points["source"][4] != p || !p.confirm {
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
