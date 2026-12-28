package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/ui"

	"github.com/gdamore/tcell/v3"
)

func completionTestApp(t *testing.T, name, content string) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	a := buildTestApp(t, config.DefaultSettings())
	requireNoError(t, a.EditorGroup.OpenFile(path))
	t.Cleanup(func() {
		a.CloseTasks()
		a.EditorGroup.CloseAllTabs()
	})
	return a
}

func moveCursor(a *App, line, col int) {
	a.EditorGroup.Editor.Cursor.Line = line
	a.EditorGroup.Editor.Cursor.Col = col
}

func TestCompletionReplyNeedsCursorInRequestedWord(t *testing.T) {
	a := completionTestApp(t, "a.go", "\tfieldName str\n\tother\n")
	reply := completionReply{items: []ui.CompletionItem{{Label: "string", InsertText: "string"}}}
	moveCursor(a, 0, 14)
	target := a.currentCompletionTarget()

	moveCursor(a, 1, 0)
	a.applyCompletionReply(target, reply)
	if a.IsAutocompleteActive() {
		t.Fatal("reply for another line opened the popup")
	}

	moveCursor(a, 0, 14)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 14, Rune: 'i'})
	moveCursor(a, 0, 15)
	a.applyCompletionReply(target, reply)
	if !a.IsAutocompleteActive() {
		t.Fatal("reply for the word still being typed did not open the popup")
	}
}

func manualAutoSuggest(t *testing.T, a *App) (fire func()) {
	t.Helper()
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{"gopls"}, Languages: map[string]string{".go": "go"}},
	}})
	post := func(fn func()) error { fn(); return nil }
	var runs []func()
	a.completion.debounce = asynctask.New[struct{}](asynctask.TaskOptions{Run: func(fn func()) { runs = append(runs, fn) }}, post)
	a.completion.delay = time.Duration(a.Settings.Autocomplete.Debounce) * time.Millisecond
	a.completion.reads = []*asynctask.Task[completionReply]{asynctask.New[completionReply](asynctask.TaskOptions{Run: func(func()) {}}, post)}
	return func() {
		if len(runs) == 0 {
			t.Fatal("auto-suggest was not scheduled")
		}
		runs[len(runs)-1]()
	}
}

