package app

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func rangeEdit(startLine, startCol, endLine, endCol int, text string) lsp.TextEdit {
	return lsp.TextEdit{Range: lsp.Range{
		Start: lsp.Position{Line: startLine, Character: startCol},
		End:   lsp.Position{Line: endLine, Character: endCol},
	}, NewText: text}
}

func TestLSPFormattingKeepsCursorInsideReplacedBlocks(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		edits               []lsp.TextEdit
	}{
		{
			"one-line rule", ".card{color:red;background:green;}|\n", ".card {\n  color: red;\n  background: green;\n}|\n",
			[]lsp.TextEdit{rangeEdit(0, 0, 1, 0, ".card {\n  color: red;\n  background: green;\n}\n")},
		},
		{
			"cursor in a value", ".card{color:re|d;}\n", ".card {\n  color: re|d;\n}\n",
			[]lsp.TextEdit{rangeEdit(0, 0, 1, 0, ".card {\n  color: red;\n}\n")},
		},
		{
			"block below the start", "日本\n<p><b>x|</b></p>\n", "日本\n<p>\n  <b>x|</b>\n</p>\n",
			[]lsp.TextEdit{rangeEdit(1, 0, 1, 15, "<p>\n  <b>x</b>\n</p>")},
		},
		{
			"replacement past the end", "a{b:c}|", "a {\n  b: c\n}|\n",
			[]lsp.TextEdit{rangeEdit(0, 0, 9, 0, "a {\n  b: c\n}\n")},
		},
		{
			"windows line endings", "a{b:c}|\nd\n", "a {\n  b: c\n}|\nd\n",
			[]lsp.TextEdit{rangeEdit(0, 0, 1, 0, "a {\r\n  b: c\r\n}\r\n")},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := strings.Replace(tc.before, "|", "", 1)
			a := formatterTestApp(t, before)
			opened := slices.Clone(a.EditorGroup.Editor.Buf.Lines)
			head := strings.Split(tc.before[:strings.Index(tc.before, "|")], "\n")
			moveCursor(a, len(head)-1, len([]rune(head[len(head)-1])))
			a.applyLSPFormatting(tc.edits)
			e := a.EditorGroup.Editor
			if got, want := strings.Join(e.Buf.Lines, "\n"), strings.Replace(tc.after, "|", "", 1); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			head = strings.Split(tc.after[:strings.Index(tc.after, "|")], "\n")
			if line, col := len(head)-1, len([]rune(head[len(head)-1])); e.Cursor.Line != line || e.Cursor.Col != col {
				t.Errorf("cursor at %d:%d, want %d:%d", e.Cursor.Line, e.Cursor.Col, line, col)
			}
			a.EditorGroup.Undo()
			if !slices.Equal(e.Buf.Lines, opened) {
				t.Fatalf("undo gave %q, want %q", e.Buf.Lines, opened)
			}
		})
	}
}

func TestLSPFormattingProducesTheServersText(t *testing.T) {
	a := formatterTestApp(t, "")
	e := a.EditorGroup.Editor
	for seed := range int64(300) {
		rnd := rand.New(rand.NewSource(seed))
		text := func(n int) string {
			var s strings.Builder
			for range rnd.Intn(n) {
				s.WriteString([]string{"a", "b", " ", "\t", "\n", "日", "😀", "x := 1\n"}[rnd.Intn(8)])
			}
			return s.String()
		}
		original := text(60)
		runes := []rune(original)
		cuts := make([]int, 2+rnd.Intn(7))
		for i := range cuts {
			cuts[i] = rnd.Intn(len(runes) + 1)
		}
		slices.Sort(cuts)
		cuts = slices.Compact(cuts)
		var edits []lsp.TextEdit
		want, last := "", 0
		for i := 0; i+1 < len(cuts); i++ {
			if rnd.Intn(3) == 0 {
				continue
			}
			added := text(20)
			position := func(at int) lsp.Position {
				before := string(runes[:at])
				line := before[strings.LastIndexByte(before, '\n')+1:]
				return lsp.Position{Line: strings.Count(before, "\n"), Character: lsp.RuneToUTF16(line, len([]rune(line)))}
			}
			edits = append(edits, lsp.TextEdit{Range: lsp.Range{Start: position(cuts[i]), End: position(cuts[i+1])}, NewText: added})
			want += string(runes[last:cuts[i]]) + added
			last = cuts[i+1]
		}
		want += string(runes[last:])
		rnd.Shuffle(len(edits), func(i, j int) { edits[i], edits[j] = edits[j], edits[i] })
		e.Buf.Lines = strings.Split(original, "\n")
		a.applyLSPFormatting(edits)
		if got := strings.Join(e.Buf.Lines, "\n"); got != want {
			t.Fatalf("seed %d: %q with %+v gave %q, want %q", seed, original, edits, got, want)
		}
	}
}

func TestLSPFormattingKeepsTheOrderOfTouchingEdits(t *testing.T) {
	replace, insert := rangeEdit(0, 0, 0, 1, "ac"), rangeEdit(0, 1, 0, 1, "X")
	for _, edits := range [][]lsp.TextEdit{{replace, insert}, {insert, replace}} {
		a := formatterTestApp(t, "ab\n")
		a.applyLSPFormatting(edits)
		if got := a.EditorGroup.Editor.Buf.Lines[0]; got != "acXb" {
			t.Errorf("got %q, want %q", got, "acXb")
		}
	}
}
