package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func runFakeCompletionServer(server string) {
	codec := jsonrpc.NewCodec(os.Stdin, os.Stdout)
	items := []lsp.CompletionItem{
		{Label: "shared", Detail: server},
		{Label: "same", InsertText: server, Data: json.RawMessage("42")},
	}
	var lastText string
	var pending json.RawMessage
	var symbolURI string
	opened, changed, ready := false, false, server != "go"
	rejected := false
	for {
		msg, err := codec.Receive()
		if err != nil || server == "broken" || msg.Method == "exit" {
			return
		}
		var result any
		switch msg.Method {
		case "initialize":
			caps := map[string]any{"definitionProvider": true, "implementationProvider": true, "completionProvider": map[string]bool{"resolveProvider": true}}
			if strings.HasPrefix(server, "symbols-") {
				caps["workspaceSymbolProvider"] = true
			}
			if server == "roots" {
				var params lsp.InitializeParams
				if json.Unmarshal(msg.Params, &params) != nil {
					return
				}
				trigger := "."
				if filepath.Base(URIToPath(params.RootURI)) == "two" {
					trigger = ":"
				}
				caps["completionProvider"] = map[string]any{"triggerCharacters": []string{trigger}}
			}
			if server == "spaces" {
				caps["completionProvider"] = map[string]any{"triggerCharacters": []string{" ", "@"}}
			}
			if server == "triggers" {
				caps["completionProvider"] = map[string]any{"triggerCharacters": []string{".", ">", ":", "(", " ", "@"}}
			}
			if server == "unadvertised" || server == "rejects" {
				delete(caps, "completionProvider")
			}
			if server != "unsupported" {
				caps["referencesProvider"] = map[string]any{}
				caps["documentSymbolProvider"] = true
				caps["hoverProvider"] = true
				opts := lsp.SignatureHelpOptions{}
				if server == "extra" {
					opts.TriggerCharacters = []string{"(", ",", ":"}
					opts.RetriggerCharacters = []string{";"}
				}
				caps["signatureHelpProvider"] = opts
				caps["codeActionProvider"] = map[string]bool{"resolveProvider": true}
			}
			result = map[string]any{"capabilities": caps}
		case "textDocument/didOpen":
			opened = true
			if strings.HasPrefix(server, "symbols-") {
				var params lsp.DidOpenTextDocumentParams
				if json.Unmarshal(msg.Params, &params) != nil {
					return
				}
				symbolURI = lsp.FileURI(filepath.Join(filepath.Dir(lsp.URIToPath(params.TextDocument.URI)), "declaration.go"))
			}
		case "textDocument/didChange":
			var change lsp.DidChangeTextDocumentParams
			changed = opened && json.Unmarshal(msg.Params, &change) == nil &&
				len(change.ContentChanges) == 1 && change.ContentChanges[0].Text == "s"
			if opened && len(change.ContentChanges) == 1 {
				lastText = change.ContentChanges[0].Text
				if server == "edit" {
					lastText = strings.TrimSuffix(lastText, "\n")
				}
			}
		case "textDocument/signatureHelp":
			var params lsp.SignatureHelpParams
			if json.Unmarshal(msg.Params, &params) != nil || !recordSignatureRequest(server, lastText, params.Position) {
				return
			}
			switch server {
			case "held":
				pending = msg.ID
				_, _ = os.Stderr.WriteString("signature pending\n")
				continue
			case "empty":
				result = lsp.SignatureHelp{}
			case "null":
				result = nil
			case "blank":
				result = lsp.SignatureHelp{Signatures: []lsp.SignatureInformation{{Label: "   "}}}
			case "error":
				if codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32603, "message": "unavailable"}}) != nil {
					return
				}
				continue
			default:
				result = lsp.SignatureHelp{Signatures: []lsp.SignatureInformation{{Label: server + "(value)"}}}
			}
		case "textDocument/hover":
			if !changed {
				return
			}
			result = map[string]string{"contents": "  " + server + "  "}
		case "textDocument/rangeFormatting":
			var req lsp.DocumentRangeFormattingParams
			if json.Unmarshal(msg.Params, &req) != nil {
				return
			}
			selection := lsp.RangeToRunes([]string{lastText}, req.Range)
			text := string([]rune(lastText)[selection.Start.Character:selection.End.Character])
			result = []lsp.TextEdit{{Range: req.Range, NewText: server + "(" + text + ")"}}
		case "textDocument/formatting":
			if server == "format-error" {
				_, _ = os.Stderr.WriteString("format failed\n")
				if codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32603, "message": "format failed"}}) != nil {
					return
				}
				continue
			}
			result = []lsp.TextEdit{utf16Edit(0, 0, len(lastText), server+"("+lastText+")")}
		case "textDocument/rename":
			var req lsp.RenameParams
			if json.Unmarshal(msg.Params, &req) != nil {
				return
			}
			result = lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{req.TextDocument.URI: {utf16Edit(0, 0, len(lastText), req.NewName)}}}
		case "textDocument/codeAction":
			var req lsp.CodeActionParams
			if server == "edit" {
				if json.Unmarshal(msg.Params, &req) != nil {
					return
				}
				action := func(kind, name string) lsp.CodeAction {
					edit := utf16Edit(0, 0, len(lastText), name+"("+lastText+")")
					return lsp.CodeAction{Title: name, Kind: kind, Edit: &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{req.TextDocument.URI: {edit}}}}
				}
				result = []lsp.CodeAction{
					action("quickfix", "unrequested"),
					action("source.organizeImports", "imports"),
					action("source.organizeImports", "alternative"),
					action("source.fixAll.test", "fix"),
				}
				break
			}
			if !changed || json.Unmarshal(msg.Params, &req) != nil || len(req.Context.Diagnostics) != 1 || req.Context.Diagnostics[0].Message != server {
				return
			}
			edit := &lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{req.TextDocument.URI: {utf16Edit(0, 0, 1, server)}}}
			data, _ := json.Marshal(edit)
			result = []lsp.CodeAction{{Title: "Direct", Edit: edit}, {Title: "Fix", Data: json.RawMessage("1")}, {Title: "Deferred", Data: data}}
		case "codeAction/resolve":
			var action lsp.CodeAction
			if json.Unmarshal(msg.Params, &action) != nil {
				return
			}
			if action.Title == "Deferred" && json.Unmarshal(action.Data, &action.Edit) != nil {
				return
			}
			action.Command = &lsp.Command{Command: server}
			result = action
		case "workspace/executeCommand":
			var cmd lsp.ExecuteCommandParams
			if json.Unmarshal(msg.Params, &cmd) != nil || server != "extra" || cmd.Command != server {
				return
			}
			if len(cmd.Arguments) == 1 {
				params := map[string]any{"edit": cmd.Arguments[0]}
				if codec.Send(map[string]any{"jsonrpc": "2.0", "id": "edit", "method": "workspace/applyEdit", "params": params}) != nil {
					return
				}
				reply, err := codec.Receive()
				var applied lsp.ApplyWorkspaceEditResult
				if err != nil || json.Unmarshal(reply.Result, &applied) != nil || applied.Applied {
					return
				}
			}
		case "textDocument/references":
			var params lsp.ReferenceParams
			if !changed || json.Unmarshal(msg.Params, &params) != nil || !params.Context.IncludeDeclaration || params.Position.Character != 1 {
				return
			}
			pos := 0
			if server == "extra" {
				pos = 1
			}
			result = []lsp.Location{{URI: params.TextDocument.URI, Range: lsp.Range{Start: lsp.Position{Character: pos}}}}
		case "textDocument/implementation":
			var pos lsp.TextDocumentPositionParams
			if !changed || json.Unmarshal(msg.Params, &pos) != nil || pos.Position.Character != 1 {
				return
			}
			result = []lsp.Location{
				{URI: pos.TextDocument.URI, Range: lsp.Range{Start: lsp.Position{Character: 0}, End: lsp.Position{Character: 1}}},
				{URI: pos.TextDocument.URI, Range: lsp.Range{Start: lsp.Position{Character: 1}, End: lsp.Position{Character: 2}}},
			}
		case "textDocument/documentSymbol":
			if !changed {
				return
			}
			result = []lsp.DocumentSymbol{{Name: "parent", Kind: lsp.SKClass, Children: []lsp.DocumentSymbol{{Name: server, Kind: lsp.SKMethod}}}}
		case "textDocument/definition":
			if server == "go" {
				continue
			}
			var pos lsp.TextDocumentPositionParams
			if !changed || json.Unmarshal(msg.Params, &pos) != nil {
				return
			}
			loc := lsp.Location{URI: pos.TextDocument.URI, Range: lsp.Range{Start: pos.Position}}
			result = []lsp.Location{loc, loc, {URI: loc.URI}}
		case "textDocument/completion":
			if !changed {
				return
			}
			if server == "rejects" && !rejected {
				rejected = true
				if codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": jsonrpc.CodeMethodNotFound, "message": "unhandled method"}}) != nil {
					return
				}
				continue
			}
			if !ready {
				pending = msg.ID
				_, _ = os.Stderr.WriteString("completion pending\n")
				continue
			}
			result = items
		case "workspace/symbol":
			var params lsp.WorkspaceSymbolParams
			if !opened || json.Unmarshal(msg.Params, &params) != nil || params.Query != "DefaultAlias" {
				return
			}
			if server != "symbols-secondary" {
				pending = msg.ID
				_, _ = os.Stderr.WriteString("workspace symbols pending\n")
				continue
			}
			shared := workspaceSymbol("DefaultAliasProvider", symbolURI, lsp.Position{}, lsp.Position{})
			shared.ContainerName = "Secondary"
			result = []lsp.WorkspaceSymbol{shared, workspaceSymbol("SecondaryOnly", symbolURI, lsp.Position{Line: 1}, lsp.Position{Line: 1})}
		case "textDocument/didSave":
			if strings.HasPrefix(server, "symbols-") {
				msg.ID, pending = pending, nil
				switch server {
				case "symbols-merge":
					shared := workspaceSymbol("DefaultAliasProvider", symbolURI, lsp.Position{}, lsp.Position{})
					shared.ContainerName = "Primary"
					result = []lsp.WorkspaceSymbol{workspaceSymbol("PrimaryOnly", symbolURI, lsp.Position{Line: 2}, lsp.Position{Line: 2}), shared}
				case "symbols-error":
					if msg.HasID() && codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32603, "message": "unavailable"}}) != nil {
						return
					}
					continue
				}
				break
			}
			ready = ready || pending != nil
			msg.ID, pending = pending, nil
			if server != "held" {
				result = items
			}
		case "completionItem/resolve":
			var item lsp.CompletionItem
			if json.Unmarshal(msg.Params, &item) != nil || item.Label == "shared" {
				return
			}
			item.TextEdit = &lsp.CompletionTextEdit{NewText: server + ":" + item.InsertText + ":" + string(item.Data)}
			result = item
		}
		if msg.HasID() && codec.Send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result}) != nil {
			return
		}
	}
}