func TestAutoSuggestNeedsCursorInTypedWord(t *testing.T) {
	other := filepath.Join(t.TempDir(), "b.go")
	if err := os.WriteFile(other, []byte("\tfmt.Println()\n\tfmt.Pr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		leave func(a *App)
		want  bool
	}{
		{"cursor stays in the word", func(a *App) { moveCursor(a, 1, 7) }, true},
		{"cursor moves to the line above", func(a *App) { moveCursor(a, 0, 6) }, false},
		{"active buffer changes", func(a *App) {
			requireNoError(t, a.EditorGroup.OpenFile(other))
			moveCursor(a, 1, 7)
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "\tfmt.Println()\n\tfmt.P\n")
			fire := manualAutoSuggest(t, a)
			moveCursor(a, 1, 6)
			a.ScheduleAutocomplete()
			a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 1, Col: 6, Rune: 'r'})
			moveCursor(a, 1, 7)
			a.ScheduleAutocomplete()

			tt.leave(a)
			fire()
			if got := a.completion.reads[0].Pending(); got != tt.want {
				t.Fatalf("completion requested = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAutoSuggestOnlyWhileTyping(t *testing.T) {
	key := func(k tcell.Key, s string) func(*App) {
		return func(a *App) {
			a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(k, s, tcell.ModNone))
			a.FlushEditorOnChange()
			a.RefreshAutocomplete()
		}
	}
	typed, backspace := key(tcell.KeyRune, "x"), key(tcell.KeyBackspace2, "")
	edit := func(a *App) {
		a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'z'})
		a.FlushEditorOnChange()
	}
	undoEdit := func(a *App) {
		a.EditorGroup.Undo()
		a.FlushEditorOnChange()
	}
	tests := []struct {
		name  string
		steps []func(*App)
		want  bool
	}{
		{"typing", []func(*App){typed}, true},
		{"backspace in an existing word", []func(*App){backspace}, false},
		{"backspace over a typo", []func(*App){typed, backspace}, true},
		{"backspace after Escape", []func(*App){typed, (*App).CloseAutocomplete, backspace}, false},
		{"another edit", []func(*App){edit}, false},
		{"another edit right after typing", []func(*App){typed, edit}, false},
		{"undo", []func(*App){typed, undoEdit}, false},
		{"undo with the list open", []func(*App){typed, func(a *App) {
			a.ShowAutocomplete([]ui.CompletionItem{{Label: "wordxy"}}, nil)
			if !a.IsAutocompleteActive() {
				t.Fatal("list did not open")
			}
		}, undoEdit}, false},
		{"enter", []func(*App){typed, key(tcell.KeyEnter, "")}, false},
		{"typing after another edit", []func(*App){edit, typed}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "word\n")
			manualAutoSuggest(t, a)
			a.EditorGroup.Editor.OnChange = func() { a.suggestAfterEdit(a.EditorGroup.Editor.Edit) }
			moveCursor(a, 0, 4)
			for _, step := range tt.steps {
				step(a)
			}
			if got := a.completion.debounce.Pending(); got != tt.want {
				t.Fatalf("suggestions scheduled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSignatureHelpReplyNeedsCursorInCall(t *testing.T) {
	a := completionTestApp(t, "a.go", "\tfn(\n\tother\n")
	buf := a.EditorGroup.ActiveBuffer()
	result := &SignatureHelpResult{Label: "fn(value string)"}

	for _, pos := range [][2]int{{0, 2}, {1, 4}} {
		moveCursor(a, pos[0], pos[1])
		a.applySignatureHelp(buf, 0, 4, result)
		if a.EditorGroup.SignatureHelp != nil {
			t.Fatalf("signature help shown with the cursor at %v, outside the call", pos)
		}
	}
	moveCursor(a, 0, 4)
	a.applySignatureHelp(buf, 0, 4, result)
	if a.EditorGroup.SignatureHelp == nil {
		t.Fatal("signature help not shown inside the call")
	}
}

func TestLocationResultDismissesSignatureHelpAndCancelsInFlightRequest(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a.go")
	second := filepath.Join(dir, "b.go")
	if err := os.WriteFile(first, []byte("package p\n\tcall(\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("package p\nfunc call() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := prepareListenTestApp(t)
	requireNoError(t, a.EditorGroup.OpenFile(first))
	moveCursor(a, 1, 6)
	startListenTestEventLoop(t, a)

	var lateRun func()
	if err := runExecMain(a, func() error {
		a.ShowSignatureHelp(&SignatureHelpResult{Label: "call(value string)"})
		buf := a.EditorGroup.ActiveBuffer()
		a.completion.signature = asynctask.New[*SignatureHelpResult](
			asynctask.TaskOptions{Run: func(fn func()) { lateRun = fn }},
			func(fn func()) error { fn(); return nil },
		)
		a.completion.signature.Schedule(func(context.Context) (*SignatureHelpResult, error) {
			return &SignatureHelpResult{Label: "staleCall(value string)"}, nil
		}, func(res *SignatureHelpResult, err error) {
			if err == nil {
				a.applySignatureHelp(buf, 1, 6, res)
			}
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	requireNoError(t, runExecMain(a, func() error {
		a.jumpToLocation(lsp.Location{URI: FileURI(second), Range: lsp.Range{Start: lsp.Position{Line: 1}}})
		return nil
	}))
	if err := runExecMain(a, func() error {
		if got := a.EditorGroup.ActiveFilePath(); got != second {
			t.Fatalf("active file = %q, want %q", got, second)
		}
		if a.EditorGroup.SignatureHelp != nil {
			t.Fatal("signature help remained visible after LocationResult opened another file")
		}
		if a.completion.signature.Pending() {
			t.Fatal("in-flight signature help request was not cancelled after LocationResult navigation")
		}
		// Even if the user returns to the first file before a late worker finishes,
		// the cancelled request cannot reopen the popup.
		if err := a.EditorGroup.OpenFile(first); err != nil {
			return err
		}
		moveCursor(a, 1, 6)
		if lateRun != nil {
			lateRun()
		}
		if a.EditorGroup.SignatureHelp != nil {
			t.Fatal("late signature help response from previous file reopened popup after navigation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCompletionTriggersAreTheServersOwn(t *testing.T) {
	a := completionTestApp(t, "a.go", "x\n")
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{"gopls"}, Languages: map[string]string{".go": "go"}},
	}})
	// A server that advertises no trigger characters, or is not running,
	// has none: a space must not count as one.
	for _, ch := range []string{" ", ".", "a"} {
		if a.isCompletionTrigger(ch) {
			t.Fatalf("%q counted as a trigger with no advertised trigger characters", ch)
		}
	}
}

func TestCompletionEditCoversCharactersTypedAfterTheRequest(t *testing.T) {
	tests := []struct {
		name, requested, line string
		cursor                int
		start, end            int
		want                  string
		wantCol               int
	}{
		{"typed past the requested word", "x := st", "x := str", 8, 5, 7, "x := string", 11},
		{"range already reaches the cursor", "", "x := str", 8, 5, 8, "x := string", 11},
		{"replace range past the cursor", "", "x := strz", 8, 5, 9, "x := string", 11},
		{"erased part of the requested word", "f(valu)", "f(val)", 5, 2, 6, "f(string)", 8},
		{"erased, with a range past the cursor", "f(valuable)", "f(valable)", 5, 2, 10, "f(string)", 8},
		{"not an identifier after the range", "", "x := st)", 8, 5, 7, "x := string)", 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tt.line+"\n")
			moveCursor(a, 0, tt.cursor)
			if tt.requested != "" {
				a.completion.lines = []string{tt.requested, ""}
			}
			a.insertCompletion(ui.CompletionItem{Label: "string"}, &lsp.TextEdit{
				Range: lsp.Range{
					Start: lsp.Position{Line: 0, Character: tt.start},
					End:   lsp.Position{Line: 0, Character: tt.end},
				},
				NewText: "string",
			})
			if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != tt.want {
				t.Fatalf("line = %q, want %q", got, tt.want)
			}
			if _, col := a.EditorGroup.ActiveCursor(); col != tt.wantCol {
				t.Fatalf("cursor col = %d, want %d", col, tt.wantCol)
			}
		})
	}
}

func TestCompletionEditClampsMultiLineRangeToCompletionLine(t *testing.T) {
	a := completionTestApp(t, "a.tsx", "<Alert type=\"\n  <header className=\"h-16\">\n")
	moveCursor(a, 0, 13)
	a.insertCompletion(ui.CompletionItem{Label: "danger"}, &lsp.TextEdit{
		Range: lsp.Range{
			Start: lsp.Position{Line: 0, Character: 13},
			End:   lsp.Position{Line: 1, Character: 19},
		},
		NewText: "danger",
	})
	lines := a.EditorGroup.ActiveBuffer().Lines
	if lines[0] != `<Alert type="danger` || lines[1] != `  <header className="h-16">` {
		t.Fatalf("lines = %q", lines[:2])
	}
	if line, col := a.EditorGroup.ActiveCursor(); line != 0 || col != 19 {
		t.Fatalf("cursor = %d:%d, want 0:19", line, col)
	}
}

func TestCompletionEditStartingOnAnotherLineIsIgnored(t *testing.T) {
	a := completionTestApp(t, "a.tsx", "<Alert type=\"x\n  da\"\n")
	moveCursor(a, 1, 4)
	a.insertCompletion(ui.CompletionItem{Label: "danger"}, &lsp.TextEdit{
		Range: lsp.Range{
			Start: lsp.Position{Line: 0, Character: 13},
			End:   lsp.Position{Line: 1, Character: 4},
		},
		NewText: "danger",
	})
	lines := a.EditorGroup.ActiveBuffer().Lines
	if lines[0] != `<Alert type="x` || lines[1] != `  da"` {
		t.Fatalf("lines = %q", lines[:2])
	}
	if line, col := a.EditorGroup.ActiveCursor(); line != 1 || col != 4 {
		t.Fatalf("cursor = %d:%d, want 1:4", line, col)
	}
}

func TestCompletionEditRejectsNegativeLines(t *testing.T) {
	validEdit := &lsp.TextEdit{
		Range:   lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 7}},
		NewText: "Println",
	}
	tests := []struct {
		name       string
		textEdit   *lsp.TextEdit
		additional []lsp.TextEdit
		exactRange bool
	}{
		{
			name:     "textEdit negative start line to zero",
			textEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: -1, Character: 0}, End: lsp.Position{Line: 0, Character: 7}}, NewText: "Println"},
		},
		{
			name:     "textEdit negative end line",
			textEdit: &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: -1, Character: 7}}, NewText: "Println"},
		},
		{
			name:       "exactRange textEdit negative start line",
			textEdit:   &lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: -1, Character: 0}, End: lsp.Position{Line: 0, Character: 0}}, NewText: "Println"},
			exactRange: true,
		},
		{
			name:       "additionalTextEdits negative start line",
			textEdit:   validEdit,
			additional: []lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: -1, Character: 0}, End: lsp.Position{Line: 0, Character: 0}}, NewText: "import \"fmt\"\n"}},
		},
		{
			name:       "additionalTextEdits negative end line",
			textEdit:   validEdit,
			additional: []lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: -1, Character: 0}}, NewText: "import \"fmt\"\n"}},
		},
		{
			name:       "additionalTextEdits negative line with nil textEdit",
			additional: []lsp.TextEdit{{Range: lsp.Range{Start: lsp.Position{Line: -1, Character: 0}, End: lsp.Position{Line: -1, Character: 0}}, NewText: "import \"fmt\"\n"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "package p\n\tfmt.Pr\n")
			moveCursor(a, 1, 7)
			a.EditorGroup.Editor.Selection.Start(1, 5)
			a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)
			item := LspToUICompletions([]lsp.CompletionItem{{
				Label:               "Println",
				InsertText:          "Println",
				AdditionalTextEdits: tt.additional,
			}}, a.completion.lines)[0]
			if a.applyCompletionEdit(item, tt.textEdit, tt.exactRange, -1) {
				t.Fatal("applyCompletionEdit = true, want false")
			}
			if got := a.EditorGroup.ActiveBuffer().Lines; len(got) != 3 || got[0] != "package p" || got[1] != "\tfmt.Pr" || got[2] != "" {
				t.Fatalf("buffer modified: %q", got)
			}
			if line, col := a.EditorGroup.ActiveCursor(); line != 1 || col != 7 {
				t.Fatalf("cursor = %d:%d, want 1:7", line, col)
			}
			if !a.EditorGroup.Editor.Selection.Active {
				t.Fatal("selection was cleared on rejected edit")
			}
		})
	}
}

