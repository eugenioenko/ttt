package ui

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestReferencesUpdateItemsPreservesSelection(t *testing.T) {
	r := NewReferencesWidget()
	first := []ReferenceItem{
		{File: "a.go", Line: 1, Col: 2, Text: "one"},
		{File: "b.go", Line: 3, Col: 4, Text: "two"},
		{File: "c.go", Line: 5, Col: 6, Text: "three"},
	}
	r.SetItems(first)
	r.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	r.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
	r.scrollTop = 2
	if r.selected != 2 {
		t.Fatalf("selected = %d, want 2", r.selected)
	}

	// Same search, more results: the selected destination moves but
	// stays selected, and the viewport is kept where possible.
	updated := []ReferenceItem{
		{File: "x.go", Line: 0, Col: 0, Text: "new first"},
		first[0], first[1], first[2],
	}
	r.UpdateItems(updated)
	if r.selected != 3 {
		t.Fatalf("selected after update = %d, want 3 (same destination)", r.selected)
	}
	if r.scrollTop != 2 {
		t.Fatalf("scrollTop after update = %d, want preserved 2", r.scrollTop)
	}

	// Selected destination gone: selection clamps into range.
	r.UpdateItems(updated[:1])
	if r.selected != 0 {
		t.Fatalf("selected after shrink = %d, want clamped 0", r.selected)
	}
	if r.scrollTop != 0 {
		t.Fatalf("scrollTop after shrink = %d, want clamped 0", r.scrollTop)
	}

	// A new search still resets through SetItems.
	r.SetItems(first)
	if r.selected != 0 || r.scrollTop != 0 {
		t.Fatalf("SetItems selected/scrollTop = %d/%d, want 0/0", r.selected, r.scrollTop)
	}
}
