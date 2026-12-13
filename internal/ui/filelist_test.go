package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileDetail(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"main.go", ""},
		{"src/main.go", "src"},
		{"a/b/c.txt", "a/b"},
	}
	for _, tt := range tests {
		if got := fileDetail(tt.input); got != tt.want {
			t.Errorf("fileDetail(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestFuzzyFilterFilesEmptyQuery(t *testing.T) {
	files := []PaletteFile{
		{Rel: "a.txt", Abs: "/w/a.txt"},
		{Rel: "b.txt", Abs: "/w/b.txt"},
		{Rel: "c.txt", Abs: "/w/c.txt"},
	}

	items := fuzzyFilterFiles(files, "", 2)

	if len(items) != 2 {
		t.Fatalf("expected 2 items (capped), got %d", len(items))
	}
	if items[0].ID != "/w/a.txt" || items[1].ID != "/w/b.txt" {
		t.Fatalf("expected first two files in order, got %v", items)
	}
}

func TestFuzzyFilterFilesWithQuery(t *testing.T) {
	files := []PaletteFile{
		{Rel: "readme.md", Abs: "/w/readme.md"},
		{Rel: "src/main.go", Abs: "/w/src/main.go"},
		{Rel: "src/util.go", Abs: "/w/src/util.go"},
	}

	items := fuzzyFilterFiles(files, "main", 10)

	if len(items) == 0 {
		t.Fatal("expected at least one match for 'main'")
	}
	if items[0].ID != "/w/src/main.go" {
		t.Fatalf("expected main.go as top result, got %q", items[0].ID)
	}
}

func TestFuzzyFilterFilesPrefersBasenameMatch(t *testing.T) {
	files := []PaletteFile{
		{Rel: "benchmarks/nextorm.benchmark/Program.cs", Abs: "/w/benchmarks/nextorm.benchmark/Program.cs"},
		{Rel: "specs/performance/benchmark-report.md", Abs: "/w/specs/performance/benchmark-report.md"},
		{Rel: "benchmarks/nextorm.benchmark/InMemoryBenchmarkSetOperations.cs", Abs: "/w/benchmarks/nextorm.benchmark/InMemoryBenchmarkSetOperations.cs"},
	}

	items := fuzzyFilterFiles(files, "benchmark", 10)

	want := []string{
		"/w/specs/performance/benchmark-report.md",
		"/w/benchmarks/nextorm.benchmark/InMemoryBenchmarkSetOperations.cs",
		"/w/benchmarks/nextorm.benchmark/Program.cs",
	}
	if len(items) != len(want) {
		t.Fatalf("expected %d items, got %v", len(want), items)
	}
	for i, id := range want {
		if items[i].ID != id {
			t.Fatalf("items[%d] = %q, want %q (all: %v)", i, items[i].ID, id, items)
		}
	}
}

func TestFuzzyFilterFilesStillMatchesByPath(t *testing.T) {
	files := []PaletteFile{
		{Rel: "specs/performance/benchmark-report.md", Abs: "/w/specs/performance/benchmark-report.md"},
		{Rel: "specs/performance/notes.md", Abs: "/w/specs/performance/notes.md"},
	}

	items := fuzzyFilterFiles(files, "performance/bench", 10)

	if len(items) != 1 || items[0].ID != "/w/specs/performance/benchmark-report.md" {
		t.Fatalf("expected path query to find benchmark-report.md, got %v", items)
	}
}

func TestFuzzyFilterFilesBasenameTierBeatsLongPathMatch(t *testing.T) {
	// The directory-only candidate scores higher than the basename candidate
	// on raw fuzzy score alone (long consecutive run in the path), so only a
	// separate basename tier keeps the filename match first.
	files := []PaletteFile{
		{Rel: "benchmarkperformancecompariso/n/notes.txt", Abs: "/w/benchmarkperformancecompariso/n/notes.txt"},
		{Rel: "benchmark-performance-comparison.md", Abs: "/w/benchmark-performance-comparison.md"},
	}

	items := fuzzyFilterFiles(files, "benchmarkperformancecomparison", 10)

	if len(items) != 2 || items[0].ID != "/w/benchmark-performance-comparison.md" {
		t.Fatalf("expected basename match first regardless of path score, got %v", items)
	}
}

func TestFuzzyFilterFilesTiesPreferShorterPath(t *testing.T) {
	files := []PaletteFile{
		{Rel: "a/b/c/benchmark-report.md", Abs: "/w/a/b/c/benchmark-report.md"},
		{Rel: "a/benchmark-report.md", Abs: "/w/a/benchmark-report.md"},
	}

	items := fuzzyFilterFiles(files, "benchmark", 10)

	if len(items) != 2 || items[0].ID != "/w/a/benchmark-report.md" {
		t.Fatalf("expected shorter path first on a tie, got %v", items)
	}
}

func TestFuzzyFilterFilesIgnoresQueryWhitespace(t *testing.T) {
	for _, rel := range []string{"src/user_profile.go", "src/user-profile.go"} {
		abs := "/w/" + rel
		items := fuzzyFilterFiles([]PaletteFile{{Rel: rel, Abs: abs}}, "user profile", 10)
		if len(items) != 1 || items[0].ID != abs {
			t.Errorf("expected whitespace-separated query to match %q, got %v", abs, items)
		}
	}
}

func TestFuzzyFilterFilesMaxResults(t *testing.T) {
	var files []PaletteFile
	for i := 0; i < 200; i++ {
		name := filepath.Join("src", strings.Repeat("a", i%26+1)+".go")
		files = append(files, PaletteFile{Rel: name, Abs: "/w/" + name})
	}

	items := fuzzyFilterFiles(files, "a", 5)

	if len(items) > 5 {
		t.Fatalf("expected at most 5 results, got %d", len(items))
	}
}

func TestFuzzyFilterFilesNoMatch(t *testing.T) {
	files := []PaletteFile{
		{Rel: "hello.txt", Abs: "/w/hello.txt"},
	}

	items := fuzzyFilterFiles(files, "zzzzz", 10)

	if len(items) != 0 {
		t.Fatalf("expected no matches, got %d", len(items))
	}
}

func TestFuzzyFilterFilesDetail(t *testing.T) {
	files := []PaletteFile{
		{Rel: "src/components/button.tsx", Abs: "/w/src/components/button.tsx"},
	}

	items := fuzzyFilterFiles(files, "", 10)

	if len(items) != 1 {
		t.Fatal("expected 1 item")
	}
	if items[0].Label != "button.tsx" {
		t.Fatalf("expected label 'button.tsx', got %q", items[0].Label)
	}
	if items[0].Detail != "src/components" {
		t.Fatalf("expected detail 'src/components', got %q", items[0].Detail)
	}
}

func TestFuzzyFilterFilesFolderMatchBeatsWeakBasename(t *testing.T) {
	files := []PaletteFile{
		{Rel: "internal/lsp/completion_resolve.go", Abs: "/w/internal/lsp/completion_resolve.go"},
		{Rel: "internal/core/buffer/buffer.go", Abs: "/w/internal/core/buffer/buffer.go"},
		{Rel: "internal/core/undo/undo.go", Abs: "/w/internal/core/undo/undo.go"},
	}

	items := fuzzyFilterFiles(files, "core", 10)

	want := []string{
		"/w/internal/core/undo/undo.go",
		"/w/internal/core/buffer/buffer.go",
		"/w/internal/lsp/completion_resolve.go",
	}
	if len(items) != len(want) {
		t.Fatalf("expected %d items, got %v", len(want), items)
	}
	for i, id := range want {
		if items[i].ID != id {
			t.Fatalf("items[%d] = %q, want %q (all: %v)", i, items[i].ID, id, items)
		}
	}
}

func TestFuzzyFilterFilesWeakBasenamesDoNotCrowdOutFolderResults(t *testing.T) {
	var files []PaletteFile
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("internal/lsp/completion_resolve%02d.go", i)
		files = append(files, PaletteFile{Rel: rel, Abs: "/w/" + rel})
	}
	files = append(files, PaletteFile{Rel: "internal/core/a/x.go", Abs: "/w/internal/core/a/x.go"})
	files = append(files, PaletteFile{Rel: "internal/core/b/y.go", Abs: "/w/internal/core/b/y.go"})

	items := fuzzyFilterFiles(files, "core", 5)

	if len(items) != 5 {
		t.Fatalf("expected 5 items, got %v", items)
	}
	if items[0].ID != "/w/internal/core/a/x.go" || items[1].ID != "/w/internal/core/b/y.go" {
		t.Fatalf("expected folder matches first within the limit, got %v", items)
	}
}

func TestFuzzyFilterFilesStrongNameBeatsFolderMatches(t *testing.T) {
	var files []PaletteFile
	for i := 0; i < 20; i++ {
		rel := fmt.Sprintf("core/pkg/file%02d.go", i)
		files = append(files, PaletteFile{Rel: rel, Abs: "/w/" + rel})
	}
	files = append(files, PaletteFile{Rel: "docs/core-concepts.md", Abs: "/w/docs/core-concepts.md"})

	items := fuzzyFilterFiles(files, "core", 5)

	if len(items) != 5 || items[0].ID != "/w/docs/core-concepts.md" {
		t.Fatalf("expected filename match first despite many folder matches, got %v", items)
	}
}

func TestFuzzyFilterFilesDeterministicOrder(t *testing.T) {
	a := PaletteFile{Rel: "a/core/z.go", Abs: "/w/a/core/z.go"}
	b := PaletteFile{Rel: "b/core/z.go", Abs: "/w/b/core/z.go"}
	c := PaletteFile{Rel: "c/cxoxrxe.go", Abs: "/w/c/cxoxrxe.go"}
	want := []string{"/w/a/core/z.go", "/w/b/core/z.go", "/w/c/cxoxrxe.go"}
	orders := [][]PaletteFile{{a, b, c}, {a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}}
	for _, files := range orders {
		items := fuzzyFilterFiles(files, "core", 10)
		if len(items) != len(want) {
			t.Fatalf("got %v, want %v", items, want)
		}
		for i, id := range want {
			if items[i].ID != id {
				t.Fatalf("got %v, want %v", items, want)
			}
		}
	}
}