func TestCompletionEditWithAdditionalAutoImport(t *testing.T) {
	a := completionTestApp(t, "a.go", "package p\n\nfunc f() { fmt.Pr }\n")
	moveCursor(a, 2, 17)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)
	item := LspToUICompletions([]lsp.CompletionItem{{
		Label: "Println",
		AdditionalTextEdits: []lsp.TextEdit{{
			Range:   lsp.Range{Start: lsp.Position{Line: 1, Character: 0}, End: lsp.Position{Line: 1, Character: 0}},
			NewText: "import \"fmt\"\n",
		}},
	}}, a.completion.lines)[0]
	a.insertCompletion(item, &lsp.TextEdit{
		Range:   lsp.Range{Start: lsp.Position{Line: 2, Character: 15}, End: lsp.Position{Line: 2, Character: 17}},
		NewText: "Println",
	})
	want := []string{"package p", `import "fmt"`, "", "func f() { fmt.Println }", ""}
	got := a.EditorGroup.ActiveBuffer().Lines
	if len(got) != len(want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
	if line, col := a.EditorGroup.ActiveCursor(); line != 3 || col != 22 {
		t.Fatalf("cursor = %d:%d, want 3:22", line, col)
	}
	a.EditorGroup.Undo()
	a.EditorGroup.Redo()
	a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "(", tcell.ModNone))
	if got := a.EditorGroup.ActiveBuffer().Lines[3]; got != "func f() { fmt.Println( }" {
		t.Fatalf("typed after redo: %q", got)
	}
}