func multiCompletionApp(t *testing.T, primary string) (*App, string, <-chan struct{}) {
	t.Helper()
	exe, err := os.Executable()
	requireNoError(t, err)
	a := completionTestApp(t, "a.go", "s")
	path := a.EditorGroup.ActiveFilePath()
	langs := map[string]string{".go": "go"}
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go":    {Command: []string{exe, "fake-completion:" + primary}, Languages: langs},
		"extra": {Command: []string{exe, "fake-completion:extra"}, Languages: langs, Order: 1},
	}})
	pending := make(chan struct{})
	a.LspManager.OnEditRejected = a.postRejectedLSPEdit
	a.LspManager.OnLog = func(server, _, message string) {
		if server == "go" && (message == "completion pending" || message == "signature pending" || message == "format failed") {
			close(pending)
		}
	}
	t.Cleanup(a.LspManager.Shutdown)
	moveCursor(a, 0, 1)
	a.NotifyLSPOpen(path, "go", []string{""})
	a.NotifyLSPChange(path, "go", []string{"s"})
	return a, path, pending
}

func TestMultiLSPFilterUsesEditRange(t *testing.T) {
	lines := []string{"😀bg-r"}
	edit := &lsp.CompletionTextEdit{Range: lsp.Range{Start: lsp.Position{Character: 2}, End: lsp.Position{Character: 6}}}
	items := []lsp.CompletionItem{{Label: "bg-red-500", TextEdit: edit}, {Label: "required:", TextEdit: edit}}
	reply := completionReply{
		lines: lines, items: LspToUICompletions(items, lines),
		lspItems: []CompletionSource{{item: &items[0]}, {item: &items[1]}},
	}
	reply.setFilterPrefixes(completionTarget{start: 4}, 6, false)
	for _, prefix := range []string{"r", "re"} {
		got := completionMatches(reply.items, reply.lspItems, prefix)
		if len(got) != 1 || got[0].Label != "bg-red-500" {
			t.Fatalf("matches for bg-%s: %v", prefix, got)
		}
	}
}

