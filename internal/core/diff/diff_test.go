package diff

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

const sampleDiff = `diff --git a/main.go b/main.go
index abc1234..def5678 100644
--- a/main.go
+++ b/main.go
@@ -1,5 +1,5 @@
 package main

-import "fmt"
+import "log"

 func main() {
@@ -10,3 +10,4 @@
 	x := 1
-	y := 2
+	y := 3
+	z := 4
`

func TestParseHunkCount(t *testing.T) {
	fd := Parse(sampleDiff)
	if len(fd.Hunks) != 2 {
		t.Fatalf("expected 2 hunks, got %d", len(fd.Hunks))
	}
}

func TestParseContextLines(t *testing.T) {
	fd := Parse(sampleDiff)
	h := fd.Hunks[0]
	if h.Lines[0].Left.Kind != Context {
		t.Errorf("first line should be context, got %d", h.Lines[0].Left.Kind)
	}
	if h.Lines[0].Left.Text != "package main" {
		t.Errorf("expected 'package main', got %q", h.Lines[0].Left.Text)
	}
}

func TestParseDeletedAdded(t *testing.T) {
	fd := Parse(sampleDiff)
	h := fd.Hunks[0]
	// Line at index 2 should be the change: -import "fmt" / +import "log"
	found := false
	for _, dl := range h.Lines {
		if dl.Left.Kind == Deleted && dl.Right.Kind == Added {
			if dl.Left.Text == `import "fmt"` && dl.Right.Text == `import "log"` {
				found = true
			}
		}
	}
	if !found {
		t.Error("expected paired delete/add for import line")
	}
}

func TestParseUnmatchedAdd(t *testing.T) {
	fd := Parse(sampleDiff)
	h := fd.Hunks[1]
	// Second hunk has 1 delete and 2 adds, so last row should have blank left
	found := false
	for _, dl := range h.Lines {
		if dl.Left.Kind == Blank && dl.Right.Kind == Added {
			if dl.Right.Text == "\tz := 4" {
				found = true
			}
		}
	}
	if !found {
		t.Error("expected unmatched add line for z := 4")
	}
}

func TestAllLines(t *testing.T) {
	fd := Parse(sampleDiff)
	all := fd.AllLines()
	if len(all) == 0 {
		t.Fatal("AllLines returned empty")
	}
	// Should have lines from both hunks plus a separator
	hunk1Lines := len(fd.Hunks[0].Lines)
	hunk2Lines := len(fd.Hunks[1].Lines)
	expected := hunk1Lines + 1 + hunk2Lines // +1 for separator
	if len(all) != expected {
		t.Errorf("expected %d all lines, got %d", expected, len(all))
	}
}

func TestParseEmpty(t *testing.T) {
	fd := Parse("")
	if len(fd.Hunks) != 0 {
		t.Errorf("expected 0 hunks for empty input, got %d", len(fd.Hunks))
	}
}

func TestGenerate(t *testing.T) {
	old := []string{"a", "b", "c", "d"}
	new := []string{"a", "x", "c", "d"}
	result := Generate(old, new, "test.txt")
	if result == "" {
		t.Fatal("expected non-empty diff")
	}

	fd := Parse(result)
	if len(fd.Hunks) == 0 {
		t.Fatal("expected at least 1 hunk")
	}

	foundDel := false
	foundAdd := false
	for _, h := range fd.Hunks {
		for _, dl := range h.Lines {
			if dl.Left.Kind == Deleted && dl.Left.Text == "b" {
				foundDel = true
			}
			if dl.Right.Kind == Added && dl.Right.Text == "x" {
				foundAdd = true
			}
		}
	}
	if !foundDel {
		t.Error("expected deleted line 'b'")
	}
	if !foundAdd {
		t.Error("expected added line 'x'")
	}
}

func TestGenerateIdentical(t *testing.T) {
	lines := []string{"a", "b", "c"}
	result := Generate(lines, lines, "test.txt")
	if result != "" {
		t.Errorf("expected empty diff for identical files, got: %s", result)
	}
}