func TestCompletionIndentsLaterLines(t *testing.T) {
	tests := []struct {
		name, line, text string
		tabs             bool
		mode             int
		want             []string
	}{
		{"nested", "    def s", "def s(self):\n    return 1", false, 0, []string{"    def s(self):", "        return 1"}},
		{"tab indentation", "\ts", "s() {\n\treturn\n}", true, 0, []string{"\ts() {", "\t\treturn", "\t}"}},
		{"tabs become spaces", "    s", "s() {\n\treturn\n}", false, 0, []string{"    s() {", "        return", "    }"}},
		{"blank line stays empty", "    s", "s\n\nt", false, 0, []string{"    s", "", "    t"}},
		{"server indents itself", "    s", "s\n      t", false, lsp.InsertTextModeAsIs, []string{"    s", "      t"}},
		{"top level", "s", "s\n    t", false, 0, []string{"s", "    t"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.py", tt.line)
			a.EditorGroup.Editor.UseTabs, a.EditorGroup.Editor.TabSize = tt.tabs, 4
			col := len([]rune(tt.line))
			moveCursor(a, 0, col)
			item := LspToUICompletions([]lsp.CompletionItem{{Label: "s", InsertTextMode: tt.mode}}, nil)[0]
			start := len(tt.line) - len(strings.TrimLeft(tt.line, " \t"))
			a.insertCompletion(item, &lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{Character: start}, End: lsp.Position{Character: col}},
				NewText: tt.text,
			})
			if got := a.EditorGroup.ActiveBuffer().Lines; !slices.Equal(got, append(slices.Clone(tt.want), "")) {
				t.Fatalf("lines = %q, want %q", got, tt.want)
			}
			last := len(tt.want) - 1
			if line, c := a.EditorGroup.ActiveCursor(); line != last || c != len([]rune(tt.want[last])) {
				t.Fatalf("cursor = %d:%d, want the end of the last line", line, c)
			}
		})
	}
}