func TestPrimaryLSPFilterAcceptsQuotedAndPlainItems(t *testing.T) {
	lines := []string{`  "add`}
	edit := &lsp.CompletionTextEdit{Range: lsp.Range{Start: lsp.Position{Character: 2}, End: lsp.Position{Character: 6}}}
	items := []lsp.CompletionItem{
		{Label: "additionalItems", FilterText: `"additionalItems"`, TextEdit: edit},
		{Label: "address", TextEdit: edit},
		{Label: "other", FilterText: `"other"`, TextEdit: edit},
	}
	reply := completionReply{
		lines: lines, items: LspToUICompletions(items, lines),
		lspItems: []CompletionSource{{item: &items[0]}, {item: &items[1]}, {item: &items[2]}},
	}
	reply.setFilterPrefixes(completionTarget{start: 3}, 6, true)
	for prefix, want := range map[string][]string{"add": {"additionalItems", "address"}, "addi": {"additionalItems"}, "o": {"other"}} {
		var got []string
		for _, item := range completionMatches(reply.items, reply.lspItems, prefix) {
			got = append(got, item.Label)
		}
		if !slices.Equal(got, want) {
			t.Errorf("matches for %q = %v, want %v", prefix, got, want)
		}
	}
}

func TestPrimaryLSPFilterMatchesTheWholeCSSProperty(t *testing.T) {
	lines := []string{"background-c"}
	edit := &lsp.CompletionTextEdit{Range: lsp.Range{End: lsp.Position{Character: 12}}}
	items := []lsp.CompletionItem{{Label: "color", TextEdit: edit}, {Label: "background-color", TextEdit: edit}}
	reply := completionReply{
		lines: lines, items: LspToUICompletions(items, lines),
		lspItems: []CompletionSource{{item: &items[0]}, {item: &items[1]}},
	}
	reply.setFilterPrefixes(completionTarget{start: 11}, 12, true)
	got := completionMatches(reply.items, reply.lspItems, "c")
	if len(got) != 1 || got[0].Label != "background-color" {
		t.Fatalf("matches for background-c: %v", got)
	}
}

