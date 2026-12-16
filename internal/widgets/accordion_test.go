package widgets

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestAccordionSectionsToggleIndependentlyAndShareDividers(t *testing.T) {
	clicks := 0
	action := NewButtonWidget(ButtonConfig{Label: "+", OnClick: func() { clicks++ }})
	first := NewAccordionSectionWidget("First", NewLabelWidget(LabelConfig{Text: "first body"}), action)
	second := NewAccordionSectionWidget("Second", NewLabelWidget(LabelConfig{Text: "second body"}), nil)
	stack := NewVStackWidget(first, second)
	draw := func() *testSurface { return renderWidget(stack, 0, 0, 24, 9) }
	surface := draw()
	rule := strings.Repeat("─", 24)
	if surfaceRowText(surface, 0) != rule || surfaceRowText(surface, 2) != rule || !strings.Contains(surfaceRowText(surface, 3), "first body") {
		t.Fatal("expanded section should have a divider above and below its title, followed by its body")
	}
	stack.HandleEvent(mouseClick(2, 1))
	stack.HandleEvent(mouseRelease(2, 1))
	surface = draw()
	if first.Expanded() || !second.Expanded() || !strings.Contains(surfaceRowText(surface, 1), "First") || surfaceRowText(surface, 2) != rule || !strings.Contains(surfaceRowText(surface, 3), "Second") {
		t.Fatal("collapsed headings should share exactly one divider")
	}
	ar := action.GetRect()
	stack.HandleEvent(mouseClick(ar.X, ar.Y))
	stack.HandleEvent(mouseRelease(ar.X, ar.Y))
	if clicks != 1 || first.Expanded() {
		t.Fatal("header action should work independently of the toggle")
	}
	first.title.SetFocused(true)
	stack.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if !first.Expanded() || !second.Expanded() {
		t.Fatal("keyboard toggle should reopen only the focused section")
	}
}

func TestAccordionTitleShowsFocusForKeyboardOnly(t *testing.T) {
	action := NewButtonWidget(ButtonConfig{Label: "+"})
	section := NewAccordionSectionWidget("Watch", NewLabelWidget(LabelConfig{Text: "value"}), action)
	fm := NewFocusManager()
	fm.Collect(section)
	section.OnChildrenChanged = func() { fm.Collect(section) }
	checkStyle := func(w *ButtonWidget, want term.Style) {
		t.Helper()
		surface := renderWidget(section, 0, 0, 24, 5)
		r := w.GetRect()
		if got := surface.cells[r.Y][r.X+1].Style; got != want {
			t.Fatalf("style at %v = %v, want %v", r, got, want)
		}
	}
	checkStyle(section.title, term.StyleHoverBold)
	fm.HandleEvent(mouseClick(2, 1))
	fm.SetActive(true)
	fm.HandleEvent(mouseRelease(2, 1))
	if section.Expanded() || fm.Focused() != section.title {
		t.Fatal("click should collapse the section and keep keyboard focus on its title")
	}
	checkStyle(section.title, term.StyleHoverBold)

	fm.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone))
	checkStyle(action, term.StyleButtonFocused)
	fm.HandleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone))
	checkStyle(section.title, term.StyleButtonFocused)
	fm.HandleEvent(mouseClick(2, 1))
	checkStyle(section.title, term.StyleHoverBold)
	fm.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if section.Expanded() {
		t.Fatal("Enter should still activate a mouse-focused title")
	}
	checkStyle(section.title, term.StyleButtonFocused)
}
