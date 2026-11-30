package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

func roslynArgument(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func roslynTestScreen(t *testing.T, a *App) *term.SimScreen {
	t.Helper()
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	return sim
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

func nextCodeActionResolvedResult(t *testing.T, sim *term.SimScreen) *CodeActionResolvedResult {
	t.Helper()
	select {
	case ev := <-sim.EventQ():
		interrupt, ok := ev.(*tcell.EventInterrupt)
		if !ok {
			t.Fatalf("event = %T, want interrupt", ev)
		}
		result, ok := interrupt.Data().(*CodeActionResolvedResult)
		if !ok {
			t.Fatalf("event data = %T, want CodeActionResolvedResult", interrupt.Data())
		}
		return result
	default:
		t.Fatal("resolve did not post a result")
		return nil
	}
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

func TestRoslynFixAllCodeActionResolvesSelectedScope(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"main.cs": "call();\n"})
	sim := roslynTestScreen(t, a)
	mainPath := filepath.Join(dir, "main.cs")
	requireNoError(t, a.EditorGroup.OpenFile(mainPath))
	buf := a.EditorGroup.ActiveBuffer()
	client := &roslynCodeActionClient{fixAllReply: &lsp.CodeAction{
		Title: "Fix All",
		Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
			FileURI(mainPath): {utf16Edit(0, 0, 4, "run")},
		}},
	}}
	a.lookupCodeActionClient = func(string, string) (codeActionCommandClient, error) {
		return client, nil
	}
	data := lsp.RoslynCodeActionResolveData{
		UniqueIdentifier: "Simplify call",
		FixAllFlavors:    []string{"Document", "Project"},
	}
	command := lsp.Command{
		Title:     "Fix All: Simplify call",
		Command:   lsp.RoslynCommandFixAllCodeAction,
		Arguments: []json.RawMessage{roslynArgument(t, data)},
	}

	a.executeCodeActionCommand("test-server", mainPath, command, true)
	selectWidget := roslynSelectWidget(t, a)
	if len(selectWidget.Config.Items) != 2 ||
		selectWidget.Config.Items[0].Label != "Document" || selectWidget.Config.Items[1].Label != "Project" {
		t.Fatalf("scope items = %+v, want the server's flavors", selectWidget.Config.Items)
	}

	synctest.Test(t, func(t *testing.T) {
		selectWidget.Config.OnSelect("Project")
		synctest.Wait()
		a.HandleCodeActionResolvedResult(nextCodeActionResolvedResult(t, sim))
	})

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
	sim := roslynTestScreen(t, a)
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
	a.lookupCodeActionClient = func(string, string) (codeActionCommandClient, error) {
		return client, nil
	}
	data := lsp.RoslynCodeActionResolveData{
		UniqueIdentifier:  "Refactor call",
		NestedCodeActions: []lsp.CodeAction{first, second},
	}
	command := lsp.Command{
		Title:     "Refactor call",
		Command:   lsp.RoslynCommandNestedCodeAction,
		Arguments: []json.RawMessage{roslynArgument(t, data)},
	}

	a.executeCodeActionCommand("test-server", mainPath, command, true)
	selectWidget := roslynSelectWidget(t, a)
	if len(selectWidget.Config.Items) != 2 || selectWidget.Config.Items[1].Label != "Second" {
		t.Fatalf("nested items = %+v, want both nested actions", selectWidget.Config.Items)
	}

	synctest.Test(t, func(t *testing.T) {
		selectWidget.Config.OnSelect("1")
		synctest.Wait()
		a.HandleCodeActionResolvedResult(nextCodeActionResolvedResult(t, sim))
	})

	if len(client.resolved) != 1 || client.resolved[0].Title != "Second" {
		t.Fatalf("resolved actions = %+v, want the selected nested action", client.resolved)
	}
	if got := strings.Join(buf.Lines, "\n"); got != "run();\n" {
		t.Fatalf("main.cs = %q, want the resolved nested edit applied", got)
	}
}

func TestParseRoslynCompletionComplexEditRejectsOtherCommands(t *testing.T) {
	if _, _, _, ok := lsp.ParseRoslynCompletionComplexEdit(lsp.Command{Command: "other"}); ok {
		t.Fatal("unrelated command parsed as a completion complex edit")
	}
}
