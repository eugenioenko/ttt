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
		name, line, label, want      string
		manual, tab, navigate, hover bool
		wholeWord                    bool
	}{
		{name: "argument", line: "call(", label: "AbandonedMutexException", want: "call(\n    "},
		{name: "member", line: "value.", label: "item", want: "value.\n"},
		{name: "comment", line: "// ite", label: "item", want: "// ite\n"},
		{name: "tab accepts in a comment", line: "// ite", label: "item", tab: true, want: "// item"},
		{name: "arrow selects in a comment", line: "// o", label: "one", navigate: true, want: "// other"},
		{name: "finished class", line: "bg-red", label: "bg-red", wholeWord: true, want: "bg-red\n"},
		{name: "unfinished class", line: "bg-", label: "bg-red", wholeWord: true, want: "bg-red"},
		{name: "tab accepts", line: "call(", label: "item", tab: true, want: "call(item"},
		{name: "explicit request", line: "call(", label: "item", manual: true, want: "call(item"},
		{name: "arrow selects", line: "call(", label: "item", navigate: true, want: "call(other"},
		{name: "hover selects", line: "call(", label: "item", hover: true, want: "call(other"},
		{name: "exact", line: "return who", label: "who", want: "return who\n"},
		{name: "partial", line: "return wh", label: "who", want: "return who"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tc.line+"\n")
			moveCursor(a, 0, len(tc.line))
			target := a.currentCompletionTarget()
			start := target.start
			if tc.wholeWord {
				start = 0
			}
			item := lsp.CompletionItem{Label: tc.label, TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(0, start, len(tc.line), "").Range, NewText: tc.label}}
			items := []lsp.CompletionItem{item}
			sources := []CompletionSource{{item: &items[0]}}
			if tc.navigate || tc.hover {
				items = append(items, lsp.CompletionItem{Label: "other"})
				sources = append(sources, CompletionSource{item: &items[1]})
			}
			lines := a.editorBuffer().Lines
			reply := completionReply{items: LspToUICompletions(items, lines), lspItems: sources, lines: lines, col: len(tc.line), automatic: !tc.manual}
			reply.setFilterPrefixes(target, len(tc.line), true)
			a.applyCompletionReply(target, reply)
			if !a.IsAutocompleteActive() {
				t.Fatal("missing popup")
			}
			press := func(k tcell.Key) { a.EditorGroup.HandleEvent(tcell.NewEventKey(k, "", tcell.ModNone)) }
			if tc.navigate {
				press(tcell.KeyDown)
			}
			if tc.hover {
				popup := a.EditorGroup.Autocomplete
				popup.SetRect(ui.Rect{W: 20, H: 4})
				for _, y := range []int{1, 2} {
					popup.HandleEvent(tcell.NewEventMouse(2, y, tcell.ButtonNone, tcell.ModNone))
				}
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
	for _, item := range []lsp.CompletionItem{
		{InsertText: "who()"},
		{InsertTextFormat: lsp.InsertTextFormatSnippet},
		{Command: &lsp.Command{Command: "complete"}},
		{AdditionalTextEdits: []lsp.TextEdit{utf16Edit(0, 0, 0, "import x\n")}},
		{TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(0, 0, 10, "").Range, NewText: "who"}},
		{TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(0, 7, 10, "").Range, NewText: "whose"}},
	} {
		item.Label = "who"
		if repeatsWord(&item, "who", a.completion.target, a.completion.lines, a.completion.col) {
			t.Errorf("skipped meaningful edit %+v", item)
		}
	}
}

func TestEnterResolvesExactWord(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		flush      bool
	}{
		{"local", "s\n\n", false},
		{"import", "import x\ns\n", false},
		{"next key", "s\n\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, path, _ := multiCompletionApp(t, "exact")
			drain := queueTaskDelivery(t, a)
			d := a.lspDocs.target(path, "go")
			<-d.sent
			if d.doc.client == nil {
				t.Fatal("completion server did not start")
			}
			items := []lsp.CompletionItem{{Label: "s", Detail: tc.name, Data: []byte(`{"cacheId":3}`)}}
			lines := a.editorBuffer().Lines
			a.applyCompletionReply(a.currentCompletionTarget(), completionReply{items: LspToUICompletions(items, lines), lspItems: []CompletionSource{{client: d.doc.client, item: &items[0]}}, lines: lines, col: 1, automatic: true})
			changes := 0
			a.EditorGroup.Editor.OnChange = func() { changes++ }
			a.EditorGroup.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if tc.flush {
				a.completion.flushAccepted()
			}
			drain()
			if changes != 1 {
				t.Fatalf("OnChange called %d times before the next input, want 1", changes)
			}
			if got := strings.Join(a.editorBuffer().Lines, "\n"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
