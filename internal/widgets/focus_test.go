package widgets

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func tabEvent() *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone)
}

func shiftTabEvent() *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModShift)
}

func TestFocusManagerCollect(t *testing.T) {
	b1 := NewButtonWidget(ButtonConfig{Label: "&Run"})
	b2 := NewButtonWidget(ButtonConfig{Label: "&Stop"})
	tree := NewTreeWidget(TreeConfig{})
	label := NewTitleWidget(TitleConfig{Title: "Header"})

	vs := NewVStackWidget(tree, label, NewHStackWidget(b1, b2))

	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(vs)

	if len(fm.items) != 3 {
		t.Fatalf("expected 3 focusable items, got %d", len(fm.items))
	}
	if fm.items[0] != Widget(tree) {
		t.Error("first focusable should be tree")
	}
	if fm.items[1] != Widget(b1) {
		t.Error("second focusable should be b1")
	}
	if fm.items[2] != Widget(b2) {
		t.Error("third focusable should be b2")
	}
	if !tree.focused {
		t.Error("tree should be focused initially")
	}
}

func TestFocusManagerTabCycle(t *testing.T) {
	b1 := NewButtonWidget(ButtonConfig{Label: "&Run"})
	b2 := NewButtonWidget(ButtonConfig{Label: "&Stop"})
	tree := NewTreeWidget(TreeConfig{})

	vs := NewVStackWidget(tree, NewHStackWidget(b1, b2))

	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(vs)

	if fm.Focused() != Widget(tree) {
		t.Fatal("initial focus should be tree")
	}

	fm.HandleEvent(tabEvent())
	if fm.Focused() != Widget(b1) {
		t.Error("after tab, focus should be b1")
	}
	if tree.focused {
		t.Error("tree should not be focused after tab")
	}
	if !b1.focused {
		t.Error("b1 should be focused")
	}

	fm.HandleEvent(tabEvent())
	if fm.Focused() != Widget(b2) {
		t.Error("after second tab, focus should be b2")
	}

	fm.HandleEvent(tabEvent())
	if fm.Focused() != Widget(tree) {
		t.Error("after third tab, focus should wrap to tree")
	}
}

func TestFocusManagerShiftTab(t *testing.T) {
	b1 := NewButtonWidget(ButtonConfig{Label: "&Run"})
	b2 := NewButtonWidget(ButtonConfig{Label: "&Stop"})

	hs := NewHStackWidget(b1, b2)

	fm := NewFocusManager()
	fm.Collect(hs)

	if fm.Focused() != Widget(b1) {
		t.Fatal("initial focus should be b1")
	}

	fm.HandleEvent(shiftTabEvent())
	if fm.Focused() != Widget(b2) {
		t.Error("shift+tab from first should wrap to last")
	}

	fm.HandleEvent(shiftTabEvent())
	if fm.Focused() != Widget(b1) {
		t.Error("shift+tab from last should wrap to first")
	}
}

func TestFocusManagerKeyRouting(t *testing.T) {
	triggered := false
	b1 := NewButtonWidget(ButtonConfig{
		Label:   "&Run",
		Command: "docker.run",
		OnCommand: func(cmd string) {
			triggered = true
		},
	})
	b2 := NewButtonWidget(ButtonConfig{Label: "&Stop"})

	hs := NewHStackWidget(b1, b2)
	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(hs)

	enterEv := tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone)
	fm.HandleEvent(enterEv)

	if !triggered {
		t.Error("enter on focused button should trigger its command")
	}
}

