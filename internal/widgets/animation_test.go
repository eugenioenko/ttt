package widgets

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/icons"
)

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
	if !TakeAnimationRequest() {
		t.Fatal("drawing a spinner should request another frame")
	}
	if TakeAnimationRequest() {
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
	if TakeAnimationRequest() {
		t.Fatal("a static spinner must not wake the event loop")
	}
}

func TestIdleTreeDoesNotRequestFrames(t *testing.T) {
	withAnimationClock(t)
	tree := NewTreeWidget(TreeConfig{EmptyText: "No items"})
	renderWidget(tree, 0, 0, 20, 3)
	if TakeAnimationRequest() {
		t.Fatal("a tree without a loading state must not animate")
	}

	tree.Config.EmptyLoading = true
	row := []rune(surfaceRowText(renderWidget(tree, 0, 0, 20, 3), 0))
	if !TakeAnimationRequest() {
		t.Fatal("a loading tree should request frames")
	}
	if want := icons.SpinnerFrames()[0]; row[1] != want || string(row[3:11]) != "No items" {
		t.Fatalf("loading row = %q, want spinner %q before the text", string(row), want)
	}
}

func TestHiddenSpinnersDoNotRequestFrames(t *testing.T) {
	withAnimationClock(t)
	tree := NewTreeWidget(TreeConfig{EmptyText: "Loading", EmptyLoading: true})
	renderWidget(tree, 0, 0, 1, 3)
	if TakeAnimationRequest() {
		t.Fatal("a one-column tree cannot show its spinner at column 1")
	}

	tbl := NewTableWidget(TableConfig{Columns: []TableColumn{{Label: "Name"}}, Loading: true})
	renderWidget(tbl, 0, 0, 30, 2)
	if TakeAnimationRequest() {
		t.Fatal("a table with no data rows cannot show its loading spinner")
	}
	renderWidget(tbl, 0, 0, 30, 8)
	if !TakeAnimationRequest() {
		t.Fatal("a table with room for its loading row should animate")
	}
}
