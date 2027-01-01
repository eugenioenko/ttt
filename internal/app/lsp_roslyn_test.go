package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func roslynArgument(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func roslynSelectWidget(t *testing.T, a *App) *widgets.SelectWidget {
	t.Helper()
	overlay, ok := a.Root.TopOverlayWidget().(*ui.WidgetAdapter)
	if !ok {
		t.Fatal("expected a select dialog")
	}
	dialog, ok := overlay.W.(*widgets.DialogWidget)
	if !ok {
		t.Fatalf("overlay = %T, want dialog", overlay.W)
	}
	selectWidget, ok := dialog.Content.(*widgets.SelectWidget)
	if !ok {
		t.Fatalf("dialog content = %T, want select widget", dialog.Content)
	}
	return selectWidget
}

type roslynCodeActionClient struct {
	fixAllTitle  string
	fixAllData   json.RawMessage
	fixAllScope  string
	resolved     []lsp.CodeAction
	resolveReply *lsp.CodeAction
	fixAllReply  *lsp.CodeAction
}

func (c *roslynCodeActionClient) ExecuteCommand(string, []json.RawMessage) error {
	return nil
}

func (c *roslynCodeActionClient) ResolveCodeAction(action lsp.CodeAction) (*lsp.CodeAction, error) {
	c.resolved = append(c.resolved, action)
	return c.resolveReply, nil
}

func (c *roslynCodeActionClient) ResolveFixAllCodeAction(title string, data json.RawMessage, scope string) (*lsp.CodeAction, error) {
	c.fixAllTitle, c.fixAllData, c.fixAllScope = title, data, scope
	return c.fixAllReply, nil
}

func TestCompletionComplexEditAppliesCommandEditAndCaret(t *testing.T) {
	a := completionTestApp(t, "a.cs", "publi\n")
	moveCursor(a, 0, 5)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 0, Character: 5}},
				NewText: "public void Speak() {}",
			}),
			roslynArgument(t, false),
			roslynArgument(t, 13),
		},
	}
	if !a.applyCompletionCommand(ui.CompletionItem{Label: "Speak()"}, &command) {
		t.Fatal("completionComplexEdit command was not handled")
	}
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "public void Speak() {}" {
		t.Fatalf("line = %q, want the command's edit", got)
	}
	if line, col := a.EditorGroup.Editor.Cursor.Line, a.EditorGroup.Editor.Cursor.Col; line != 0 || col != 13 {
		t.Fatalf("cursor = %d:%d, want the command's UTF-16 offset 0:13", line, col)
	}
}

func TestCompletionComplexEditUsesExactRange(t *testing.T) {
	a := completionTestApp(t, "a.cs", "one\ntwo\nthree\n")
	moveCursor(a, 1, 0)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{Line: 0, Character: 1}, End: lsp.Position{Line: 2, Character: 3}},
				NewText: "X",
			}),
			roslynArgument(t, false),
			roslynArgument(t, -1),
		},
	}
	if !a.applyCompletionCommand(ui.CompletionItem{Label: "Speak()"}, &command) {
		t.Fatal("completionComplexEdit command was not handled")
	}
	if got := strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n"); got != "oXee\n" {
		t.Fatalf("buffer = %q, want the command's multi-line range replaced", got)
	}
}

func TestCompletionComplexEditExtendsStaleRangeToCursor(t *testing.T) {
	a := completionTestApp(t, "a.cs", "publi\n")
	moveCursor(a, 0, 5)
	a.completion.lines = []string{"publ"}

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 0, Character: 4}},
				NewText: "public",
			}),
			roslynArgument(t, false),
			roslynArgument(t, -1),
		},
	}
	if !a.applyCompletionCommand(ui.CompletionItem{Label: "public"}, &command) {
		t.Fatal("completionComplexEdit command was not handled")
	}
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "public" {
		t.Fatalf("line = %q, want the command's edit through the text typed after the request", got)
	}
}

func TestCompletionComplexEditRejectsEndpointPastUTF16Length(t *testing.T) {
	a := completionTestApp(t, "a.cs", "😀x\n")
	moveCursor(a, 0, 2)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 0, Character: 4}},
				NewText: "done",
			}),
			roslynArgument(t, false),
			roslynArgument(t, -1),
		},
	}
	if a.applyCompletionCommand(ui.CompletionItem{Label: "done"}, &command) {
		t.Fatal("completionComplexEdit accepted an endpoint past the line's UTF-16 length")
	}
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "😀x" {
		t.Fatalf("line = %q, want the buffer unchanged", got)
	}
}

