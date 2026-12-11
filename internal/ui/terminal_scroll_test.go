package ui

import (
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/terminal"
	"github.com/gdamore/tcell/v3"
)

// Guards against dragging to the bottom resolving against a stale TotalItems
// snapshot instead of going live against the streaming PTY.
func TestScrollbarDragToBottomGoesLiveDespiteStaleTotalItems(t *testing.T) {
	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	for i := 0; i < 10; i++ {
		term.WriteString("line\n")
	}
	deadline := time.Now().Add(2 * time.Second)
	for term.ScrollbackLen() <= 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if term.ScrollbackLen() <= 3 {
		t.Fatalf("setup: expected live ScrollbackLen() > 3, got %d", term.ScrollbackLen())
	}

	tw := NewTerminalWidget(term, nil)
	tw.SetRect(Rect{X: 0, Y: 0, W: 20, H: 5})

	// Stale snapshot: only 3 lines of scrollback existed at last Render().
	tw.scrollbar.X = 19
	tw.scrollbar.Y = 0
	tw.scrollbar.Height = 5
	tw.scrollbar.TotalItems = 8 // sbLen(3) + rows(5)
	tw.scrollbar.TopItem = 0
	tw.scrollOffset = 3

	ev := tcell.NewEventMouse(19, 4, tcell.Button1, tcell.ModNone)
	tw.HandleEvent(ev)

	if tw.scrollOffset != 0 {
		t.Errorf("scrollOffset = %d, want 0 after dragging to the scrollbar's bottom", tw.scrollOffset)
	}
}

// A drag release reports the offset stored by the last frame. Reapplying it
// against a newer ScrollbackLen would jump the view on mouse-up.
func TestScrollbarReleaseKeepsScrollOffset(t *testing.T) {
	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	for i := 0; i < 10; i++ {
		term.WriteString("line\n")
	}
	deadline := time.Now().Add(2 * time.Second)
	for term.ScrollbackLen() <= 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if term.ScrollbackLen() <= 3 {
		t.Fatalf("setup: expected live ScrollbackLen() > 3, got %d", term.ScrollbackLen())
	}

	tw := NewTerminalWidget(term, nil)
	tw.SetRect(Rect{X: 0, Y: 0, W: 20, H: 5})
	tw.scrollbar.X = 19
	tw.scrollbar.Y = 0
	tw.scrollbar.Height = 5
	tw.scrollbar.TotalItems = 8
	tw.scrollbar.TopItem = 0

	tw.HandleEvent(tcell.NewEventMouse(19, 0, tcell.Button1, tcell.ModNone))
	if !tw.scrollbar.IsDragging() {
		t.Fatal("press did not start a scrollbar drag")
	}
	tw.scrollbar.TopItem = 1
	tw.scrollOffset = 2

	if got := tw.HandleEvent(tcell.NewEventMouse(19, 3, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("release result = %v, want consumed", got)
	}
	if tw.scrollOffset != 2 {
		t.Fatalf("scrollOffset = %d, want the drag offset kept on release", tw.scrollOffset)
	}
	if tw.scrollbar.IsDragging() || tw.OwnsPointerCapture() {
		t.Fatal("release did not end the scrollbar drag")
	}
}