func TestGenerateAddition(t *testing.T) {
	old := []string{"a", "c"}
	new := []string{"a", "b", "c"}
	result := Generate(old, new, "test.txt")
	fd := Parse(result)

	foundAdd := false
	for _, h := range fd.Hunks {
		for _, dl := range h.Lines {
			if dl.Right.Kind == Added && dl.Right.Text == "b" {
				foundAdd = true
			}
		}
	}
	if !foundAdd {
		t.Error("expected added line 'b'")
	}
}

func TestGenerateContextPreservesGenerateOutput(t *testing.T) {
	oldLines := []string{"zero", "old", "two", "three"}
	newLines := []string{"zero", "new", "two", "three", "four"}
	got, err := GenerateContext(context.Background(), oldLines, newLines, "test.txt")
	if err != nil {
		t.Fatal(err)
	}
	if want := Generate(oldLines, newLines, "test.txt"); got != want {
		t.Fatalf("GenerateContext output differs from compatibility API:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFullDiffLines(t *testing.T) {
	old := []string{"a", "b", "c", "d"}
	new := []string{"a", "x", "c", "d"}
	lines := FullDiffLines(old, new)

	if len(lines) != 4 {
		t.Fatalf("expected 4 lines, got %d", len(lines))
	}
	if lines[0].Left.Kind != Context || lines[0].Left.Text != "a" {
		t.Errorf("line 0: expected context 'a', got %v", lines[0].Left)
	}
	if lines[1].Left.Kind != Deleted || lines[1].Left.Text != "b" {
		t.Errorf("line 1 left: expected deleted 'b', got %v", lines[1].Left)
	}
	if lines[1].Right.Kind != Added || lines[1].Right.Text != "x" {
		t.Errorf("line 1 right: expected added 'x', got %v", lines[1].Right)
	}
	if lines[2].Left.Kind != Context || lines[2].Left.Text != "c" {
		t.Errorf("line 2: expected context 'c', got %v", lines[2].Left)
	}
	if lines[3].Left.Kind != Context || lines[3].Left.Text != "d" {
		t.Errorf("line 3: expected context 'd', got %v", lines[3].Left)
	}
}

func TestFullDiffLinesIdentical(t *testing.T) {
	lines := FullDiffLines([]string{"a", "b"}, []string{"a", "b"})
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	for i, dl := range lines {
		if dl.Left.Kind != Context || dl.Right.Kind != Context {
			t.Errorf("line %d: expected both sides context", i)
		}
	}
}

func TestFullDiffLinesAddition(t *testing.T) {
	old := []string{"a", "c"}
	new := []string{"a", "b", "c"}
	lines := FullDiffLines(old, new)

	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	if lines[1].Left.Kind != Blank {
		t.Errorf("line 1 left: expected blank, got %v", lines[1].Left.Kind)
	}
	if lines[1].Right.Kind != Added || lines[1].Right.Text != "b" {
		t.Errorf("line 1 right: expected added 'b', got %v", lines[1].Right)
	}
}

func TestFullDiffLinesDeletion(t *testing.T) {
	old := []string{"a", "b", "c"}
	new := []string{"a", "c"}
	lines := FullDiffLines(old, new)

	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	if lines[1].Left.Kind != Deleted || lines[1].Left.Text != "b" {
		t.Errorf("line 1 left: expected deleted 'b', got %v", lines[1].Left)
	}
	if lines[1].Right.Kind != Blank {
		t.Errorf("line 1 right: expected blank, got %v", lines[1].Right.Kind)
	}
}

func TestParseTrailingNewlineIsNotAContextLine(t *testing.T) {
	fd := Parse("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n-old\n+new\n same\n")
	lines := fd.Hunks[0].Lines
	if len(lines) != 2 {
		t.Fatalf("hunk lines = %d (%v), want the change and one context line", len(lines), lines)
	}
	if last := lines[1]; last.Left.Num != 2 || last.Left.Text != "same" {
		t.Fatalf("last line = %+v, want context line 2", last)
	}
}

func TestParseKeepsEmptyContextLineBeforeTrailingNewline(t *testing.T) {
	fd := Parse("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n-old\n+new\n \n")
	if lines := fd.Hunks[0].Lines; len(lines) != 2 || lines[1].Left.Text != "" || lines[1].Left.Kind != Context {
		t.Fatalf("hunk lines = %v, want an empty context line kept", lines)
	}
}

func TestParseNoNewlineMarkerAddsNoRow(t *testing.T) {
	fd := Parse("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n same\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n")
	lines := fd.Hunks[0].Lines
	if len(lines) != 2 {
		t.Fatalf("hunk lines = %d (%v), want the context line and one change", len(lines), lines)
	}
	if last := lines[1]; last.Left.Text != "old" || last.Right.Text != "new" || last.Left.Num != 2 || last.Right.Num != 2 {
		t.Fatalf("last line = %+v, want old/new at line 2", last)
	}
}

func TestParseTrailingNewlineEndsOnlyTheLastHunk(t *testing.T) {
	fd := Parse("--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-b\n+B\n@@ -10,2 +10,2 @@\n j\n-k\n+K\n")
	if len(fd.Hunks) != 2 {
		t.Fatalf("hunks = %d, want 2", len(fd.Hunks))
	}
	for i, h := range fd.Hunks {
		if len(h.Lines) != 2 {
			t.Fatalf("hunk %d lines = %d (%v), want 2", i, len(h.Lines), h.Lines)
		}
	}
	if last := fd.Hunks[1].Lines[1]; last.Left.Num != 11 || last.Right.Text != "K" {
		t.Fatalf("last line of hunk 2 = %+v, want K at line 11", last)
	}
}

func TestParseHunkHeaderWithoutCount(t *testing.T) {
	// git leaves out a count of 1: "@@ -1 +1 @@", "@@ -1,2 +1 @@".
	fd := Parse("--- a/f\n+++ b/f\n@@ -1 +1 @@\n-1.0\n+1.1\n@@ -5,2 +5 @@\n e\n-f\n")
	if l := fd.Hunks[0].Lines[0]; l.Left.Num != 1 || l.Right.Num != 1 {
		t.Fatalf("one-line hunk = %+v, want old and new line 1", l)
	}
	if l := fd.Hunks[1].Lines[0]; l.Left.Num != 5 || l.Right.Num != 5 {
		t.Fatalf("context line = %+v, want old and new line 5", l)
	}
}

func TestParseKeepsChangedLinesThatLookLikeFileHeaders(t *testing.T) {
	// A deleted "-- note" (a Lua or SQL comment) is written "--- note", an added "++ x" is "+++ x".
	fd := Parse("diff --git a/f.lua b/f.lua\nindex 1..2 100644\n--- a/f.lua\n+++ b/f.lua\n" +
		"@@ -1,3 +1,3 @@\n--- old note\n+++ x\n local a = 1\n return a\n" +
		"@@ -9 +9,2 @@\n end\n+-- new note\n")
	if len(fd.Hunks) != 2 {
		t.Fatalf("hunks = %d, want 2", len(fd.Hunks))
	}
	lines := fd.Hunks[0].Lines
	if len(lines) != 3 {
		t.Fatalf("hunk 1 lines = %d (%v), want the change and two context lines", len(lines), lines)
	}
	if l := lines[0]; l.Left.Kind != Deleted || l.Left.Text != "-- old note" || l.Left.Num != 1 ||
		l.Right.Kind != Added || l.Right.Text != "++ x" || l.Right.Num != 1 {
		t.Fatalf("first line = %+v, want \"-- old note\" replaced by \"++ x\" at line 1", l)
	}
	if l := lines[2]; l.Left.Num != 3 || l.Right.Num != 3 || l.Left.Text != "return a" {
		t.Fatalf("last line = %+v, want context line 3", l)
	}
	if added, deleted := fd.Stats(); added != 2 || deleted != 1 {
		t.Fatalf("stats = +%d -%d, want +2 -1", added, deleted)
	}
}

func TestParseGeneratedDiffKeepsDashCommentLines(t *testing.T) {
	old := []string{"local a = 1", "-- old note", "return a"}
	updated := []string{"local a = 1", "++ x", "return a"}
	fd := Parse(Generate(old, updated, "f.lua"))
	if added, deleted := fd.Stats(); added != 1 || deleted != 1 {
		t.Fatalf("stats = +%d -%d, want +1 -1 (diff %v)", added, deleted, fd.Hunks)
	}
}

func applyGenerated(oldLines []string, fd FileDiff) ([]string, error) {
	var result []string
	next := 0
	for _, h := range fd.Hunks {
		oldStart, _, newStart, _ := parseHunkHeader(h.Header)
		if oldStart-1 < next {
			return nil, fmt.Errorf("hunk %q overlaps old line %d", h.Header, next)
		}
		result = append(result, oldLines[next:oldStart-1]...)
		next = oldStart - 1
		if len(result) != newStart-1 {
			return nil, fmt.Errorf("hunk %q starts at new line %d", h.Header, len(result)+1)
		}
		for _, line := range h.Lines {
			if line.Left.Kind == Context || line.Left.Kind == Deleted {
				if next >= len(oldLines) || oldLines[next] != line.Left.Text {
					return nil, fmt.Errorf("hunk %q does not match old line %d", h.Header, next+1)
				}
				next++
			}
			if line.Right.Kind == Context || line.Right.Kind == Added {
				result = append(result, line.Right.Text)
			}
		}
	}
	return append(result, oldLines[next:]...), nil
}

func requireGeneratedApplies(t *testing.T, oldLines, newLines []string) FileDiff {
	t.Helper()
	generated := Generate(oldLines, newLines, "f.txt")
	fd := Parse(generated)
	got, err := applyGenerated(oldLines, fd)
	if err != nil {
		t.Fatalf("%v\nold %q\nnew %q\n%s", err, oldLines, newLines, generated)
	}
	if !slices.Equal(got, newLines) {
		t.Fatalf("diff produces %q, want %q\n%s", got, newLines, generated)
	}
	return fd
}

func TestGenerateAdditionNearAnotherEdit(t *testing.T) {
	var oldLines []string
	for i := 1; i <= 40; i++ {
		oldLines = append(oldLines, fmt.Sprintf("line %d", i))
	}
	edits := map[string][]string{
		"change": {"line 10 changed"},
		"delete": {},
		"add":    {"line 10", "FIRST"},
	}
	for name, edit := range edits {
		for gap := 0; gap <= 8; gap++ {
			t.Run(fmt.Sprintf("%s/gap%d", name, gap), func(t *testing.T) {
				newLines := slices.Concat(oldLines[:9], edit, oldLines[10:10+gap], []string{"INSERTED"}, oldLines[10+gap:])
				fd := requireGeneratedApplies(t, oldLines, newLines)
				want := 1
				if gap >= 6 {
					want = 2
				}
				if len(fd.Hunks) != want {
					t.Errorf("hunks = %d, want %d", len(fd.Hunks), want)
				}
			})
		}
	}
}

func TestGenerateAppliesToRandomEdits(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for range 5000 {
		oldLines := make([]string, rng.Intn(40))
		for i := range oldLines {
			oldLines[i] = fmt.Sprintf("line %d", rng.Intn(20))
		}
		var newLines []string
		for _, line := range oldLines {
			switch rng.Intn(12) {
			case 0:
			case 1:
				newLines = append(newLines, fmt.Sprintf("line %d", rng.Intn(20)))
			case 2:
				newLines = append(newLines, line, fmt.Sprintf("new %d", rng.Intn(5)))
			default:
				newLines = append(newLines, line)
			}
		}
		requireGeneratedApplies(t, oldLines, newLines)
	}
}