func TestMultiLSPCompletionPrimaryFailure(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "broken")
	drain := queueTaskDelivery(t, a)
	a.RequestCompletions(path, "go", 0, 1, "")
	drain()
	popup := a.EditorGroup.Autocomplete
	if popup == nil || len(popup.Items) != 2 {
		t.Fatal("failed primary prevented specialist completions")
	}
	popup.OnSelect(popup.Items[1])
	drain()
	if got := a.EditorGroup.Editor.Buf.Lines[0]; got != "shared" {
		t.Fatalf("failed resolve lost the original insertion: %q", got)
	}
}

func TestCompletionAsksServersThatDoNotAdvertiseIt(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "unadvertised")
	drain := queueTaskDelivery(t, a)
	a.RequestCompletions(path, "go", 0, 1, "")
	drain()
	popup := a.EditorGroup.Autocomplete
	if popup == nil || !slices.ContainsFunc(popup.Items, func(i ui.CompletionItem) bool { return i.Detail == "unadvertised" }) {
		t.Fatal("completions of a server that does not advertise them are missing")
	}
}

func TestTriggerCharacterAsksOnlyTheServersThatListIt(t *testing.T) {
	a, _, _ := multiCompletionApp(t, "spaces")
	drain := queueTaskDelivery(t, a)
	for _, tc := range []struct {
		text    string
		request func()
		want    []string
	}{
		{"s ", a.TriggerAutocomplete, []string{"extra", "spaces"}},
		{"s ", a.HandleAutocompleteTrigger, []string{"spaces"}},
		{"// @", a.HandleAutocompleteTrigger, []string{"spaces"}},
		{"// @s", a.HandleAutocompleteTrigger, []string{"extra", "spaces"}},
		{"// @param ", a.HandleAutocompleteTrigger, []string{"spaces"}},
		{"// @param foo", a.HandleAutocompleteTrigger, nil},
		{"// user@", a.HandleAutocompleteTrigger, nil},
		{"// user@example", a.HandleAutocompleteTrigger, nil},
		{"s ", func() { a.ScheduleAutocomplete(); a.TriggerAutocomplete() }, []string{"extra", "spaces"}},
		{"s", a.HandleAutocompleteTrigger, []string{"extra", "spaces"}},
	} {
		a.CloseAutocomplete()
		editor := a.EditorGroup.Editor
		editor.Buf.SetLine(0, tc.text)
		moveCursor(a, 0, len(tc.text))
		if strings.HasPrefix(tc.text, "//") && !editor.Highlighter.InComment(editor.Buf, 0, editor.Cursor.Col-1) {
			t.Fatal("expected a comment")
		}
		tc.request()
		drain()
		var got []string
		for _, source := range a.LspCompletionItems {
			if name := source.item.InsertText; name != "" {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, tc.want) {
			t.Errorf("servers asked after %q = %v, want %v", tc.text, got, tc.want)
		}
	}
}

func TestCompletionStopsAskingServersThatRejectIt(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "rejects")
	drain := queueTaskDelivery(t, a)
	for range 2 {
		a.CloseAutocomplete()
		a.RequestCompletions(path, "go", 0, 1, "")
		drain()
		if popup := a.EditorGroup.Autocomplete; popup == nil || len(popup.Items) != 2 {
			t.Fatal("expected only the other server's completions")
		}
	}
}

