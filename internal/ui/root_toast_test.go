package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestToastPreservesKeyboardAndConsumesOnlyItsMousePress(t *testing.T) {
	main := &mockWidget{focusable: true}
	r := NewRoot(main)
	r.SetSize(80, 24)
	r.SetFocus(main)
	r.Toast = widgets.NewToastWidget(38, 2)
	grid := make([][]term.Cell, 24)
	for y := range grid {
		grid[y] = make([]term.Cell, 80)
	}
	r.Render(grid)
	r.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "a", 0))
	if main.eventCount != 1 || r.Focused != main || r.HasOverlay() {
		t.Fatal("toast changed keyboard routing, focus, or overlay state")
	}
	box := r.Toast.GetRect()
	if got := r.PointerShapeAt(box.X, box.Y); got != term.PointerDefault {
		t.Fatalf("toast pointer shape = %q", got)
	}
	r.HandleEvent(tcell.NewEventMouse(box.X, box.Y, tcell.Button1, 0))
	r.Toast = nil
	r.HandleEvent(tcell.NewEventMouse(0, 0, tcell.ButtonNone, 0))
	if main.eventCount != 1 {
		t.Fatal("toast press or its release reached the editor")
	}
	r.HandleEvent(tcell.NewEventMouse(0, 0, tcell.Button1, 0))
	if main.eventCount != 2 {
		t.Fatal("click outside the toast did not reach the editor")
	}
}

func TestToastDoesNotCancelChordOrRawKeyRouting(t *testing.T) {
	main := &mockWidget{focusable: true}
	r := NewRoot(main)
	r.SetFocus(main)
	called := false
	r.AddChordKey([]GlobalKeyBinding{
		{Key: tcell.KeyCtrlK, Mod: tcell.ModCtrl},
		{Key: tcell.KeyRune, Rune: 'x'},
	}, func() { called = true })
	r.HandleEvent(tcell.NewEventKey(tcell.KeyCtrlK, "", tcell.ModCtrl))
	r.Toast = widgets.NewToastWidget(38, 2)
	r.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if !called {
		t.Fatal("opening toast interrupted an in-flight chord")
	}
	raw := &rawKeysWidget{}
	r.SetFocus(raw)
	r.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "a", 0))
	if raw.eventCount != 1 || r.Focused != raw {
		t.Fatal("toast blocked terminal input")
	}
}

func TestToastRendersBelowModalAndDoesNotInterceptIt(t *testing.T) {
	main := &mockWidget{focusable: true}
	r := NewRoot(main)
	r.SetSize(80, 24)
	r.SetFocus(main)
	r.Toast = widgets.NewToastWidget(38, 2)
	modal := &mockWidget{renderChar: 'M'}
	r.PushOverlay(Overlay{Widget: modal, Modal: true})
	grid := make([][]term.Cell, 24)
	for y := range grid {
		grid[y] = make([]term.Cell, 80)
	}
	r.Render(grid)
	box := r.Toast.GetRect()
	if grid[box.Y][box.X].Ch != 'M' {
		t.Fatal("toast covered the modal")
	}
	r.HandleEvent(tcell.NewEventMouse(box.X, box.Y, tcell.Button1, 0))
	if modal.eventCount != 1 {
		t.Fatal("toast intercepted a modal click")
	}
}

func TestToastDoesNotInterceptOverlappingSearchBar(t *testing.T) {
	find, replace := NewFindBarWidget(), NewReplaceBarWidget()
	for _, tc := range []struct {
		name  string
		bar   Widget
		input *widgets.InputWidget
	}{
		{"find", find, find.Input},
		{"replace", replace, replace.SearchInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRoot(&mockWidget{})
			r.SetSize(80, 9)
			r.Toast = widgets.NewToastWidget(38, 6)
			r.PushOverlay(Overlay{Widget: tc.bar})
			grid := make([][]term.Cell, 9)
			for y := range grid {
				grid[y] = make([]term.Cell, 80)
			}
			r.Render(grid)
			input := tc.input.GetRect()
			if !r.Toast.GetRect().Contains(input.X, input.Y) {
				t.Fatal("test requires overlapping toast and search input")
			}
			r.HandleEvent(tcell.NewEventMouse(input.X, input.Y, tcell.Button1, 0))
			if r.toastPress || !r.PointerCaptureActive() {
				t.Fatal("toast intercepted the search input press")
			}
			r.HandleEvent(tcell.NewEventMouse(input.X, input.Y, tcell.ButtonNone, 0))
			if r.PointerCaptureActive() {
				t.Fatal("search input did not receive its release")
			}
		})
	}
}
