package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
)

func navTestPosition(a *App) navPosition {
	line, col := a.EditorGroup.ActiveCursor()
	return navPosition{Path: a.EditorGroup.ActiveFilePath(), Line: line, Col: col}
}

func writeNavTarget(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNavigationHistoryBackForwardAcrossFiles(t *testing.T) {
	a, _, start := navigationTestApp(t)
	// navigationTestApp leaves the cursor at 1-based (2,2): 0-based line 1, col 1.
	bPath := writeNavTarget(t, "b.txt", "b-one\nb-two\nb-three\nb-four\n")
	cPath := writeNavTarget(t, "c.txt", "c1\nc2\nc3\n")

	a.navigateToLocation(bPath, 2, 3)
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 3}); got != want {
		t.Fatalf("location jump = %+v, want %+v", got, want)
	}
	if !a.applyLocationResult(lsp.Location{
		URI:   FileURI(cPath),
		Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 2}},
	}) {
		t.Fatal("definition jump failed")
	}
	if got, want := navTestPosition(a), (navPosition{Path: cPath, Line: 1, Col: 2}); got != want {
		t.Fatalf("definition jump = %+v, want %+v", got, want)
	}

	a.NavigateBack()
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 3}); got != want {
		t.Fatalf("back 1 = %+v, want %+v", got, want)
	}
	a.NavigateBack()
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("back 2 = %+v, want %+v", got, want)
	}
	a.NavigateBack()
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("back at empty direction = %+v, want unchanged %+v", got, want)
	}

	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 3}); got != want {
		t.Fatalf("forward 1 = %+v, want %+v", got, want)
	}
	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: cPath, Line: 1, Col: 2}); got != want {
		t.Fatalf("forward 2 = %+v, want %+v", got, want)
	}
	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: cPath, Line: 1, Col: 2}); got != want {
		t.Fatalf("forward at empty direction = %+v, want unchanged %+v", got, want)
	}
}

func TestNavigationHistoryNewJumpTruncatesForward(t *testing.T) {
	a, _, start := navigationTestApp(t)
	bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
	cPath := writeNavTarget(t, "c.txt", "c1\nc2\n")

	a.navigateToLocation(bPath, 1, 1)
	a.NavigateBack()
	if got := navTestPosition(a); got.Path != start {
		t.Fatalf("back = %+v, want start path %s", got, start)
	}
	a.navigateToLocation(cPath, 0, 2)
	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: cPath, Line: 0, Col: 2}); got != want {
		t.Fatalf("forward after truncation = %+v, want unchanged %+v", got, want)
	}
	a.NavigateBack()
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("back after truncation = %+v, want %+v", got, want)
	}
}

func TestNavigationHistoryFailedAndUnchangedJumpsKeepForward(t *testing.T) {
	a, _, start := navigationTestApp(t)
	bPath := writeNavTarget(t, "b.txt", "b1\nb2\nb3\n")

	a.navigateToLocation(bPath, 2, 1)
	a.NavigateBack()

	// A failed jump (target is a directory) adds no entry and keeps forward.
	a.navigateToLocation(t.TempDir(), 0, 0)
	if got := navTestPosition(a); got.Path != start {
		t.Fatalf("failed jump moved position: %+v", got)
	}
	if a.applyLocationResult(lsp.Location{
		URI:   FileURI(t.TempDir()),
		Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}},
	}) {
		t.Fatal("definition jump to a directory unexpectedly succeeded")
	}
	// An unchanged jump (to the current position) also keeps forward.
	a.navigateToLocation(start, 1, 1)

	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 1}); got != want {
		t.Fatalf("forward after failed/unchanged jumps = %+v, want %+v", got, want)
	}
}

func TestNavigationHistorySearchResultAndGoToLine(t *testing.T) {
	t.Run("search result", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		bPath := writeNavTarget(t, "b.txt", "one\ntwo\nthree\n")
		a.Search.Input.SetText("three")
		a.NavigateToSearchMatch(bPath, 3, 2)
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 2}); got != want {
			t.Fatalf("search jump = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
			t.Fatalf("back from search jump = %+v, want %+v", got, want)
		}
		a.NavigateForward()
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 2}); got != want {
			t.Fatalf("forward to search jump = %+v, want %+v", got, want)
		}
	})

	t.Run("go to line", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		a.goToLine(3)
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 2, Col: 0}); got != want {
			t.Fatalf("go-to-line = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
			t.Fatalf("back from go-to-line = %+v, want %+v", got, want)
		}
		// Going to line 2 lands at column 0, a different position.
		a.goToLine(2)
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 0}); got != want {
			t.Fatalf("go-to-line 2 = %+v, want %+v", got, want)
		}
	})
}

func TestNavigationHistoryProblemsAndReferencesCallbacks(t *testing.T) {
	t.Run("references", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		// Init wires References.OnNavigate = a.navigateToLocation at startup;
		// mirror that assignment here.
		a.References.OnNavigate = a.navigateToLocation
		bPath := writeNavTarget(t, "b.txt", "b1\nb2\nb3\n")
		a.References.OnNavigate(bPath, 2, 1)
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 1}); got != want {
			t.Fatalf("selected reference = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
			t.Fatalf("back from reference = %+v, want %+v", got, want)
		}
	})

	t.Run("problems", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		// Init wires Problems.OnNavigate = a.navigateToLocation at startup;
		// mirror that assignment here.
		a.Problems.OnNavigate = a.navigateToLocation
		bPath := writeNavTarget(t, "b.txt", "b1\nb2\nb3\n")
		a.Problems.OnNavigate(bPath, 0, 2)
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 0, Col: 2}); got != want {
			t.Fatalf("problem position = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
			t.Fatalf("back from problem = %+v, want %+v", got, want)
		}
	})
}

func TestNavigateBackForwardEmptyHistoryIsNoop(t *testing.T) {
	a, _, start := navigationTestApp(t)
	before := navTestPosition(a)
	a.NavigateBack()
	a.NavigateForward()
	if got := navTestPosition(a); got != before {
		t.Fatalf("empty-history navigation moved position: %+v -> %+v", before, got)
	}
	if len(a.navHistory) != 0 {
		t.Fatalf("empty-history navigation recorded entries: %+v", a.navHistory)
	}
	_ = start
}

func TestNavigationHistoryCommandsAndKeybindings(t *testing.T) {
	bindings := map[string]string{}
	for _, b := range config.DefaultKeybindings() {
		bindings[b.Key] = b.Command
	}
	if got := bindings["alt+left"]; got != "editor.navigateBack" {
		t.Fatalf("alt+left binding = %q, want editor.navigateBack", got)
	}
	if got := bindings["alt+right"]; got != "editor.navigateForward" {
		t.Fatalf("alt+right binding = %q, want editor.navigateForward", got)
	}

	a, _, start := navigationTestApp(t)
	// Register the real editor commands on the test registry and execute
	// the navigation commands by ID.
	registerEditorCommands(a)
	for _, id := range []string{"editor.navigateBack", "editor.navigateForward"} {
		if _, ok := a.Reg.Get(id); !ok {
			t.Fatalf("command %s is not registered", id)
		}
	}
	bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
	a.navigateToLocation(bPath, 1, 0)
	if !a.Reg.Execute("editor.navigateBack") {
		t.Fatal("editor.navigateBack did not execute")
	}
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("navigateBack command = %+v, want %+v", got, want)
	}
	if !a.Reg.Execute("editor.navigateForward") {
		t.Fatal("editor.navigateForward did not execute")
	}
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 1, Col: 0}); got != want {
		t.Fatalf("navigateForward command = %+v, want %+v", got, want)
	}
}
