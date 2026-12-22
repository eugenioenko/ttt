package term

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func modifierKey(key tcell.Key, side tcell.ModMask, pressed bool) *tcell.EventKey {
	return tcell.NewEventKeyEx(key, "", side, pressed, 0, 1)
}

func holds(events []tcell.Event) []bool {
	var out []bool
	for _, ev := range events {
		if h, ok := ev.(*EventModifierHold); ok {
			out = append(out, h.Held)
		}
	}
	return out
}

func TestModifierHoldReportsCtrlAltDownAndUp(t *testing.T) {
	var m modifierHold
	if got := m.translate(modifierKey(tcell.KeyCtrl, tcell.ModLCtrl, true)); len(got) != 0 {
		t.Fatalf("Ctrl alone = %v, want nothing", got)
	}
	if got := holds(m.translate(modifierKey(tcell.KeyAlt, tcell.ModLAlt, true))); len(got) != 1 || !got[0] {
		t.Fatalf("Ctrl+Alt down = %v, want held", got)
	}
	if got := holds(m.translate(modifierKey(tcell.KeyCtrl, tcell.ModLCtrl, false))); len(got) != 1 || got[0] {
		t.Fatalf("Ctrl up = %v, want released", got)
	}
}

func TestModifierHoldIgnoresOtherModifierCombinations(t *testing.T) {
	var m modifierHold
	m.translate(modifierKey(tcell.KeyCtrl, tcell.ModRCtrl, true))
	m.translate(modifierKey(tcell.KeyShift, tcell.ModLShift, true))
	if got := m.translate(modifierKey(tcell.KeyAlt, tcell.ModRAlt, true)); len(got) != 0 {
		t.Fatalf("Ctrl+Shift+Alt = %v, want nothing", got)
	}
}

func TestModifierHoldEndsWhenFocusIsLost(t *testing.T) {
	var m modifierHold
	m.translate(modifierKey(tcell.KeyCtrl, tcell.ModLCtrl, true))
	m.translate(modifierKey(tcell.KeyAlt, tcell.ModLAlt, true))
	got := m.translate(tcell.NewEventFocus(false))
	if len(got) != 2 {
		t.Fatalf("focus lost = %v, want the release then the focus event", got)
	}
	if h, ok := got[0].(*EventModifierHold); !ok || h.Held {
		t.Fatalf("first event = %#v, want the hold released", got[0])
	}
	if _, ok := got[1].(*tcell.EventFocus); !ok {
		t.Fatalf("second event = %#v, want the focus event", got[1])
	}
}

func TestModifierHoldTurnsAdvancedKeysIntoLegacyKeys(t *testing.T) {
	var m modifierHold
	got := m.translate(tcell.NewEventKeyEx(tcell.KeyRune, "s", tcell.ModLCtrl, true, 0, 1))
	if len(got) != 1 {
		t.Fatalf("Ctrl+S = %v, want one key", got)
	}
	if key := got[0].(*tcell.EventKey); key.Key() != tcell.KeyCtrlS || key.Modifiers() != tcell.ModCtrl {
		t.Fatalf("Ctrl+S = key %v mod %v, want KeyCtrlS with ModCtrl", key.Key(), key.Modifiers())
	}
	got = m.translate(tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModLShift, true, 0, 1))
	if key := got[0].(*tcell.EventKey); key.Key() != tcell.KeyBacktab || key.Modifiers() != tcell.ModNone {
		t.Fatalf("Shift+Tab = key %v mod %v, want KeyBacktab", key.Key(), key.Modifiers())
	}
	got = m.translate(tcell.NewEventKeyEx(tcell.KeyRune, "A", tcell.ModLShift, true, 0, 1))
	if key := got[0].(*tcell.EventKey); key.Str() != "A" || key.Modifiers() != tcell.ModNone {
		t.Fatalf("Shift+A = %q mod %v, want a plain A", key.Str(), key.Modifiers())
	}
}

func TestModifierHoldDropsReleasesAndLockKeys(t *testing.T) {
	var m modifierHold
	if got := m.translate(tcell.NewEventKeyEx(tcell.KeyRune, "a", tcell.ModNone, false, 0, 1)); len(got) != 0 {
		t.Fatalf("key release = %v, want nothing", got)
	}
	if got := m.translate(tcell.NewEventKeyEx(tcell.KeyCapsLock, "", tcell.ModNone, true, 0, 1)); len(got) != 0 {
		t.Fatalf("Caps Lock = %v, want nothing", got)
	}
}
