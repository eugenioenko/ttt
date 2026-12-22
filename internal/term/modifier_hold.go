package term

import (
	"time"

	"github.com/gdamore/tcell/v3"
)

// EventModifierHold reports that Ctrl+Alt, held with no other key, went down
// or came back up. It is only sent by a screen created with
// ModifierHoldOptions on a terminal that reports modifier keys.
type EventModifierHold struct {
	Held bool
	when time.Time
}

func (e *EventModifierHold) When() time.Time { return e.when }

// ModifierHoldOptions asks the terminal to report key releases and lone
// modifier keys (Kitty keyboard protocol), which EventModifierHold needs.
func ModifierHoldOptions() []tcell.TerminfoScreenOption {
	return []tcell.TerminfoScreenOption{tcell.OptAdvancedKeys(true)}
}

const (
	genericModifiers = tcell.ModShift | tcell.ModCtrl | tcell.ModAlt | tcell.ModMeta | tcell.ModHyper
	ctrlSides        = (tcell.ModLCtrl | tcell.ModRCtrl) &^ tcell.ModCtrl
	altSides         = (tcell.ModLAlt | tcell.ModRAlt) &^ tcell.ModAlt
)

// modifierHold turns the advanced key events of ModifierHoldOptions back into
// the legacy events the rest of the editor handles, and tracks which modifier
// keys are down to report the Ctrl+Alt hold.
type modifierHold struct {
	down tcell.ModMask
	held bool
}

// translate returns the events to deliver for ev, in order.
func (m *modifierHold) translate(ev tcell.Event) []tcell.Event {
	switch tev := ev.(type) {
	case *tcell.EventFocus:
		if tev.Focused {
			return []tcell.Event{ev}
		}
		// A release while unfocused goes to another window.
		m.down = 0
		return append(m.update(tev.When()), ev)
	case *tcell.EventKey:
		switch tev.Key() {
		case tcell.KeyShift, tcell.KeyCtrl, tcell.KeyAlt, tcell.KeyMeta:
			side := tev.Modifiers() &^ genericModifiers
			if tev.Pressed() {
				m.down |= side
			} else {
				m.down &^= side
			}
			return m.update(tev.When())
		case tcell.KeyCapsLock, tcell.KeyScrollLock, tcell.KeyNumLock:
			return nil
		}
		if !tev.Pressed() {
			return nil
		}
		return []tcell.Event{tcell.NewEventKey(tev.Key(), tev.Str(), tev.Modifiers()&genericModifiers)}
	}
	return []tcell.Event{ev}
}

func (m *modifierHold) update(when time.Time) []tcell.Event {
	held := m.down&ctrlSides != 0 && m.down&altSides != 0 && m.down&^(ctrlSides|altSides) == 0
	if held == m.held {
		return nil
	}
	m.held = held
	return []tcell.Event{&EventModifierHold{Held: held, when: when}}
}
