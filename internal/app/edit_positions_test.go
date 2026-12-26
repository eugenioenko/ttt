package app

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"

	"github.com/gdamore/tcell/v3"
)

func withoutSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

type editState struct {
	text      string
	line, col int
}

func (s editState) around() (before, after string) {
	lines := strings.Split(s.text, "\n")
	line := []rune(lines[s.line])
	before = strings.Join(append(slices.Clone(lines[:s.line]), string(line[:s.col])), "\n")
	return before, strings.TrimPrefix(s.text, before)
}

// Random typing, completion, formatting and undo must never touch text away
// from the edit, and the next key must land where the user left the cursor.
func TestRandomEditsKeepTextAndCursor(t *testing.T) {
	for seed := range int64(300) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rnd := rand.New(rand.NewSource(seed))
			source := []string{
				"package a\nfunc 日本(value, value1 int) int {\n    return (value)+1\n\n}",
				"package a\nfunc f(value int) {\n  if value>1 {\n      return\n  }\n}\n",
				"a😀 b\n\n\n  value(c)\n",
			}[rnd.Intn(3)]
			a := completionTestApp(t, "a.go", source)
			e := a.EditorGroup.Editor
			state := func() editState {
				return editState{strings.Join(e.Buf.Lines, "\n"), e.Cursor.Line, e.Cursor.Col}
			}
			press := func(k tcell.Key, s string) {
				a.EditorGroup.HandleEvent(tcell.NewEventKey(k, s, tcell.ModNone))
				a.FlushEditorOnChange()
				a.RefreshAutocomplete()
			}
			var log []string
			fail := func(format string, args ...any) {
				t.Helper()
				t.Fatalf("%s\nsteps:\n%s", fmt.Sprintf(format, args...), strings.Join(log, "\n"))
			}
			undoRedo := func(before editState) {
				after := state()
				a.EditorGroup.Undo()
				if got := state(); got != before {
					fail("undo = %+v, want %+v", got, before)
				}
				a.EditorGroup.Redo()
				if got := state(); got != after {
					fail("redo = %+v, want %+v", got, after)
				}
			}
			for range 12 {
				line := rnd.Intn(len(e.Buf.Lines))
				moveCursor(a, line, rnd.Intn(len([]rune(e.Buf.Lines[line]))+1))
				start := state()
				before, after := start.around()
				switch rnd.Intn(3) {
				case 0:
					log = append(log, fmt.Sprintf("complete at %d:%d in %q", start.line, start.col, start.text))
					press(tcell.KeyRune, "v")
					press(tcell.KeyRune, "a")
					_, identStart, col := a.identStart()
					suffix := 0
					if rnd.Intn(2) == 0 {
						for _, r := range []rune(e.Buf.Lines[line])[col:] {
							if !isIdentRune(r) {
								break
							}
							suffix++
						}
					}
					units := func(col int) int { return lsp.RuneToUTF16(e.Buf.Lines[line], col) }
					items := []lsp.CompletionItem{{Label: "value2", FilterText: a.currentPrefix() + "lue2",
						TextEdit: &lsp.CompletionTextEdit{Range: utf16Edit(line, units(identStart), units(col+suffix), "").Range, NewText: "value2"}}}
					if rnd.Intn(2) == 0 {
						items[0].AdditionalTextEdits = []lsp.TextEdit{utf16Edit(0, 0, 0, "import x\n")}
					}
					lines := slices.Clone(e.Buf.Lines)
					a.applyCompletionReply(a.currentCompletionTarget(), completionReply{
						items: LspToUICompletions(items, lines), lspItems: []CompletionSource{{item: &items[0]}}, lines: lines, col: col,
					})
					if !a.IsAutocompleteActive() {
						fail("no suggestions")
					}
					switch rnd.Intn(3) {
					case 0:
						press(tcell.KeyBackspace2, "")
					case 1:
						press(tcell.KeyRune, "l")
					}
					accepted := state()
					press(tcell.KeyTab, "")
					ident := []rune(before)
					for len(ident) > 0 && isIdentRune(ident[len(ident)-1]) {
						ident = ident[:len(ident)-1]
					}
					want := string(ident) + "value2" + string([]rune(after)[suffix:])
					if len(items[0].AdditionalTextEdits) > 0 {
						want = "import x\n" + want
					}
					got := state()
					if got.text != want {
						fail("accepted = %q, want %q", got.text, want)
					}
					if left, _ := got.around(); !strings.HasSuffix(left, "value2") {
						fail("cursor after accepting is behind %q", left)
					}
					undoRedo(accepted)
				default:
					edits, formatted := randomFormat(rnd, e.Buf.Lines)
					log = append(log, fmt.Sprintf("format at %d:%d %q to %q", start.line, start.col, start.text, formatted))
					if formatted == start.text {
						continue
					}
					a.ApplyTextEdits(edits)
					got := state()
					if got.text != formatted {
						fail("formatted = %q, want %q", got.text, formatted)
					}
					left, _ := got.around()
					if withoutSpace(left) != withoutSpace(before) {
						fail("cursor behind %q, want it behind %q", left, before)
					}
					if atLineEnd := after == "" || after[0] == '\n'; atLineEnd && withoutSpace(before[strings.LastIndexByte(before, '\n')+1:]) != "" &&
						!strings.HasSuffix(before, " ") && !strings.HasSuffix(left, before[len(before)-1:]) {
						fail("cursor left the end of its line: %q, was %q", left, before)
					}
					undoRedo(start)
					press(tcell.KeyRune, "x")
					if next := state().text; next != left+"x"+strings.TrimPrefix(formatted, left) {
						fail("typed after formatting: %q", next)
					}
				}
			}
		})
	}
}

// randomFormat changes indentation, blank lines and the final newline.
func randomFormat(rnd *rand.Rand, lines []string) (edits []lsp.TextEdit, formatted string) {
	var out []string
	for i, line := range lines {
		if body := strings.TrimLeft(line, " \t"); body != "" {
			if i > 0 && rnd.Intn(4) == 0 {
				edits = append(edits, utf16Edit(i, 0, 0, "\n"))
				out = append(out, "")
			}
			indent := strings.Repeat("\t", rnd.Intn(3))
			edits = append(edits, utf16Edit(i, 0, len(line)-len(body), indent))
			line = indent + body
		}
		out = append(out, line)
	}
	if last := len(lines) - 1; lines[last] != "" {
		end := lsp.RuneToUTF16(lines[last], len([]rune(lines[last])))
		edits = append(edits, utf16Edit(last, end, end, "\n"))
		out = append(out, "")
	}
	return edits, strings.Join(out, "\n")
}

func TestCompletionCursorFollowsNewlineInsertedBeforeIt(t *testing.T) {
	a := completionTestApp(t, "a.go", "x fn\n")
	moveCursor(a, 0, 4)
	edit := utf16Edit(0, 2, 4, "call")
	item := ui.CompletionItem{AdditionalEdits: []ui.AdditionalEdit{{StartCol: 2, EndCol: 2, NewText: "\n"}}}
	if !a.applyCompletionEdit(item, &edit, false, -1) {
		t.Fatal("completion was rejected")
	}
	e := a.EditorGroup.Editor
	if e.Buf.Lines[1] != "call" || e.Cursor.Line != 1 || e.Cursor.Col != 4 {
		t.Fatalf("got %q with cursor %d:%d, want call with cursor 1:4", e.Buf.Lines, e.Cursor.Line, e.Cursor.Col)
	}
}
