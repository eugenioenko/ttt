package widgets

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/icons"
)

func requested() bool {
	_, ok := TakeAnimationRequest()
	return ok
}

func withAnimationClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Unix(0, 0)
	restore := SetAnimationClock(func() time.Time { return now })
	prevEnabled := AnimationsEnabled()
	SetAnimationsEnabled(true)
	TakeAnimationRequest()
	t.Cleanup(func() {
		restore()
		SetAnimationsEnabled(prevEnabled)
		TakeAnimationRequest()
	})
	return &now
}

func TestSpinnerAdvancesWithClockAndRequestsFrames(t *testing.T) {
	now := withAnimationClock(t)
	frames := icons.SpinnerFrames()

	if got := SpinnerRune(); got != frames[0] {
		t.Fatalf("first frame = %q, want %q", got, frames[0])
	}
	if !requested() {
		t.Fatal("drawing a spinner should request another frame")
	}
	if requested() {
		t.Fatal("the request should clear once taken")
	}

	*now = now.Add(AnimationFrameInterval)
	if got := SpinnerRune(); got != frames[1] {
		t.Fatalf("after one interval frame = %q, want %q", got, frames[1])
	}
	*now = now.Add(time.Duration(len(frames)-1) * AnimationFrameInterval)
	if got := SpinnerRune(); got != frames[0] {
		t.Fatalf("spinner should wrap, got %q", got)
	}
}

func TestDisabledAnimationsDrawStaticFrameWithoutRequests(t *testing.T) {
	now := withAnimationClock(t)
	SetAnimationsEnabled(false)
	frames := icons.SpinnerFrames()

	*now = now.Add(3 * AnimationFrameInterval)
	if got := SpinnerRune(); got != frames[0] {
		t.Fatalf("disabled spinner = %q, want static %q", got, frames[0])
	}
	if requested() {
		t.Fatal("a static spinner must not wake the event loop")
	}
}

func TestIdleTreeDoesNotRequestFrames(t *testing.T) {
	withAnimationClock(t)
	tree := NewTreeWidget(TreeConfig{EmptyText: "No items"})
	renderWidget(tree, 0, 0, 20, 3)
	if requested() {
		t.Fatal("a tree without a loading state must not animate")
	}

	tree.Config.EmptyLoading = true
	row := []rune(surfaceRowText(renderWidget(tree, 0, 0, 20, 3), 0))
	if !requested() {
		t.Fatal("a loading tree should request frames")
	}
	if want := icons.SpinnerFrames()[0]; row[1] != want || string(row[3:11]) != "No items" {
		t.Fatalf("loading row = %q, want spinner %q before the text", string(row), want)
	}
}

func TestTransitionEasesToTargetThenSettles(t *testing.T) {
	now := withAnimationClock(t)
	SetTransitionsEnabled(true)
	t.Cleanup(func() { SetTransitionsEnabled(false) })

	var tr Transition
	tr.Start(0, 30, 150*time.Millisecond)
	if after, ok := TakeAnimationRequest(); !ok || after != TransitionFrameInterval {
		t.Fatalf("start request = %v %v, want a transition frame", after, ok)
	}
	if v, ok := tr.Value(); !ok || v != 0 {
		t.Fatalf("value at start = %d %v", v, ok)
	}
	*now = now.Add(75 * time.Millisecond)
	mid, ok := tr.Value()
	if !ok || mid <= 15 || mid >= 30 {
		t.Fatalf("eased midpoint = %d %v, want past halfway and short of the target", mid, ok)
	}
	TakeAnimationRequest()
	*now = now.Add(75 * time.Millisecond)
	if _, ok := tr.Value(); ok {
		t.Fatal("a finished transition should settle")
	}
	if requested() {
		t.Fatal("a settled transition must not request frames")
	}
}

func TestTransitionDoesNotStartWhenOff(t *testing.T) {
	withAnimationClock(t)
	var tr Transition
	tr.Start(0, 30, time.Second)
	if _, ok := tr.Value(); ok || requested() {
		t.Fatal("transitions are off by default, for simulated screens and tests")
	}

	SetTransitionsEnabled(true)
	t.Cleanup(func() { SetTransitionsEnabled(false) })
	SetAnimationsEnabled(false)
	tr.Start(0, 30, time.Second)
	if _, ok := tr.Value(); ok || requested() {
		t.Fatal("appearance.animations=false must skip transitions")
	}
}

func TestHiddenSpinnersDoNotRequestFrames(t *testing.T) {
	withAnimationClock(t)
	tree := NewTreeWidget(TreeConfig{EmptyText: "Loading", EmptyLoading: true})
	renderWidget(tree, 0, 0, 1, 3)
	if requested() {
		t.Fatal("a one-column tree cannot show its spinner at column 1")
	}

	tbl := NewTableWidget(TableConfig{Columns: []TableColumn{{Label: "Name"}}, Loading: true})
	renderWidget(tbl, 0, 0, 30, 2)
	if requested() {
		t.Fatal("a table with no data rows cannot show its loading spinner")
	}
	renderWidget(tbl, 0, 0, 30, 8)
	if !requested() {
		t.Fatal("a table with room for its loading row should animate")
	}
}