func TestMultiLSPCompletion(t *testing.T) {
	a, path, pending := multiCompletionApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.initTaskDelivery(term.NewTcellScreenFrom(sim))
	next := func() func() { return syncFailureEvent(t, sim).(*taskDelivery).run }

	a.RequestCompletions(path, "go", 0, 1, "")
	select {
	case <-pending:
	case <-time.After(5 * time.Second):
		t.Fatal("primary did not receive the completion request")
	}
	next()()
	if !a.IsAutocompleteActive() || len(a.CompletionItems) != 2 {
		t.Fatal("specialist did not display before the primary")
	}
	a.NotifyLSPSave(path, "go", []string{"s"})
	next()()
	popup := a.EditorGroup.Autocomplete
	if popup == nil || len(popup.Items) != 3 || popup.Items[2].Label != "shared" || popup.Items[2].Detail != "go" {
		t.Fatal("expected distinct insertions and one primary-owned duplicate")
	}
	popup.OnSelect(popup.Items[popup.Selected])
	next()()
	if got := a.EditorGroup.Editor.Buf.Lines[0]; got != "extra:extra:42" {
		t.Fatalf("wrong selection, resolve provider or item: %q", got)
	}
	moveCursor(a, 0, 0)
	a.RequestCompletions(path, "go", 0, 0, "")
	first, second := next(), next()
	a.CloseAutocomplete()
	first()
	second()
	if a.IsAutocompleteActive() {
		t.Fatal("queued replies reopened the dismissed popup")
	}
}

func TestMultiRootCompletionTriggers(t *testing.T) {
	exe, err := os.Executable()
	requireNoError(t, err)
	a := buildTestApp(t, config.DefaultSettings())
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe, "fake-completion:roots"}, Languages: map[string]string{".go": "go"}, RootMarkers: []string{"go.mod"}},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	t.Cleanup(a.CloseTasks)
	t.Cleanup(a.EditorGroup.CloseAllTabs)
	dir := t.TempDir()
	for _, root := range []string{"one", "two"} {
		project := filepath.Join(dir, root)
		requireNoError(t, os.Mkdir(project, 0755))
		requireNoError(t, os.WriteFile(filepath.Join(project, "go.mod"), nil, 0600))
		path := filepath.Join(project, "file.go")
		requireNoError(t, os.WriteFile(path, nil, 0600))
		requireNoError(t, a.EditorGroup.OpenFile(path))
		a.EditorGroup.CommitActiveTab()
		a.NotifyLSPOpen(path, "go", a.editorBuffer().Lines)
		<-a.lspDocs.target(path, "go").sent
	}
	if !a.isCompletionTrigger(":") || a.isCompletionTrigger(".") {
		t.Fatal("second root did not use its own triggers")
	}
	requireNoError(t, a.EditorGroup.OpenFile(filepath.Join(dir, "one", "file.go")))
	if !a.isCompletionTrigger(".") || a.isCompletionTrigger(":") {
		t.Fatal("switching roots did not switch completion triggers")
	}
}

func TestCompletionAutoImportWhereTheWordStarts(t *testing.T) {
	a := completionTestApp(t, "a.ts", "load\n")
	moveCursor(a, 0, 4)
	a.completion.lines, a.completion.col = slices.Clone(a.EditorGroup.ActiveBuffer().Lines), 4
	item := LspToUICompletions([]lsp.CompletionItem{{
		Label:               "loadThings",
		AdditionalTextEdits: []lsp.TextEdit{{NewText: "import { loadThings } from \"./lib\";\n\n"}},
	}}, a.completion.lines)[0]
	a.insertCompletion(item, &lsp.TextEdit{
		Range:   lsp.Range{End: lsp.Position{Character: 4}},
		NewText: "loadThings",
	})
	want := []string{`import { loadThings } from "./lib";`, "", "loadThings", ""}
	if got := a.EditorGroup.ActiveBuffer().Lines; !slices.Equal(got, want) {
		t.Fatalf("lines = %q, want %q", got, want)
	}
	if line, col := a.EditorGroup.ActiveCursor(); line != 2 || col != 10 {
		t.Fatalf("cursor = %d:%d, want 2:10", line, col)
	}
}
