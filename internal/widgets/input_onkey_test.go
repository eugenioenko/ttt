package widgets

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestInputOnKeyConsumesOnlyWhenItReturnsTrue(t *testing.T) {
	inp := NewInputWidget(InputConfig{
		OnKey: func(ev *tcell.EventKey) bool {
			return ev.Key() == tcell.KeyUp
		},
	})
	inp.SetFocused(true)
	typeText(inp, "draft")

	if res := inp.HandleEvent(tcell.NewEventKey(tcell.KeyUp, "", tcell.ModNone)); res != EventConsumed {
		t.Fatalf("Up result = %v, want consumed by OnKey", res)
	}
	if inp.Text() != "draft" {
		t.Fatalf("text after consumed Up = %q, want untouched draft", inp.Text())
	}

	typeText(inp, "!")
	if inp.Text() != "draft!" {
		t.Fatalf("text after a declined rune = %q, want normal typing", inp.Text())
	}
}

func TestInputReplaceTextIsOneUndoStep(t *testing.T) {
	inp := NewInputWidget(InputConfig{})
	inp.SetFocused(true)
	typeText(inp, "draft")

	inp.ReplaceText("fix(changes): recalled")
	if inp.Text() != "fix(changes): recalled" || inp.cursorPos != len([]rune("fix(changes): recalled")) {
		t.Fatalf("after replace text=%q cursor=%d, want recalled text with cursor at end", inp.Text(), inp.cursorPos)
	}
	if !inp.Undo() || inp.Text() != "draft" {
		t.Fatalf("undo after replace = %q, want the single pre-replace draft", inp.Text())
	}

	inp.ReplaceText("")
	if inp.Text() != "" {
		t.Fatalf("after replace with empty text = %q, want empty", inp.Text())
	}
}
