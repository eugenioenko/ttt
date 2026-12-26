package app

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func TestInsertCompletionExpandsSnippetTextEdit(t *testing.T) {
	a := completionTestApp(t, "a.html", "<div class\n")
	editor := a.EditorGroup.Editor
	editor.Cursor.Line = 0
	editor.Cursor.Col = 10

	a.insertCompletion(ui.CompletionItem{
		Label:            "class",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, &lsp.TextEdit{
		Range: lsp.Range{
			Start: lsp.Position{Line: 0, Character: 5},
			End:   lsp.Position{Line: 0, Character: 10},
		},
		NewText: `class="$1"`,
	})

	if got := editor.Buf.Lines[0]; got != `<div class=""` {
		t.Fatalf("buffer = %q, want %q", got, `<div class=""`)
	}
	if editor.Cursor.Line != 0 || editor.Cursor.Col != 12 {
		t.Fatalf("cursor = %d:%d, want 0:12", editor.Cursor.Line, editor.Cursor.Col)
	}
	if editor.Selection.Active {
		t.Fatal("an empty stop must not select text")
	}
}

func TestInsertCompletionExpandsSnippetInsertText(t *testing.T) {
	a := completionTestApp(t, "a.css", "\n")
	editor := a.EditorGroup.Editor

	a.insertCompletion(ui.CompletionItem{
		Label:            "align-items",
		InsertText:       "align-items: $0;",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	if got := editor.Buf.Lines[0]; got != "align-items: ;" {
		t.Fatalf("buffer = %q, want %q", got, "align-items: ;")
	}
	if editor.Cursor.Line != 0 || editor.Cursor.Col != 13 {
		t.Fatalf("cursor = %d:%d, want 0:13", editor.Cursor.Line, editor.Cursor.Col)
	}
}

func TestInsertCompletionSelectsSnippetDefault(t *testing.T) {
	a := completionTestApp(t, "a.html", "\n")
	editor := a.EditorGroup.Editor

	a.insertCompletion(ui.CompletionItem{
		Label:            "div",
		InsertText:       "${1:div}",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	if got := editor.Buf.Lines[0]; got != "div" {
		t.Fatalf("buffer = %q, want %q", got, "div")
	}
	if !editor.Selection.Active {
		t.Fatal("default text must be selected")
	}
	if editor.Selection.Anchor.Line != 0 || editor.Selection.Anchor.Col != 0 {
		t.Fatalf("anchor = %d:%d, want 0:0", editor.Selection.Anchor.Line, editor.Selection.Anchor.Col)
	}
	if editor.Cursor.Line != 0 || editor.Cursor.Col != 3 {
		t.Fatalf("cursor = %d:%d, want 0:3", editor.Cursor.Line, editor.Cursor.Col)
	}
}

func TestInsertCompletionSnippetWithNewlines(t *testing.T) {
	a := completionTestApp(t, "a.html", "\n")
	editor := a.EditorGroup.Editor

	a.insertCompletion(ui.CompletionItem{
		Label:            "div",
		InsertText:       "<div>\n  $1\n</div>",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	want := []string{"<div>", "  ", "</div>", ""}
	if len(editor.Buf.Lines) != len(want) {
		t.Fatalf("lines = %#v, want %#v", editor.Buf.Lines, want)
	}
	for i := range want {
		if editor.Buf.Lines[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, editor.Buf.Lines[i], want[i])
		}
	}
	if editor.Cursor.Line != 1 || editor.Cursor.Col != 2 {
		t.Fatalf("cursor = %d:%d, want 1:2", editor.Cursor.Line, editor.Cursor.Col)
	}
}

func TestInsertCompletionKeepsPlainTextDollar(t *testing.T) {
	a := completionTestApp(t, "a.scss", "\n")
	editor := a.EditorGroup.Editor

	a.insertCompletion(ui.CompletionItem{
		Label:            "primary",
		InsertText:       "$primary",
		InsertTextFormat: lsp.InsertTextFormatPlainText,
	}, nil)

	if got := editor.Buf.Lines[0]; got != "$primary" {
		t.Fatalf("buffer = %q, want %q", got, "$primary")
	}
	if editor.Cursor.Col != 8 {
		t.Fatalf("cursor col = %d, want 8", editor.Cursor.Col)
	}
}

func TestAcceptedSnippetTabMovesBetweenPlaceholders(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	a.insertCompletion(ui.CompletionItem{
		Label:            "call",
		InsertText:       "call(${1:a}, ${2:b})$0",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	if got := editor.Buf.Lines[0]; got != "call(a, b)" {
		t.Fatalf("buffer = %q", got)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if editor.Cursor.Col != 9 || !editor.Selection.Active || editor.Selection.Anchor.Col != 8 {
		t.Fatalf("after tab cursor/selection = %+v/%+v", editor.Cursor, editor.Selection)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if editor.SnippetActive() || editor.Cursor.Col != 10 {
		t.Fatalf("after last tab active=%v cursor=%+v", editor.SnippetActive(), editor.Cursor)
	}
}

func TestPluginEditsTransformSnippetStops(t *testing.T) {
	tests := []struct {
		name string
		edit func(a *App)
		want string
	}{
		{
			name: "insert",
			edit: func(a *App) { NewPluginEditorAPI(a).Insert(0, 0, "x") },
			want: "xfoo = xfoo",
		},
		{
			name: "insert multiline",
			edit: func(a *App) { NewPluginEditorAPI(a).Insert(0, 1, "x\ny") },
			want: "fx\nyoo = fx\nyoo",
		},
		{
			name: "replace",
			edit: func(a *App) { NewPluginEditorAPI(a).Replace(0, 0, 0, 3, "bar") },
			want: "bar = bar",
		},
		{
			name: "replace delete only",
			edit: func(a *App) { NewPluginEditorAPI(a).Replace(0, 0, 0, 3, "") },
			want: " = ",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "\n")
			editor := a.EditorGroup.Editor
			a.insertCompletion(ui.CompletionItem{
				Label:            "pair",
				InsertText:       "${1:foo} = $1",
				InsertTextFormat: lsp.InsertTextFormatSnippet,
			}, nil)
			if got := editor.Buf.Lines[0]; got != "foo = foo" {
				t.Fatalf("buffer before edit = %q", got)
			}

			tt.edit(a)

			if got := strings.TrimSuffix(strings.Join(editor.Buf.Lines, "\n"), "\n"); got != tt.want {
				t.Fatalf("buffer = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPluginReplaceKeepsSelectionOverReplacement(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	a.insertCompletion(ui.CompletionItem{
		Label:            "pair",
		InsertText:       "${1:foo} = $1",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	NewPluginEditorAPI(a).Replace(0, 0, 0, 3, "bar")
	if !editor.Selection.Active || editor.Selection.Anchor.Line != 0 || editor.Selection.Anchor.Col != 0 ||
		editor.Cursor.Line != 0 || editor.Cursor.Col != 3 {
		t.Fatalf("selection after replacement = %+v, cursor = %+v, want range 0:0..0:3",
			editor.Selection, editor.Cursor)
	}

	editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
	if got := strings.TrimSuffix(strings.Join(editor.Buf.Lines, "\n"), "\n"); got != "x = x" {
		t.Fatalf("buffer after typing over replacement = %q, want %q", got, "x = x")
	}
}

func TestPluginReplaceKeepsSelectionOverReplacementWithoutSnippet(t *testing.T) {
	tests := []struct {
		name        string
		source      string
		startLine   int
		startCol    int
		endLine     int
		endCol      int
		replacement string
		wantLine    int
		wantCol     int
		wantText    string
	}{
		{
			name:        "single line",
			source:      "foo\n",
			startLine:   0,
			startCol:    1,
			endLine:     0,
			endCol:      3,
			replacement: "bar",
			wantLine:    0,
			wantCol:     4,
			wantText:    "fx\n",
		},
		{
			name:        "multiline",
			source:      "foo\nqux\n",
			startLine:   0,
			startCol:    0,
			endLine:     1,
			endCol:      3,
			replacement: "a\nwide",
			wantLine:    1,
			wantCol:     4,
			wantText:    "x\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tt.source)
			editor := a.EditorGroup.Editor
			api := NewPluginEditorAPI(a)
			api.SetSelection(tt.startLine, tt.startCol, tt.endLine, tt.endCol)

			api.Replace(tt.startLine, tt.startCol, tt.endLine, tt.endCol, tt.replacement)

			if !editor.Selection.Active || editor.Selection.Anchor.Line != tt.startLine ||
				editor.Selection.Anchor.Col != tt.startCol ||
				editor.Cursor.Line != tt.wantLine || editor.Cursor.Col != tt.wantCol {
				t.Fatalf("selection after replacement = %+v, cursor = %+v, want anchor %d:%d and cursor %d:%d",
					editor.Selection, editor.Cursor, tt.startLine, tt.startCol, tt.wantLine, tt.wantCol)
			}
			editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
			if got := strings.Join(editor.Buf.Lines, "\n"); got != tt.wantText {
				t.Fatalf("buffer after typing over replacement = %q, want %q", got, tt.wantText)
			}
		})
	}
}

func TestPluginEditsSynchronizePeerSnippetsBeforeCallbacks(t *testing.T) {
	tests := []struct {
		name string
		edit func(*PluginEditorAPI)
		want string
	}{
		{
			name: "insert",
			edit: func(api *PluginEditorAPI) { api.Insert(0, 1, "x") },
			want: "fxoo = fxoo",
		},
		{
			name: "replace",
			edit: func(api *PluginEditorAPI) { api.Replace(0, 0, 0, 3, "bar") },
			want: "bar = bar",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "foo = foo\n")
			first := a.EditorGroup
			a.SplitEditor()
			peer := a.EditorGroup
			if first == peer {
				t.Fatal("split editor was not created")
			}
			groups := a.editorGroups()
			for _, group := range groups {
				group.RelatedGroups = func() []*ui.EditorGroupWidget { return groups }
			}
			if err := peer.OpenFile(first.ActiveFilePath()); err != nil {
				t.Fatal(err)
			}
			if first.ActiveBuffer() != peer.ActiveBuffer() {
				t.Fatal("split editors do not share the test buffer")
			}
			peer.Editor.StartSnippet([]ui.SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			})
			if !peer.Editor.SnippetActive() {
				t.Fatal("peer snippet did not start")
			}
			a.activateEditorGroup(first)
			if !peer.Editor.SnippetActive() {
				t.Fatal("peer snippet ended when switching editor groups")
			}

			callbackSawSync := false
			first.Editor.OnChange = func() {
				callbackSawSync = strings.TrimSuffix(strings.Join(first.ActiveBuffer().Lines, "\n"), "\n") == tt.want
			}
			tt.edit(NewPluginEditorAPI(a))

			got := strings.TrimSuffix(strings.Join(first.ActiveBuffer().Lines, "\n"), "\n")
			if got != tt.want {
				t.Fatalf("buffer = %q, want %q", got, tt.want)
			}
			if !callbackSawSync {
				t.Fatal("OnChange ran before peer placeholder synchronization")
			}
		})
	}
}

func TestRejectedPluginEditsFlushPeerSnippetSynchronization(t *testing.T) {
	tests := []struct {
		name string
		edit func(*PluginEditorAPI)
	}{
		{
			name: "invalid insert",
			edit: func(api *PluginEditorAPI) { api.Insert(99, 0, "x") },
		},
		{
			name: "no-op replace",
			edit: func(api *PluginEditorAPI) { api.Replace(0, 0, 0, 4, "fxoo") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "foo = foo\n")
			first := a.EditorGroup
			a.SplitEditor()
			peer := a.EditorGroup
			groups := a.editorGroups()
			for _, group := range groups {
				group.RelatedGroups = func() []*ui.EditorGroupWidget { return groups }
			}
			if err := peer.OpenFile(first.ActiveFilePath()); err != nil {
				t.Fatal(err)
			}
			peer.Editor.StartSnippet([]ui.SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			})
			a.activateEditorGroup(first)
			if !peer.Editor.ApplyPluginEdit(&undo.InsertStringCommand{Line: 0, Col: 1, Text: "x"}) {
				t.Fatal("setup edit did not change the buffer")
			}

			notifications := 0
			first.Editor.OnChange = func() { notifications++ }
			tt.edit(NewPluginEditorAPI(a))

			if got := strings.TrimSuffix(strings.Join(first.ActiveBuffer().Lines, "\n"), "\n"); got != "fxoo = fxoo" {
				t.Fatalf("buffer = %q, want %q", got, "fxoo = fxoo")
			}
			if notifications != 1 {
				t.Fatalf("OnChange notifications = %d, want 1", notifications)
			}
		})
	}
}

func TestPluginSetLineCapturesEndpointAfterPeerSnippetSync(t *testing.T) {
	a := completionTestApp(t, "a.go", "foo = foo\n")
	first := a.EditorGroup
	a.SplitEditor()
	peer := a.EditorGroup
	groups := a.editorGroups()
	for _, group := range groups {
		group.RelatedGroups = func() []*ui.EditorGroupWidget { return groups }
	}
	if err := peer.OpenFile(first.ActiveFilePath()); err != nil {
		t.Fatal(err)
	}
	peer.Editor.StartSnippet([]ui.SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})
	a.activateEditorGroup(first)
	if !peer.Editor.ApplyPluginEdit(&undo.InsertStringCommand{Line: 0, Col: 1, Text: "x"}) {
		t.Fatal("setup edit did not change the buffer")
	}
	notifications := 0
	first.Editor.OnChange = func() { notifications++ }

	NewPluginEditorAPI(a).SetLine(0, "bar")

	if got := strings.TrimSuffix(strings.Join(first.ActiveBuffer().Lines, "\n"), "\n"); got != "bar" {
		t.Fatalf("buffer = %q, want %q", got, "bar")
	}
	if notifications != 1 {
		t.Fatalf("OnChange notifications = %d, want 1", notifications)
	}
}

func TestPluginEditsRemapActiveSnippetSelection(t *testing.T) {
	tests := []struct {
		name       string
		line       string
		stops      []ui.SnippetStop
		edit       func(*PluginEditorAPI)
		wantLine   string
		anchorLine int
		anchorCol  int
		cursorLine int
		cursorCol  int
	}{
		{
			name: "insert before snippet",
			line: "foo = foo",
			stops: []ui.SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			},
			edit:      func(api *PluginEditorAPI) { api.Insert(0, 0, "long") },
			wantLine:  "longfoo = longfoo",
			anchorCol: 4,
			cursorCol: 7,
		},
		{
			name: "multiline insert before snippet",
			line: "foo = foo",
			stops: []ui.SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
			},
			edit:       func(api *PluginEditorAPI) { api.Insert(0, 0, "x\ny") },
			wantLine:   "x\nyfoo = x\nyfoo",
			anchorLine: 1,
			anchorCol:  1,
			cursorLine: 1,
			cursorCol:  4,
		},
		{
			name: "replace before snippet",
			line: "prefixfoo = foo",
			stops: []ui.SnippetStop{
				{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
				{Index: 1, StartLine: 0, StartCol: 12, EndLine: 0, EndCol: 15},
			},
			edit:      func(api *PluginEditorAPI) { api.Replace(0, 0, 0, 6, "long-prefix") },
			wantLine:  "long-prefixfoo = long-prefixfoo",
			anchorCol: 11,
			cursorCol: 14,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := completionTestApp(t, "a.go", tt.line+"\n")
			editor := a.EditorGroup.Editor
			editor.StartSnippet(tt.stops)
			first := tt.stops[0]
			editor.Selection.Start(first.StartLine, first.StartCol)
			editor.Cursor.Line, editor.Cursor.Col = first.EndLine, first.EndCol

			tt.edit(NewPluginEditorAPI(a))

			if got := strings.TrimSuffix(strings.Join(editor.Buf.Lines, "\n"), "\n"); got != tt.wantLine {
				t.Fatalf("buffer = %q, want %q", got, tt.wantLine)
			}
			if !editor.SnippetActive() || !editor.Selection.Active ||
				editor.Selection.Anchor.Line != tt.anchorLine || editor.Selection.Anchor.Col != tt.anchorCol ||
				editor.Cursor.Line != tt.cursorLine || editor.Cursor.Col != tt.cursorCol {
				t.Fatalf("snippet/cursor/selection = %v/%+v/%+v, want active/cursor %d:%d/anchor %d:%d",
					editor.SnippetActive(), editor.Cursor, editor.Selection, tt.cursorLine, tt.cursorCol, tt.anchorLine, tt.anchorCol)
			}
		})
	}
}

func TestCompletionReplacementAtSecondSnippetOccurrenceUpdatesMirror(t *testing.T) {
	a := completionTestApp(t, "a.go", "foo = foo tail\n")
	editor := a.EditorGroup.Editor
	editor.StartSnippet([]ui.SnippetStop{
		{Index: 1, StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 3},
		{Index: 1, StartLine: 0, StartCol: 6, EndLine: 0, EndCol: 9},
	})
	editor.Cursor.Line, editor.Cursor.Col = 0, 9
	editor.Selection.Clear()

	a.insertCompletion(ui.CompletionItem{
		Label:            "x",
		InsertText:       "x",
		InsertTextFormat: lsp.InsertTextFormatPlainText,
	}, nil)

	if got := editor.Buf.Lines[0]; got != "x = x tail" {
		t.Fatalf("buffer = %q, want %q", got, "x = x tail")
	}
}

func TestCompletionSnippetStopsFollowOnChangeEdits(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	api := NewPluginEditorAPI(a)
	edited := false
	editor.OnChange = func() {
		if edited {
			return
		}
		edited = true
		api.Insert(0, 0, "x")
	}

	a.insertCompletion(ui.CompletionItem{
		Label:            "call",
		InsertText:       "call(${1:a}, ${2:b})$0",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	if got := editor.Buf.Lines[0]; got != "xcall(a, b)" {
		t.Fatalf("buffer = %q", got)
	}
	if !editor.Selection.Active || editor.Selection.Anchor.Col != 6 || editor.Cursor.Col != 7 {
		t.Fatalf("before tab cursor/selection = %+v/%+v", editor.Cursor, editor.Selection)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !editor.Selection.Active || editor.Selection.Anchor.Col != 9 || editor.Cursor.Col != 10 {
		t.Fatalf("after tab cursor/selection = %+v/%+v", editor.Cursor, editor.Selection)
	}
}

func TestAcceptedSnippetStaysOnEditedBufferAfterTabSwitch(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	origTab := a.EditorGroup.ActiveTabIndex()
	origBuf := editor.Buf
	switched := false
	editor.OnChange = func() {
		if !switched {
			switched = true
			a.EditorGroup.NewFile()
		}
	}

	a.insertCompletion(ui.CompletionItem{
		Label:            "call",
		InsertText:       "call(${1:a})$0",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)

	if !switched || editor.Buf == origBuf {
		t.Fatal("completion did not switch tabs during the change listener")
	}
	if editor.SnippetActive() {
		t.Fatal("snippet session started on the new buffer")
	}
	a.EditorGroup.SwitchTab(origTab)
	editor.StartPendingSnippet()
	if editor.SnippetActive() {
		t.Fatal("pending snippet stops were not cleared after the switch")
	}
}

func TestNestedSnippetStopsFollowParentMirror(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	a.insertCompletion(ui.CompletionItem{
		Label:            "fn",
		InsertText:       "fn(${1:a}, ${1:a})",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	if got := editor.Buf.Lines[0]; got != "fn(a, a)" {
		t.Fatalf("buffer = %q", got)
	}
	editor.Selection.Clear()
	editor.Cursor.Line, editor.Cursor.Col = 0, 7
	a.insertCompletion(ui.CompletionItem{
		Label:            "g",
		InsertText:       "g(${1:x}, ${2:b})",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	if got := editor.Buf.Lines[0]; got != "fn(g(x, b), g(x, b))" {
		t.Fatalf("buffer = %q", got)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if !editor.Selection.Active || editor.Selection.Anchor.Col != 17 || editor.Cursor.Col != 18 {
		t.Fatalf("after tab cursor/selection = %+v/%+v", editor.Cursor, editor.Selection)
	}
}

func TestNestedSnippetCompletionInsidePlaceholder(t *testing.T) {
	a := completionTestApp(t, "a.go", "\n")
	editor := a.EditorGroup.Editor
	a.insertCompletion(ui.CompletionItem{
		Label:            "call",
		InsertText:       "call(${1:name})",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	a.insertCompletion(ui.CompletionItem{
		Label:            "inner",
		InsertText:       "inner(${1:foo}, ${2:bar})",
		InsertTextFormat: lsp.InsertTextFormatSnippet,
	}, nil)
	if got := editor.Buf.Lines[0]; got != "call(inner(foo, bar))" {
		t.Fatalf("buffer = %q", got)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if editor.Cursor.Col != 19 || !editor.Selection.Active || editor.Selection.Anchor.Col != 16 {
		t.Fatalf("after inner tab cursor/selection = %+v/%+v", editor.Cursor, editor.Selection)
	}
	editor.HandleEvent(tcell.NewEventKey(tcell.KeyTab, "", 0))
	if editor.SnippetActive() || editor.Cursor.Col != 20 {
		t.Fatalf("after inner finish active=%v cursor=%+v", editor.SnippetActive(), editor.Cursor)
	}
}