func TestFocusManagerReleasesCanceledTablePressRoutedElsewhere(t *testing.T) {
	clicks := 0
	table := NewTableWidget(TableConfig{
		Columns:     []TableColumn{{Label: "A", Width: 3, Clickable: true}},
		Rows:        [][]string{{"row"}},
		OnCellClick: func(int, int) { clicks++ },
	})
	button := NewButtonWidget(ButtonConfig{Label: "Other"})
	renderWidget(table, 0, 0, 10, 5)
	button.SetRect(Rect{X: 20, W: 10, H: 5})

	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(NewHStackWidget(table, button))

	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
	fm.HandleEvent(tcell.NewEventMouse(21, 2, tcell.Button1, 0))
	if !table.pressCanceled {
		t.Fatal("leaving the table during a press should cancel its click")
	}
	fm.HandleEvent(tcell.NewEventMouse(21, 2, tcell.ButtonNone, 0))
	if table.pressCanceled {
		t.Fatal("release routed to another widget should end the canceled table press")
	}

	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.ButtonNone, 0))
	if clicks != 1 {
		t.Fatalf("click after canceled drag reported %d cells, want 1", clicks)
	}
}

func TestFocusManagerKeepsCanceledTablePressThroughHeldMotion(t *testing.T) {
	clicks := 0
	table := NewTableWidget(TableConfig{
		Columns:     []TableColumn{{Label: "A", Width: 3, Clickable: true}},
		Rows:        [][]string{{"row"}},
		OnCellClick: func(int, int) { clicks++ },
	})
	button := NewButtonWidget(ButtonConfig{Label: "Other"})
	renderWidget(table, 0, 0, 10, 5)
	button.SetRect(Rect{X: 20, W: 10, H: 5})

	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(NewHStackWidget(table, button))

	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
	fm.HandleEvent(tcell.NewEventMouse(21, 2, tcell.Button1, 0))
	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
	if !table.pressCanceled || table.pendingClick {
		t.Fatal("held-button motion back onto the table should remain canceled")
	}
	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.ButtonNone, 0))
	if clicks != 0 {
		t.Fatalf("canceled drag reported %d cells, want none", clicks)
	}

	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.Button1, 0))
	fm.HandleEvent(tcell.NewEventMouse(1, 2, tcell.ButtonNone, 0))
	if clicks != 1 {
		t.Fatalf("click after canceled drag reported %d cells, want 1", clicks)
	}
}

func TestFocusManagerEmpty(t *testing.T) {
	vs := NewVStackWidget()
	fm := NewFocusManager()
	fm.Collect(vs)

	if fm.Focused() != nil {
		t.Error("empty manager should have no focused widget")
	}

	fm.HandleEvent(tabEvent())
	if fm.Focused() != nil {
		t.Error("tab on empty should not crash")
	}
}

func TestFocusManagerNestedBox(t *testing.T) {
	btn := NewButtonWidget(ButtonConfig{Label: "&Go"})
	box := NewBoxWidget(BoxModel{})
	box.Child = btn

	fm := NewFocusManager()
	fm.Collect(box)

	if len(fm.items) != 1 {
		t.Fatalf("expected 1 focusable in box, got %d", len(fm.items))
	}
	if fm.Focused() != Widget(btn) {
		t.Error("button inside box should be focusable")
	}
}

func TestActiveBorderOnFocus(t *testing.T) {
	tree := NewTreeWidget(TreeConfig{})
	box := NewBoxWidget(BoxModel{
		BorderTop: true, BorderBottom: true,
		BorderLeft: true, BorderRight: true,
	})
	box.Child = tree

	fm := NewFocusManager()
	fm.SetActive(true)
	fm.Collect(box)

	if !tree.IsFocused() {
		t.Fatal("tree should start focused")
	}
	if !hasFocusedChild(box.Child) {
		t.Error("hasFocusedChild should detect focused tree inside box")
	}
}

func TestNonFocusableSkipped(t *testing.T) {
	title := NewTitleWidget(TitleConfig{Title: "Header"})
	btn := NewButtonWidget(ButtonConfig{Label: "&Go"})

	vs := NewVStackWidget(title, btn)
	fm := NewFocusManager()
	fm.Collect(vs)

	if len(fm.items) != 1 {
		t.Fatalf("expected 1 focusable (title is not focusable), got %d", len(fm.items))
	}
	if fm.Focused() != Widget(btn) {
		t.Error("only btn should be focusable")
	}
}
