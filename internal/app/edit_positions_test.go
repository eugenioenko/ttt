package app

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/lsp"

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
					formatted := randomFormat(rnd, start.text)
					log = append(log, fmt.Sprintf("format at %d:%d %q to %q", start.line, start.col, start.text, formatted))
					if formatted == start.text {
						continue
					}
					if rnd.Intn(2) == 0 {
						last := len(e.Buf.Lines) - 1
						a.ApplyTextEdits([]lsp.TextEdit{{
							Range:   lsp.Range{End: lsp.Position{Line: last, Character: lsp.RuneToUTF16(e.Buf.Lines[last], len([]rune(e.Buf.Lines[last])))}},
							NewText: formatted,
						}})
					} else {
						a.ApplyTextEdits(lineEdits(start.text, formatted))
					}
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

// randomFormat changes only whitespace, like a formatter.
func randomFormat(rnd *rand.Rand, text string) string {
	var out []string
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		if body := strings.TrimSpace(line); body != "" {
			line = strings.Repeat("\t", rnd.Intn(3)) + strings.ReplaceAll(body, ">", " > ")
		}
		out = append(out, line)
		if i < len(lines)-1 && rnd.Intn(4) == 0 {
			out = append(out, "")
		}
	}
	return strings.Join(out, "\n") + "\n"
}

// lineEdits describes a format as gopls does, with small edits per line.
func lineEdits(old, formatted string) []lsp.TextEdit {
	from, to := strings.Split(old, "\n"), strings.Split(formatted, "\n")
	var edits []lsp.TextEdit
	j := 0
	for i, line := range from {
		blank := ""
		for j < len(to) && withoutSpace(to[j]) == "" && withoutSpace(line) != "" {
			blank += "\n"
			j++
		}
		if blank != "" {
			edits = append(edits, utf16Edit(i, 0, 0, blank))
		}
		if j >= len(to) {
			edits = append(edits, lsp.TextEdit{Range: lsp.Range{Start: lsp.Position{Line: i - 1, Character: lsp.RuneToUTF16(from[i-1], len([]rune(from[i-1])))}, End: lsp.Position{Line: i, Character: lsp.RuneToUTF16(line, len([]rune(line)))}}})
			continue
		}
		if to[j] != line {
			edits = append(edits, utf16Edit(i, 0, lsp.RuneToUTF16(line, len([]rune(line))), to[j]))
		}
		j++
	}
	if j < len(to) {
		last := len(from) - 1
		end := lsp.RuneToUTF16(from[last], len([]rune(from[last])))
		edits = append(edits, utf16Edit(last, end, end, strings.Repeat("\n", len(to)-j)))
	}
	return edits
}

func TestFormattingKeepsCursorAtItsText(t *testing.T) {
	for _, tc := range []struct{ name, text, formatted, want string }{
		{"final newline", "a\nfunc main() {}|", "a\nfunc main() {}\n", "a\nfunc main() {}x\n"},
		{"final newline and indentation", "a\n    b|", "a\n\tb\n", "a\n\tbx\n"},
		{"blank line above", "a\nb|\nc\n", "a\n\nb\nc\n", "a\n\nbx\nc\n"},
		{"blank line at the start of a line", "a\n|b\n", "a\n\nb\n", "a\n\nxb\n"},
		{"added semicolons", "a=1\nb=2|\nc=3\n", "a = 1;\nb = 2;\nc = 3;\n", "a = 1;\nb = 2;x\nc = 3;\n"},
		{"changed lines above", "a='1'\n\nb\nc|d\n", "a = \"1\";\nb\ncd\n", "a = \"1\";\nb\ncxd\n"},
		{"trailing comma and blank line", "f(\n\ta,\n\tb|\n)\ng( )\n", "\nf(\n  a,\n  b,\n)\n\ng();\n", "\nf(\n  a,\n  b,x\n)\n\ng();\n"},
		{"removed blank lines", "a\n\n\n\nb|\n", "a\n\nb\n", "a\n\nbx\n"},
		{"empty indented line", "{\n  |\n}\n", "{\n\n}\n", "{\nx\n}\n"},
	} {
		source, after, _ := strings.Cut(tc.text, "|")
		line, col := strings.Count(source, "\n"), len([]rune(source[strings.LastIndexByte(source, '\n')+1:]))
		for how, format := range map[string]func(*App){
			"whole file": func(a *App) {
				lines := a.editorBuffer().Lines
				a.ApplyTextEdits([]lsp.TextEdit{{Range: lsp.Range{End: lsp.Position{Line: len(lines) - 1, Character: len(lines[len(lines)-1])}}, NewText: tc.formatted}})
			},
			"external": func(a *App) {
				script := filepath.Join(t.TempDir(), "out")
				requireNoError(t, os.WriteFile(script, []byte(tc.formatted), 0o644))
				requireNoError(t, a.applyExternalFormatter("cat "+script, a.EditorGroup.ActiveFilePath()))
			},
		} {
			t.Run(tc.name+"/"+how, func(t *testing.T) {
				if how == "external" && runtime.GOOS == "windows" {
					t.Skip("needs cat")
				}
				a := completionTestApp(t, "a.txt", source+after)
				moveCursor(a, line, col)
				format(a)
				a.EditorGroup.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone))
				if got := strings.Join(a.editorBuffer().Lines, "\n"); strings.TrimRight(got, "\n") != strings.TrimRight(tc.want, "\n") {
					t.Fatalf("after typing: %q, want %q", got, tc.want)
				}
			})
		}
	}
}
