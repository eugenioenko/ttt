package app

import (
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func TestEnterOnAutomaticCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, line, label, want string
		manual, tab, navigate   bool
	}{
		{name: "argument", line: "call(", label: "AbandonedMutexException", want: "call(\n    "},
		{name: "tab accepts", line: "call(", label: "item", tab: true, want: "call(item"},
		{name: "explicit request", line: "call(", label: "item", manual: true, want: "call(item"},
		{name: "arrow selects", line: "call(", label: "item", navigate: true, want: "call(other"},
		{name: "exact", line: "return who", label: "who", want: "return who\n"},
		{name: "partial", line: "return wh", label: "who", want: "return who"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tc.line+"\n")
			moveCursor(a, 0, len(tc.line))
			target := a.currentCompletionTarget()
			item := lsp.CompletionItem{Label: tc.label, TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(0, target.start, len(tc.line), "").Range, NewText: tc.label}}
			items := []lsp.CompletionItem{item}
			sources := []CompletionSource{{item: &items[0]}}
			if tc.navigate {
				items = append(items, lsp.CompletionItem{Label: "other"})
				sources = append(sources, CompletionSource{item: &items[1]})
			}
			lines := a.editorBuffer().Lines
			a.applyCompletionReply(target, completionReply{items: LspToUICompletions(items, lines), lspItems: sources, lines: lines, col: len(tc.line), automatic: !tc.manual})
			if !a.IsAutocompleteActive() {
				t.Fatal("missing popup")
			}
			press := func(k tcell.Key) { a.EditorGroup.HandleEvent(tcell.NewEventKey(k, "", tcell.ModNone)) }
			if tc.navigate {
				press(tcell.KeyDown)
			}
			if tc.tab {
				press(tcell.KeyTab)
			} else {
				press(tcell.KeyEnter)
			}
			if got := strings.Join(a.editorBuffer().Lines, "\n"); got != tc.want+"\n" || a.IsAutocompleteActive() {
				t.Fatalf("got %q, want %q, popup %t", got, tc.want+"\n", a.IsAutocompleteActive())
			}
		})
	}
}

func TestEnterKeepsMeaningfulExactCompletions(t *testing.T) {
	a := completionTestApp(t, "a.go", "return who\n")
	moveCursor(a, 0, 10)
	a.completion.target = a.currentCompletionTarget()
	a.completion.lines = a.editorBuffer().Lines
	a.completion.col = 10
	choice := ui.CompletionItem{Label: "who"}
	for _, item := range []lsp.CompletionItem{
		{InsertText: "who()"},
		{InsertTextFormat: lsp.InsertTextFormatSnippet},
		{Command: &lsp.Command{Command: "complete"}},
		{Data: []byte("1")},
		{AdditionalTextEdits: []lsp.TextEdit{utf16Edit(0, 0, 0, "import x\n")}},
		{TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(0, 0, 10, "").Range, NewText: "who"}},
	} {
		a.LspCompletionItems = []CompletionSource{{item: &item}}
		if a.completionPassesEnter(choice) {
			t.Errorf("skipped meaningful edit %+v", item)
		}
	}
}
