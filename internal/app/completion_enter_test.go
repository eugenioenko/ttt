package app

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestEnterAcceptsTheSelectedSuggestion(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "triggers")
	drain := queueTaskDelivery(t, a)
	for _, line := range []string{"object.", "object->", "object::", "call(", "call(a, ", "return ", "s", "return s", "// @", "// @s"} {
		a.CloseAutocomplete()
		a.editorBuffer().Lines = []string{line}
		moveCursor(a, 0, len(line))
		a.RequestCompletions(path, "go", 0, len(line), line[len(line)-1:])
		drain()
		if !a.IsAutocompleteActive() {
			t.Fatalf("no suggestions after %q", line)
		}
		a.EditorGroup.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		drain()
		if got := strings.Join(a.editorBuffer().Lines, "\n"); a.IsAutocompleteActive() || len(got) <= len(line) || strings.Contains(got, "\n") {
			t.Errorf("Enter after %q gives %q, suggestions open: %t", line, got, a.IsAutocompleteActive())
		}
	}
}