func TestCompletionIndentStopsAtTheCursor(t *testing.T) {
	a := completionTestApp(t, "a.py", "    tail")
	moveCursor(a, 0, 2)
	a.insertCompletion(ui.CompletionItem{InsertText: "x\ny"}, nil)
	want := []string{"  x", "  y  tail", ""}
	if got := a.EditorGroup.ActiveBuffer().Lines; !slices.Equal(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
}

func TestCompletionDefersPluginUntilAcceptedEdit(t *testing.T) {
	a := prepareListenTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "file.go")
	requireNoError(t, os.WriteFile(path, []byte("s"), 0600))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	moveCursor(a, 0, 1)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe, "fake-completion:extra"}, Languages: map[string]string{".go": "go"}},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	a.NotifyLSPOpen(path, "go", a.editorBuffer().Lines)
	d := a.lspDocs.target(path, "go")
	<-d.sent
	if d.doc.client == nil {
		t.Fatal("completion server did not start")
	}
	startListenTestEventLoop(t, a)
	resolved := make(chan func(), 1)
	var observed []string
	requireNoError(t, runExecMain(a, func() error {
		a.completion.resolve = NewTask[*lsp.CompletionItem](a, asynctask.TaskOptions{})
		a.completion.resolve.SetPost(func(run func()) error { resolved <- run; return nil })
		items := []lsp.CompletionItem{{Label: "sample", InsertText: "sample"}}
		a.ShowAutocomplete(LspToUICompletions(items, a.editorBuffer().Lines), []CompletionSource{{d.doc.client, &items[0]}})
		popup := a.EditorGroup.Autocomplete
		if popup == nil || len(popup.Items) != 1 {
			t.Error("missing sample completion")
			return nil
		}
		popup.OnSelect(popup.Items[0])
		return a.Screen.PostEvent(tcell.NewEventInterrupt(&plugin.PluginAsyncResult{Callback: func() {
			observed = append(observed, a.editorBuffer().Lines[0])
		}}))
	}))
	var deliver func()
	select {
	case deliver = <-resolved:
	case <-time.After(5 * time.Second):
		t.Fatal("no completion resolve reply")
	}
	requireNoError(t, runExecMain(a, func() error {
		if len(observed) != 0 {
			t.Errorf("plugin ran before acceptance: %q", observed)
		}
		a.PasteText("!")
		deliver()
		return nil
	}))
	requireNoError(t, runExecMain(a, func() error {
		if len(observed) != 1 || observed[0] != "sample" || a.editorBuffer().Lines[0] != "sample!" {
			t.Errorf("plugin observed %q, final text %q", observed, a.editorBuffer().Lines[0])
		}
		return nil
	}))
}

