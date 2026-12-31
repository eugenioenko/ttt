package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func requireRipgrep(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("ripgrep not installed")
	}
}

func TestFindAllMatchesLongJSONRecord(t *testing.T) {
	requireRipgrep(t)
	t.Setenv("RIPGREP_CONFIG_PATH", "")
	path := filepath.Join(t.TempDir(), "fixture.txt")
	// JSON escaping can exceed the old 1 MiB record limit even for shorter lines.
	line := strings.Repeat("\t", 600*1024) + "asdf"
	if err := os.WriteFile(path, []byte(line+"\nasdf\n"), 0644); err != nil {
		t.Fatal(err)
	}
	found, err := FindAllMatches(context.Background(), Options{Query: "asdf"}, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	matches := found[path]
	if len(matches) != 2 {
		t.Fatalf("matches = %d, want 2", len(matches))
	}
	for i, want := range []Match{
		{FilePath: path, LineNum: 1, ColStart: len(line) - 4, ColEnd: len(line), LineText: line},
		{FilePath: path, LineNum: 2, ColStart: 0, ColEnd: 4, LineText: "asdf"},
	} {
		if matches[i] != want {
			t.Errorf("match %d has incorrect path, line, columns, or text", i)
		}
	}
}

func TestFindAllMatchesRejectsIncompleteScanAtRecordLimit(t *testing.T) {
	requireRipgrep(t)
	t.Setenv("RIPGREP_CONFIG_PATH", "")
	path := filepath.Join(t.TempDir(), "fixture.txt")
	content := "asdf\n" + strings.Repeat("x", MaxRecordBytes) + "asdf\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	found, err := FindAllMatches(context.Background(), Options{Query: "asdf"}, []string{path})
	if !errors.Is(err, ErrRecordTooLarge) || found != nil {
		t.Fatalf("got %d files, error = %v; want no replacement matches and record limit error", len(found), err)
	}
}

func TestSearchCaseSensitivity(t *testing.T) {
	requireRipgrep(t)
	t.Setenv("RIPGREP_CONFIG_PATH", "")
	path := filepath.Join(t.TempDir(), "cases.txt")
	if err := os.WriteFile(path, []byte("combobox\nComboBox\nCOMBOBOX\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, capped := range []bool{true, false} {
		for _, useRegex := range []bool{false, true} {
			for _, caseSensitive := range []bool{false, true} {
				for _, tc := range []struct {
					query     string
					exactLine int
				}{
					{"combobox", 1},
					{"ComboBox", 2},
					{"COMBOBOX", 3},
					{"Combobox", 0},
				} {
					name := fmt.Sprintf("capped=%t/regex=%t/caseSensitive=%t/query=%s", capped, useRegex, caseSensitive, tc.query)
					t.Run(name, func(t *testing.T) {
						pattern := tc.query
						if useRegex {
							pattern = "^" + tc.query + "$"
						}
						opts := Options{Query: pattern, CaseSensitive: caseSensitive, UseRegex: useRegex}
						args := append(BaseArgs(opts, capped), path)
						ctx := context.Background()
						found, err := scanCommand(ctx, exec.CommandContext(ctx, "rg", args...))
						if err != nil {
							t.Fatal(err)
						}
						var lines []int
						for _, match := range found[path] {
							lines = append(lines, match.LineNum)
						}
						want := []int{1, 2, 3}
						if caseSensitive {
							want = nil
							if tc.exactLine != 0 {
								want = []int{tc.exactLine}
							}
						}
						if !slices.Equal(lines, want) {
							t.Fatalf("matched lines = %v, want %v", lines, want)
						}
					})
				}
			}
		}
	}
}

// The result list stops at 100 matching lines per file, but a replacement must
// cover every match, so the re-scan must not inherit that cap (#965).
func TestFindAllMatchesIgnoresResultListCap(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "many.txt")
	var content string
	for i := 0; i < 150; i++ {
		content += fmt.Sprintf("line %d foo\n", i)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, []string{path})
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	matches := found[filepath.Clean(path)]
	if len(matches) != 150 {
		t.Fatalf("matches = %d, want 150 (the list cap must not apply)", len(matches))
	}
}

// A match past the 1000-column result limit is not listed, so it must still be
// replaced.
func TestFindAllMatchesIgnoresColumnCap(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "wide.txt")
	long := make([]byte, 1200)
	for i := range long {
		long[i] = 'x'
	}
	if err := os.WriteFile(path, []byte(string(long)+" foo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, []string{path})
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	if got := len(found[filepath.Clean(path)]); got != 1 {
		t.Fatalf("matches = %d, want 1 past the column cap", got)
	}
}

func TestFindAllMatchesTreatsNoMatchesAsSuccess(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(path, []byte("nothing here\n"), 0644); err != nil {
		t.Fatal(err)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, []string{path})
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("matches = %v, want none", found)
	}
}

func TestFindAllMatchesContinuesAfterEmptyBatch(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	matching := filepath.Join(dir, "matching.txt")
	content := strings.Repeat("foo\n", 150)
	if err := os.WriteFile(matching, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	var paths []string
	for i := 0; len(batchPaths(append(paths, matching))) == 1; i++ {
		path := filepath.Join(dir, fmt.Sprintf("no-match-%04d-%064d.txt", i, i))
		if err := os.WriteFile(path, []byte("nothing here\n"), 0644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	paths = append(paths, matching)
	if got := len(batchPaths(paths)); got != 2 {
		t.Fatalf("batches = %d, want 2", got)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, paths)
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	if got := len(found[filepath.Clean(matching)]); got != 150 {
		t.Fatalf("matches = %d, want 150 after the empty batch", got)
	}
}

func TestScanBatchPreservesRipgrepErrorsWithPartialMatches(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	matching := filepath.Join(dir, "matching.txt")
	if err := os.WriteFile(matching, []byte("foo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.txt")

	found, err := scanBatch(
		context.Background(),
		Options{Query: "foo"},
		[]string{matching, missing},
	)
	if err == nil {
		t.Fatal("scanBatch error = nil, want ripgrep status 2")
	}
	if got := len(found[filepath.Clean(matching)]); got != 1 {
		t.Fatalf("partial matches = %d, want 1", got)
	}
}

func TestFindAllMatchesReportsColumnsAndLine(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "one.txt")
	if err := os.WriteFile(path, []byte("first\nsay foo now\n"), 0644); err != nil {
		t.Fatal(err)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, []string{path})
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	matches := found[filepath.Clean(path)]
	if len(matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(matches))
	}
	m := matches[0]
	if m.LineNum != 2 || m.ColStart != 4 || m.ColEnd != 7 {
		t.Errorf("got line %d cols %d-%d, want line 2 cols 4-7", m.LineNum, m.ColStart, m.ColEnd)
	}
	if m.LineText != "say foo now" {
		t.Errorf("LineText = %q, want %q", m.LineText, "say foo now")
	}
	if m.FilePath != filepath.Clean(path) {
		t.Errorf("FilePath = %q, want %q", m.FilePath, filepath.Clean(path))
	}
}

func TestFindAllMatchesEmptyQueryOrPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "one.txt")
	if err := os.WriteFile(path, []byte("foo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if found, err := FindAllMatches(context.Background(), Options{}, []string{path}); err != nil || found != nil {
		t.Errorf("empty query: found %v, err %v", found, err)
	}
	if found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, nil); err != nil || found != nil {
		t.Errorf("no paths: found %v, err %v", found, err)
	}
}

func TestFindAllMatchesHonorsOptionsAndGlobs(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.go"), []byte("Foo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("Foo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	found, err := FindAllMatches(context.Background(), Options{CaseSensitive: true, Include: "*.go", Query: "Foo"}, []string{dir})
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	if len(found) != 1 {
		t.Fatalf("files = %d, want 1 (the *.go include)", len(found))
	}
	if _, ok := found[filepath.Clean(filepath.Join(dir, "keep.go"))]; !ok {
		t.Errorf("include glob was not applied: %v", found)
	}
}

// A comma separates filters, but a comma inside a {a,b} alternation belongs to
// the glob: splitting there hands ripgrep "*.{go", which it rejects.
func TestFindAllMatchesKeepsBraceAlternations(t *testing.T) {
	requireRipgrep(t)
	t.Setenv("RIPGREP_CONFIG_PATH", "")
	dir := t.TempDir()
	for _, name := range []string{"a.go", "b.md", "c.txt", "d.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("Foo\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name string
		opts Options
		want []string
	}{
		{"include", Options{Include: "*.{go,md}"}, []string{"a.go", "b.md"}},
		{"include list", Options{Include: "*.{go,md}, *.json"}, []string{"a.go", "b.md", "d.json"}},
		{"exclude", Options{Exclude: "*.{md,txt}"}, []string{"a.go", "d.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.Query = "Foo"
			found, err := FindAllMatches(context.Background(), tc.opts, []string{dir})
			if err != nil {
				t.Fatalf("FindAllMatches: %v", err)
			}
			var got []string
			for path := range found {
				got = append(got, filepath.Base(path))
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("files = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBaseArgsSplitsFiltersOutsideBraces(t *testing.T) {
	args := BaseArgs(Options{Include: "*.{ts,tsx}, src/**", Exclude: "{dist,build}/**,*.min.js", Query: "x"}, false)
	want := []string{
		"--json", "--ignore-case", "--fixed-strings",
		"--glob", "*.{ts,tsx}", "--glob", "src/**",
		"--glob", "!{dist,build}/**", "--glob", "!*.min.js",
		"--", "x",
	}
	if !slices.Equal(args, want) {
		t.Fatalf("args = %q, want %q", args, want)
	}
}

// Braces that are escaped or inside a [...] class are literal characters, so
// they must not hide the comma that separates two filters.
func TestSplitGlobsIgnoresLiteralBraces(t *testing.T) {
	type splitCase struct {
		filter string
		want   []string
	}
	tests := []splitCase{
		{"*.{ts,tsx}, src/**", []string{"*.{ts,tsx}", "src/**"}},
		{"{a,{b,c}}/*,*.go", []string{"{a,{b,c}}/*", "*.go"}},
		{"[{]*,*.go", []string{"[{]*", "*.go"}},
		{"[!{]*,*.go", []string{"[!{]*", "*.go"}},
		{"[]{]*,*.go", []string{"[]{]*", "*.go"}},
		{"*.{[,]x,y}", []string{"*.{[,]x,y}"}},
		{"[a,b", []string{"[a", "b"}},
	}
	if globEscapes {
		tests = append(tests,
			splitCase{`\{*,*.go`, []string{`\{*`, "*.go"}},
			splitCase{`\\{a,b}`, []string{`\\{a,b}`}},
		)
	}
	for _, tc := range tests {
		if got := splitGlobs(tc.filter); !slices.Equal(got, tc.want) {
			t.Errorf("splitGlobs(%q) = %q, want %q", tc.filter, got, tc.want)
		}
	}
}

// A long result list has to be scanned in batches, because the platform
// command-line limit is far below the number of paths a large workspace
// produces.
func TestFindAllMatchesBatchesLongPathLists(t *testing.T) {
	requireRipgrep(t)
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 200; i++ {
		path := filepath.Join(dir, fmt.Sprintf("file%03d.txt", i))
		if err := os.WriteFile(path, []byte("foo\n"), 0644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	found, err := FindAllMatches(context.Background(), Options{Query: "foo"}, paths)
	if err != nil {
		t.Fatalf("FindAllMatches: %v", err)
	}
	if len(found) != len(paths) {
		t.Fatalf("files = %d, want %d", len(found), len(paths))
	}
}

func TestListCommands(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	dirs := []string{first, second}

	t.Run("a filter without a slash needs one run", func(t *testing.T) {
		cmds, roots := ListCommands(context.Background(), Options{Query: "x", Include: "*.go"}, dirs)
		if len(cmds) != 1 || cmds[0].Dir != "" {
			t.Fatalf("got %d runs, want one in the current directory", len(cmds))
		}
		if got := cmds[0].Args[len(cmds[0].Args)-2:]; !slices.Equal(got, dirs) {
			t.Errorf("searched paths = %v, want %v", got, dirs)
		}
		if !slices.Equal(roots, dirs) {
			t.Errorf("roots = %v, want %v", roots, dirs)
		}
	})

	for _, opts := range []Options{
		{Query: "x", Include: "src/*.go"},
		{Query: "x", Exclude: "src/*.go"},
	} {
		cmds, roots := ListCommands(context.Background(), opts, dirs)
		if len(cmds) != 2 {
			t.Fatalf("%+v: got %d runs, want one for each folder", opts, len(cmds))
		}
		for i, cmd := range cmds {
			if cmd.Dir != dirs[i] || cmd.Args[len(cmd.Args)-1] != "." {
				t.Errorf("%+v: run %d searches %q in %q, want \".\" in %q", opts, i, cmd.Args[len(cmd.Args)-1], cmd.Dir, dirs[i])
			}
		}
		if !slices.Equal(roots, dirs) {
			t.Errorf("%+v: roots = %v, want %v", opts, roots, dirs)
		}
	}
}
