package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
)

func openFooLines(t *testing.T) *EditorGroupWidget {
	t.Helper()
	path := filepath.Join(t.TempDir(), "foo.txt")
	if err := os.WriteFile(path, []byte("one\ntwo\nfoo\nfour\nfive\nfoo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	requireNoError(t, g.OpenFile(path))
	matches, err := FindInLines(g.Editor.Buf.Lines, "foo", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	g.SetFindSearch("foo", matches, SearchOptions{})
	g.SetSearchActive(0)
	g.ClearFindHighlights()
	return g
}

func insertTwoLinesAtStart(g *EditorGroupWidget) {
	g.Editor.Cursor.Line = 0
	g.Editor.Cursor.Col = 0
	g.Editor.exec(&undo.InsertLineCommand{Idx: 0, Text: "inserted"})
	g.Editor.exec(&undo.InsertLineCommand{Idx: 0, Text: "inserted"})
}

func TestFindNextAfterEditWithFindClosedUsesCurrentMatch(t *testing.T) {
	g := openFooLines(t)
	insertTwoLinesAtStart(g)
	g.FindNext()
	line := g.Editor.Buf.Lines[g.Editor.Cursor.Line]
	if !strings.Contains(line, "foo") {
		t.Fatalf("cursor line %d %q, matches %+v", g.Editor.Cursor.Line, line, g.Editor.SearchMatches)
	}
}

func TestFindNextAfterRestoreThenEditUsesCurrentMatch(t *testing.T) {
	g := openFooLines(t)
	g.FindNext()
	insertTwoLinesAtStart(g)
	g.FindNext()
	line := g.Editor.Buf.Lines[g.Editor.Cursor.Line]
	if !strings.Contains(line, "foo") {
		t.Fatalf("cursor line %d %q, matches %+v", g.Editor.Cursor.Line, line, g.Editor.SearchMatches)
	}
}

func TestFindPrevAfterRestoreThenEditUsesCurrentMatch(t *testing.T) {
	g := openFooLines(t)
	g.FindNext()
	insertTwoLinesAtStart(g)
	g.FindPrev()
	line := g.Editor.Buf.Lines[g.Editor.Cursor.Line]
	if !strings.Contains(line, "foo") {
		t.Fatalf("cursor line %d %q, matches %+v", g.Editor.Cursor.Line, line, g.Editor.SearchMatches)
	}
}

func TestFindRescanIgnoresSupersededAndCancelledResults(t *testing.T) {
	g := openFooLines(t)
	var publish []func(FindResults, bool)
	g.OnRescanFind = func(_ string, _ SearchOptions, apply func(FindResults, bool)) { publish = append(publish, apply) }
	insertTwoLinesAtStart(g)
	g.FindNext()
	first := []FindMatch{{Line: 4}, {Line: 7}}
	publish[0](FindResults{Matches: first[:1]}, false)
	insertTwoLinesAtStart(g)
	g.FindNext()
	if len(publish) != 2 {
		t.Fatalf("changed buffer did not start a new scan: %d", len(publish))
	}
	publish[0](FindResults{Matches: first}, true)
	if len(g.Editor.SearchMatches) != 0 {
		t.Fatal("superseded results were applied")
	}
	current := []FindMatch{{Line: 6}, {Line: 9}}
	publish[1](FindResults{Matches: current[:1]}, false)
	g.CancelFindPreview()
	g.ClearFindHighlights()
	publish[1](FindResults{Matches: current}, true)
	g.FindNext()
	if len(publish) != 2 || len(g.Editor.SearchMatches) != 1 || g.Editor.Cursor.Line != 6 {
		t.Fatal("closing mid-scan did not retain only published matches")
	}
}

func TestClosedFindBackwardTargetSurvivesFinalShorterBatch(t *testing.T) {
	g := openFooLines(t)
	g.Editor.Buf.SetText(strings.Repeat("foo\n", 6))
	matches, _ := FindInLines(g.Editor.Buf.Lines, "foo", SearchOptions{})
	g.SetFindSearch("foo", matches, SearchOptions{})
	g.SetSearchActive(5)
	g.Editor.exec(&undo.DeleteSelectionCommand{StartLine: 4, EndLine: 6})
	var publish func(FindResults, bool)
	g.OnRescanFind = func(_ string, _ SearchOptions, apply func(FindResults, bool)) { publish = apply }
	g.FindPrev()
	publish(FindResults{Matches: matches[:2]}, false)
	g.FindPrev()
	publish(FindResults{Matches: matches[:4]}, true)
	if g.Editor.SearchActive != 3 || g.Editor.Cursor.Line != 3 {
		t.Fatalf("final backward target = %d:%d", g.Editor.SearchActive, g.Editor.Cursor.Line)
	}
}