func TestAutoSuggestSkipsCommentsOnly(t *testing.T) {
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"// fmt.Pr", false},
		{"/* 日本 fmt.Pr", false},
		{`s := "bg-red`, true},
		{"/* done */ fmt.Pr", true},
	} {
		t.Run(tc.line, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tc.line)
			fire := manualAutoSuggest(t, a)
			moveCursor(a, 0, len([]rune(tc.line)))
			a.ScheduleAutocomplete()
			fire()
			if got := a.completion.reads[0].Pending(); got != tc.want {
				t.Fatalf("automatic request = %v, want %v", got, tc.want)
			}
			if !tc.want {
				a.RequestCompletions(a.EditorGroup.ActiveFilePath(), "go", 0, len([]rune(tc.line)), "")
				if !a.completion.reads[0].Pending() {
					t.Fatal("manual completion suppressed")
				}
			}
		})
	}
}

func TestCompletionAtEveryCursor(t *testing.T) {
	a := completionTestApp(t, "a.js", "cal\ncal\n")
	g := a.EditorGroup
	moveCursor(a, 0, 3)
	g.AddCursorBelow()
	a.ShowAutocomplete([]ui.CompletionItem{{Label: "callable"}}, nil)
	g.Autocomplete.OnSelect(g.Autocomplete.Items[0])
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != "callable\ncallable\n" {
		t.Fatalf("completion = %q", got)
	}
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "!", 0))
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != "callable!\ncallable!\n" {
		t.Fatalf("typing after completion = %q", got)
	}
}

func TestCompletionSameLineWithOneImport(t *testing.T) {
	const original = "😀cal + cal\n"
	a := completionTestApp(t, "a.js", original)
	g := a.EditorGroup
	moveCursor(a, 0, 10)
	g.AddCursor(0, 4)
	edit := utf16Edit(0, 8, 11, "callable")
	a.insertCompletion(ui.CompletionItem{AdditionalEdits: []ui.AdditionalEdit{{NewText: "import x\n"}}}, &edit)
	const want = "import x\n😀callable + callable\n"
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != want {
		t.Fatalf("completion = %q, want %q", got, want)
	}
	if line, col := g.ActiveCursor(); line != 1 || col != 20 {
		t.Fatalf("primary cursor = %d:%d", line, col)
	}
	if c := g.GetCursors()[0]; c.Line != 1 || c.Col != 9 {
		t.Fatalf("secondary cursor = %d:%d", c.Line, c.Col)
	}
	g.Undo()
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != original {
		t.Fatalf("undo = %q", got)
	}
	g.Redo()
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != want {
		t.Fatalf("redo = %q", got)
	}
}