func TestCompletionComplexEditConvertsUTF16Endpoint(t *testing.T) {
	a := completionTestApp(t, "a.cs", "😀x\n")
	moveCursor(a, 0, 2)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 0, Character: 3}},
				NewText: "done",
			}),
			roslynArgument(t, false),
			roslynArgument(t, -1),
		},
	}
	if !a.applyCompletionCommand(ui.CompletionItem{Label: "done"}, &command) {
		t.Fatal("completionComplexEdit rejected an endpoint at the line's UTF-16 length")
	}
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "done" {
		t.Fatalf("line = %q, want the whole line replaced", got)
	}
}

func TestCompletionComplexEditFailsWhenRangeDoesNotFit(t *testing.T) {
	a := completionTestApp(t, "a.cs", "publi\n")
	moveCursor(a, 0, 5)
	a.completion.lines = append([]string(nil), a.EditorGroup.ActiveBuffer().Lines...)

	command := lsp.Command{
		Command: lsp.RoslynCommandCompletionComplexEdit,
		Arguments: []json.RawMessage{
			roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
			roslynArgument(t, lsp.TextEdit{
				Range:   lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 3, Character: 0}},
				NewText: "public void Speak() {}",
			}),
			roslynArgument(t, false),
			roslynArgument(t, -1),
		},
	}
	if a.applyCompletionCommand(ui.CompletionItem{Label: "Speak()"}, &command) {
		t.Fatal("completionComplexEdit reported success for an out-of-bounds range")
	}
	if got := a.EditorGroup.ActiveBuffer().Lines[0]; got != "publi" {
		t.Fatalf("line = %q, want the buffer unchanged", got)
	}
}

func testActionSource(a *App, path string, client codeActionCommandClient) *CodeActionsResult {
	buf := a.editorBufferForPath(path)
	return &CodeActionsResult{Path: path, Buffer: buf, Version: buf.Version(), OpenBuffers: a.snapshotCodeActionBuffers(), client: client}
}

func TestRoslynFixAllCodeActionResolvesSelectedScope(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"main.cs": "call();\n"})
	mainPath := filepath.Join(dir, "main.cs")
	requireNoError(t, a.EditorGroup.OpenFile(mainPath))
	buf := a.EditorGroup.ActiveBuffer()
	client := &roslynCodeActionClient{fixAllReply: &lsp.CodeAction{
		Title: "Fix All",
		Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
			FileURI(mainPath): {utf16Edit(0, 0, 4, "run")},
		}},
	}}
	data := lsp.RoslynCodeActionResolveData{
		UniqueIdentifier: "Simplify call",
		FixAllFlavors:    []string{"Document", "Project"},
	}
	command := lsp.Command{
		Title:     "Fix All: Simplify call",
		Command:   lsp.RoslynCommandFixAllCodeAction,
		Arguments: []json.RawMessage{roslynArgument(t, data)},
	}

	a.executeCodeActionCommand(testActionSource(a, mainPath, client), command, true)
	selectWidget := roslynSelectWidget(t, a)
	if len(selectWidget.Config.Items) != 2 ||
		selectWidget.Config.Items[0].Label != "Document" || selectWidget.Config.Items[1].Label != "Project" {
		t.Fatalf("scope items = %+v, want the server's flavors", selectWidget.Config.Items)
	}

	selectWidget.Config.OnSelect("Project")

	if client.fixAllScope != "Project" || client.fixAllTitle != command.Title {
		t.Fatalf("resolve request = (%q, %q), want the selected scope and action title", client.fixAllTitle, client.fixAllScope)
	}
	if string(client.fixAllData) != string(command.Arguments[0]) {
		t.Fatalf("resolve data = %s, want the command's data", client.fixAllData)
	}
	if got := strings.Join(buf.Lines, "\n"); got != "run();\n" {
		t.Fatalf("main.cs = %q, want the resolved fix-all edit applied", got)
	}
	if a.Status.Notification != "Code action applied" {
		t.Fatalf("notification = %q, want the applied confirmation", a.Status.Notification)
	}
}

func TestRoslynNestedCodeActionResolvesSelectedAction(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"main.cs": "call();\n"})
	mainPath := filepath.Join(dir, "main.cs")
	requireNoError(t, a.EditorGroup.OpenFile(mainPath))
	buf := a.EditorGroup.ActiveBuffer()

	first := lsp.CodeAction{Title: "First", Data: json.RawMessage(`{"UniqueIdentifier":"First"}`)}
	second := lsp.CodeAction{Title: "Second", Data: json.RawMessage(`{"UniqueIdentifier":"Second"}`)}
	client := &roslynCodeActionClient{resolveReply: &lsp.CodeAction{
		Title: "Second",
		Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
			FileURI(mainPath): {utf16Edit(0, 0, 4, "run")},
		}},
	}}
	data := lsp.RoslynCodeActionResolveData{
		UniqueIdentifier:  "Refactor call",
		NestedCodeActions: []lsp.CodeAction{first, second},
	}
	command := lsp.Command{
		Title:     "Refactor call",
		Command:   lsp.RoslynCommandNestedCodeAction,
		Arguments: []json.RawMessage{roslynArgument(t, data)},
	}

	a.executeCodeActionCommand(testActionSource(a, mainPath, client), command, true)
	selectWidget := roslynSelectWidget(t, a)
	if len(selectWidget.Config.Items) != 2 || selectWidget.Config.Items[1].Label != "Second" {
		t.Fatalf("nested items = %+v, want both nested actions", selectWidget.Config.Items)
	}

	selectWidget.Config.OnSelect("1")

	if len(client.resolved) != 1 || client.resolved[0].Title != "Second" {
		t.Fatalf("resolved actions = %+v, want the selected nested action", client.resolved)
	}
	if got := strings.Join(buf.Lines, "\n"); got != "run();\n" {
		t.Fatalf("main.cs = %q, want the resolved nested edit applied", got)
	}
}