func TestCompletionImportAtSecondaryCursor(t *testing.T) {
	const oldImport = "import { x } from 'lib';"
	const newImport = "import { x, xyz } from 'lib';"
	const original = oldImport + "\nx\nx\n"
	for _, tc := range []struct {
		start, end int
		text, want string
		cursors    int
	}{
		{0, len(oldImport), newImport, newImport, 2},
		{9, 9, "y, ", "import { y, xyz } from 'lib';", 3},
		{10, 10, ", y", "import { xyz, y } from 'lib';", 3},
	} {
		a := completionTestApp(t, "a.js", original)
		g := a.EditorGroup
		moveCursor(a, 1, 1)
		g.AddCursor(0, 10)
		g.AddCursor(2, 1)
		a.insertCompletion(ui.CompletionItem{
			Label:           "xyz",
			AdditionalEdits: []ui.AdditionalEdit{{StartCol: tc.start, EndCol: tc.end, NewText: tc.text}},
		}, nil)
		if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != tc.want+"\nxyz\nxyz\n" || g.MultiCursorCount() != tc.cursors {
			t.Errorf("edit %q gave %q, cursors=%d", tc.text, got, g.MultiCursorCount())
		}
		g.Undo()
		if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != original {
			t.Errorf("undo = %q", got)
		}
	}
}

func TestCompletionMultiCursorSnippet(t *testing.T) {
	a := completionTestApp(t, "a.js", "  cal\ncal\n")
	g := a.EditorGroup
	moveCursor(a, 1, 3)
	g.AddCursor(0, 5)
	a.insertCompletion(ui.CompletionItem{
		InsertText:       "call(\n${1:arg}, ${2:more})$0",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	press := func(k tcell.Key, text string) {
		g.Editor.HandleEvent(tcell.NewEventKey(k, text, 0))
	}
	press(tcell.KeyRune, "x")
	press(tcell.KeyTab, "")
	press(tcell.KeyBacktab, "")
	press(tcell.KeyRune, "y")
	press(tcell.KeyTab, "")
	press(tcell.KeyRune, "z")
	press(tcell.KeyTab, "")
	press(tcell.KeyRune, "!")
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != "  call(\n  y, z)!\ncall(\ny, z)!\n" {
		t.Fatalf("snippet = %q", got)
	}
	if g.Editor.SnippetActive() {
		t.Fatal("snippet still active after final Tab")
	}
}

func TestCompletionSameLineWhileTyping(t *testing.T) {
	a := completionTestApp(t, "a.js", "calx + cal;\n")
	g := a.EditorGroup
	moveCursor(a, 0, 3)
	g.AddCursor(0, 10)
	a.completion.lines, a.completion.col = []string{"cax + ca;", ""}, 2
	edit := utf16Edit(0, 0, 3, "callable")
	a.insertCompletion(ui.CompletionItem{
		AdditionalEdits: []ui.AdditionalEdit{{StartCol: 8, EndCol: 9, NewText: "!"}},
	}, &edit)
	if got := g.ActiveBuffer().Lines[0]; got != "callable + callable!" {
		t.Fatalf("completion = %q", got)
	}
}

func TestCompletionTouchingSnippetCopies(t *testing.T) {
	for _, tc := range []struct {
		name           string
		primary, other int
	}{
		{"primary left", 3, 6},
		{"primary right", 6, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := completionTestApp(t, "a.js", "calcal\n")
			g := a.EditorGroup
			moveCursor(a, 0, tc.primary)
			g.AddCursor(0, tc.other)
			edit := utf16Edit(0, tc.primary-3, tc.primary, "${1:a}$0")
			a.insertCompletion(ui.CompletionItem{InsertTextFormat: lsp.InsertTextFormatSnippet}, &edit)
			press := func(k tcell.Key, text string) {
				g.Editor.HandleEvent(tcell.NewEventKey(k, text, 0))
			}
			press(tcell.KeyRune, "x")
			press(tcell.KeyRune, "z")
			press(tcell.KeyBacktab, "")
			press(tcell.KeyRune, "y")
			if got := g.ActiveBuffer().Lines[0]; got != "yy" {
				t.Fatalf("replacing the first stops gave %q", got)
			}
			press(tcell.KeyTab, "")
			press(tcell.KeyRune, "!")
			if got := g.ActiveBuffer().Lines[0]; got != "y!y!" {
				t.Fatalf("typing at $0 gave %q", got)
			}
		})
	}
}

func TestCompletionMultiCursorSnippetClosers(t *testing.T) {
	for _, tc := range []struct {
		snippet, paste, typed, want string
		skip, active                bool
	}{
		{"foo($1)$0", "", "x)", "foo(x)\nfoo(x)\n", true, false},
		{"foo($1)$0", "", "g(1))", "foo(g(1))\nfoo(g(1))\n", true, false},
		{"foo($1)$0", "g(1\nx", ")", "foo(g(1))\nfoo(x)\n", true, true},
		{"foo($1)$0", "g(1\nx", "))", "foo(g(1))\nfoo(x))\n", true, false},
		{"a='$1'$0", "", "x'", "a='x'\na='x'\n", true, false},
		{"a=\"$1\"$0", "", "\\\"x\"", "a=\"\\\"x\"\na=\"\\\"x\"\n", true, false},
		{"foo($1);$0", "", "x)", "foo(x);\nfoo(x);\n", true, true},
		{"foo($1)$0", "", "x)", "foo(x))\nfoo(x))\n", false, true},
	} {
		a := completionTestApp(t, "a.js", "f\nf\n")
		g := a.EditorGroup
		moveCursor(a, 1, 1)
		g.AddCursor(0, 1)
		g.Editor.AutoClosing.SkipClosing = tc.skip
		a.insertCompletion(ui.CompletionItem{
			InsertText: tc.snippet, InsertTextFormat: lsp.InsertTextFormatSnippet,
		}, nil)
		if tc.paste != "" {
			g.PasteText(tc.paste)
		}
		surface := ui.NewRenderSurface(new(render.Renderer).NextFrame(40, 3), ui.Rect{W: 40, H: 3})
		for _, r := range tc.typed {
			g.Editor.Render(surface)
			g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, string(r), 0))
		}
		if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != tc.want || g.Editor.SnippetActive() != tc.active {
			t.Errorf("%q pasting %q and typing %q with skip=%v gave %q, active=%v", tc.snippet, tc.paste, tc.typed, tc.skip, got, g.Editor.SnippetActive())
		}
	}
}

func TestCompletionMultiCursorSnippetKeepsStopsAfterMultilinePaste(t *testing.T) {
	a := completionTestApp(t, "a.js", "f\nf\n")
	g := a.EditorGroup
	moveCursor(a, 0, 1)
	g.AddCursorBelow()
	a.insertCompletion(ui.CompletionItem{
		InsertText: "foo($1, ${2:tail})$0", InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	g.PasteText("a\nb\nc")
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", 0))
	if got := strings.Join(g.ActiveBuffer().Lines, "\n"); got != "foo(a\nb\nc, x)\nfoo(a\nb\nc, x)\n" {
		t.Fatalf("typing at the second stops gave %q", got)
	}
}

func TestCompletionEndsSnippetWhenSelectionsMerge(t *testing.T) {
	a := completionTestApp(t, "a.js", "f)ff\n")
	g := a.EditorGroup
	moveCursor(a, 0, 4)
	g.AddCursor(0, 1)
	g.AddCursor(0, 3)
	edit := utf16Edit(0, 3, 4, "${1:a}$0")
	a.insertCompletion(ui.CompletionItem{InsertTextFormat: lsp.InsertTextFormatSnippet}, &edit)
	g.PasteText("\n\nq")
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyBacktab, "", 0))
	// The last two stops merge. The first cursor must now insert before the literal ')'.
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, ")", 0))
	if got := g.ActiveBuffer().Lines[0]; got != ")))" || g.MultiCursorCount() != 2 || g.Editor.SnippetActive() {
		t.Fatalf("got %q, cursors=%d, active=%v", got, g.MultiCursorCount(), g.Editor.SnippetActive())
	}
}