func TestRoslynResolvedCommandDroppedForInactivePath(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"first.cs": "call();\n", "second.cs": "call();\n"})
	first := filepath.Join(dir, "first.cs")
	second := filepath.Join(dir, "second.cs")
	requireNoError(t, a.EditorGroup.OpenFile(first))
	source := testActionSource(a, first, &roslynCodeActionClient{})
	requireNoError(t, a.EditorGroup.OpenFile(second))

	command := lsp.Command{
		Title:   "Refactor call",
		Command: lsp.RoslynCommandNestedCodeAction,
		Arguments: []json.RawMessage{roslynArgument(t, lsp.RoslynCodeActionResolveData{
			UniqueIdentifier:  "Refactor call",
			NestedCodeActions: []lsp.CodeAction{{Title: "First"}, {Title: "Second"}},
		})},
	}
	a.applyResolvedCodeAction(source, lsp.CodeAction{Command: &command}, true)

	if a.Root.HasModalOverlay() {
		t.Fatal("a resolved command for a file that is no longer active opened its UI")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != second {
		t.Fatalf("active file = %q, want the current file untouched", got)
	}
}

func TestRoslynResolveCancelsDeliveryAfterShutdown(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"main.cs": "call();\n"})
	mainPath := filepath.Join(dir, "main.cs")
	requireNoError(t, a.EditorGroup.OpenFile(mainPath))
	buf := a.EditorGroup.ActiveBuffer()

	var work, delivery func()
	a.tasks.post = func(fn func()) error {
		delivery = fn
		return nil
	}
	a.roslynResolve = NewTask[*lsp.CodeAction](a, asynctask.TaskOptions{Run: func(fn func()) { work = fn }})
	client := &roslynCodeActionClient{resolveReply: &lsp.CodeAction{
		Title: "Second",
		Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
			FileURI(mainPath): {utf16Edit(0, 0, 4, "run")},
		}},
	}}

	a.resolveCodeAction(testActionSource(a, mainPath, client), lsp.CodeAction{Title: "Second", Data: json.RawMessage(`{"UniqueIdentifier":"Second"}`)}, true)
	if work == nil {
		t.Fatal("resolve did not schedule work through the app's task owner")
	}
	work()
	if delivery == nil {
		t.Fatal("resolve did not deliver through the app's task owner")
	}
	a.CloseTasks()
	delivery()
	if got := strings.Join(buf.Lines, "\n"); got != "call();\n" {
		t.Fatalf("main.cs = %q, want the result dropped after shutdown", got)
	}
}

func TestParseRoslynCompletionComplexEditRejectsOtherCommands(t *testing.T) {
	if _, _, _, ok := lsp.ParseRoslynCompletionComplexEdit(lsp.Command{Command: "other"}); ok {
		t.Fatal("unrelated command parsed as a completion complex edit")
	}
}

func TestRoslynRedoUsesOffsetInsteadOfSnippetSelection(t *testing.T) {
	a := completionTestApp(t, "a.cs", "fn\n")
	moveCursor(a, 0, 2)
	cmd := lsp.Command{Command: lsp.RoslynCommandCompletionComplexEdit, Arguments: []json.RawMessage{
		roslynArgument(t, lsp.TextDocumentIdentifier{URI: FileURI(a.EditorGroup.ActiveFilePath())}),
		roslynArgument(t, utf16Edit(0, 0, 2, "call(${1:x})")),
		roslynArgument(t, true), roslynArgument(t, 7),
	}}
	if !a.applyCompletionCommand(ui.CompletionItem{Label: "call"}, &cmd) {
		t.Fatal("complex edit failed")
	}
	a.EditorGroup.Undo()
	a.EditorGroup.Redo()
	e := a.EditorGroup.Editor
	if e.Selection.Active || e.Cursor.Line != 0 || e.Cursor.Col != 7 {
		t.Fatalf("redo cursor/selection = %+v/%+v", e.Cursor, e.Selection)
	}
}
