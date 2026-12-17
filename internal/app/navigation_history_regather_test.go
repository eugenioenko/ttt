package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/diff"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"

	"github.com/gdamore/tcell/v3"
)

func navDispatchApp(t *testing.T) (*App, string, string) {
	t.Helper()
	a, _, start := navigationTestApp(t)
	registerEditorCommands(a)
	a.Keybindings = config.DefaultKeybindings()
	a.RebindKeys()
	bPath := writeNavTarget(t, "b.txt", "b-one\nb-two\nb-three\n")
	a.navigateToLocation(bPath, 2, 3)
	return a, start, bPath
}

func TestNavigationHistoryAltArrowsDispatchInEditor(t *testing.T) {
	a, start, bPath := navDispatchApp(t)
	a.FocusEditor()
	if a.Root.Focused != a.EditorGroup {
		t.Fatalf("focus = %T, want the editor group", a.Root.Focused)
	}
	altLeft := tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt)
	altRight := tcell.NewEventKey(tcell.KeyRight, "", tcell.ModAlt)

	if res := a.Root.HandleEvent(altLeft); res != ui.EventConsumed {
		t.Fatalf("alt+left in editor: result = %v, want consumed", res)
	}
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("alt+left in editor = %+v, want %+v", got, want)
	}
	if res := a.Root.HandleEvent(altRight); res != ui.EventConsumed {
		t.Fatalf("alt+right in editor: result = %v, want consumed", res)
	}
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 3}); got != want {
		t.Fatalf("alt+right in editor = %+v, want %+v", got, want)
	}
	a.Root.HandleEvent(altLeft)
	if got, want := navTestPosition(a), (navPosition{Path: start, Line: 1, Col: 1}); got != want {
		t.Fatalf("second alt+left = %+v, want %+v", got, want)
	}
}

func TestNavigationHistoryAltArrowPrecedenceContexts(t *testing.T) {
	t.Run("editor plain arrows still move cursor", func(t *testing.T) {
		a, _, _ := navDispatchApp(t)
		a.FocusEditor()
		hist := append([]navPosition(nil), a.navHistory...)
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModNone))
		if got := navTestPosition(a); got.Line != 2 || got.Col != 2 {
			t.Fatalf("plain left = %+v, want line 2 col 2", got)
		}
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRight, "", tcell.ModNone))
		if got := navTestPosition(a); got.Line != 2 || got.Col != 3 {
			t.Fatalf("plain right = %+v, want line 2 col 3", got)
		}
		if !slices.Equal(a.navHistory, hist) {
			t.Fatalf("plain arrows changed history: %+v", a.navHistory)
		}
	})

	t.Run("alt+shift+left still selects char left", func(t *testing.T) {
		a, _, _ := navDispatchApp(t)
		a.FocusEditor()
		hist := append([]navPosition(nil), a.navHistory...)
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt|tcell.ModShift))
		if got := navTestPosition(a); got.Line != 2 || got.Col != 2 {
			t.Fatalf("alt+shift+left = %+v, want line 2 col 2", got)
		}
		if active, _, _, _, _ := a.EditorGroup.ActiveSelection(); !active {
			t.Fatal("alt+shift+left did not start a selection")
		}
		if !slices.Equal(a.navHistory, hist) {
			t.Fatalf("alt+shift+left changed history: %+v", a.navHistory)
		}
	})

	// Each direction gets its own setup at a history position where a
	// leaked key could actually move, with assertions immediately after
	// the keypress.
	for _, tc := range []struct {
		name  string
		key   tcell.Key
		setup func(a *App)
	}{
		{
			name: "search input owns alt+left",
			key:  tcell.KeyLeft,
			setup: func(a *App) {
				// At the end of history: a leaked Back could move.
			},
		},
		{
			name: "search input owns alt+right",
			key:  tcell.KeyRight,
			setup: func(a *App) {
				a.FocusEditor()
				a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt))
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, _ := navDispatchApp(t)
			tc.setup(a)
			a.Search.Input.SetText("three")
			a.Root.SetFocus(a.Search)
			hist := append([]navPosition(nil), a.navHistory...)
			idx := a.navIndex
			want := navTestPosition(a)
			a.Root.HandleEvent(tcell.NewEventKey(tc.key, "", tcell.ModAlt))
			if got := navTestPosition(a); got != want {
				t.Fatalf("alt+arrow in search input navigated: %+v, want %+v", got, want)
			}
			if a.Root.Focused != a.Search {
				t.Fatalf("alt+arrow in search input stole focus: %T, want search input", a.Root.Focused)
			}
			if !slices.Equal(a.navHistory, hist) || a.navIndex != idx {
				t.Fatalf("alt+arrow in search input changed history: %+v idx %d", a.navHistory, a.navIndex)
			}
		})
	}

	t.Run("terminal owns alt+left", func(t *testing.T) {
		a, _, _ := navDispatchApp(t)
		hist := append([]navPosition(nil), a.navHistory...)
		idx := a.navIndex
		tw := ui.NewTerminalWidget(nil, nil)
		tw.ID = "nav-test-term"
		a.EditorGroup.OpenPluginTab("terminal:nav-test", "nav-test", ui.NewTerminalTabWidget(tw))
		a.FocusEditor()
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt))
		if got := a.EditorGroup.ActiveFilePath(); got != "terminal:nav-test" {
			t.Fatalf("active tab after alt+left in terminal = %q, want the terminal tab", got)
		}
		if !slices.Equal(a.navHistory, hist) || a.navIndex != idx {
			t.Fatalf("alt+left in terminal changed history: %+v idx %d", a.navHistory, a.navIndex)
		}
	})

	t.Run("modal palette owns alt+left", func(t *testing.T) {
		a, _, bPath := navDispatchApp(t)
		hist := append([]navPosition(nil), a.navHistory...)
		idx := a.navIndex
		a.OpenCommandPalette(false, ":")
		if !a.Root.HasModalOverlay() {
			t.Fatal("palette did not open as a modal overlay")
		}
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt))
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 3}); got != want {
			t.Fatalf("alt+left in palette navigated: %+v, want %+v", got, want)
		}
		if !slices.Equal(a.navHistory, hist) || a.navIndex != idx {
			t.Fatalf("alt+left in palette changed history: %+v idx %d", a.navHistory, a.navIndex)
		}
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	})
}

func TestNavigationHistoryCancelViaPaletteKeepsForward(t *testing.T) {
	a, _, start := navigationTestApp(t)
	bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
	a.navigateToLocation(bPath, 1, 1)
	a.NavigateBack()
	if got := navTestPosition(a); got.Path != start {
		t.Fatalf("setup back = %+v, want start %s", got, start)
	}
	beforePos := navTestPosition(a)
	beforeHist := append([]navPosition(nil), a.navHistory...)
	beforeIdx := a.navIndex

	a.OpenCommandPalette(false, ":")
	if !a.Root.HasModalOverlay() {
		t.Fatal("go-to-line palette did not open")
	}
	a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if a.Root.HasModalOverlay() {
		t.Fatal("escape did not dismiss the palette")
	}
	if got := navTestPosition(a); got != beforePos {
		t.Fatalf("cancel moved position: %+v -> %+v", beforePos, got)
	}
	if !slices.Equal(a.navHistory, beforeHist) || a.navIndex != beforeIdx {
		t.Fatalf("cancel changed history: %+v idx %d, want %+v idx %d", a.navHistory, a.navIndex, beforeHist, beforeIdx)
	}
	a.NavigateForward()
	if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 1, Col: 1}); got != want {
		t.Fatalf("forward after cancel = %+v, want %+v", got, want)
	}
}

func TestNavigationHistoryReferenceSelectionViaPanels(t *testing.T) {
	t.Run("references panel down+enter", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		a.References.OnNavigate = a.navigateToLocation
		bPath := writeNavTarget(t, "b.txt", "b-one\nb-two\nb-three\n")
		a.ShowReferences([]lsp.Location{
			{URI: FileURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 1}}},
			{URI: FileURI(bPath), Range: lsp.Range{Start: lsp.Position{Line: 2, Character: 2}}},
		})
		if len(a.References.Items) != 2 {
			t.Fatalf("reference items = %+v, want 2", a.References.Items)
		}
		a.Root.SetFocus(a.References)
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 2}); got != want {
			t.Fatalf("selected reference = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got := navTestPosition(a); got.Path != start {
			t.Fatalf("back from reference = %+v, want start %s", got, start)
		}
		a.NavigateForward()
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 2, Col: 2}); got != want {
			t.Fatalf("forward to reference = %+v, want %+v", got, want)
		}
	})

	t.Run("problems panel enter", func(t *testing.T) {
		a, _, start := navigationTestApp(t)
		a.Problems.OnNavigate = a.navigateToLocation
		bPath := writeNavTarget(t, "b.txt", "b-one\nb-two\nb-three\n")
		a.Problems.SetItems([]ui.ProblemItem{{File: bPath, Line: 1, Col: 3, Severity: ui.DiagError, Message: "boom"}})
		a.Root.SetFocus(a.Problems)
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 1, Col: 3}); got != want {
			t.Fatalf("selected problem = %+v, want %+v", got, want)
		}
		a.NavigateBack()
		if got := navTestPosition(a); got.Path != start {
			t.Fatalf("back from problem = %+v, want start %s", got, start)
		}
	})
}

func TestNavigationHistoryUntitledReturn(t *testing.T) {
	t.Run("dirty untitled buffer", func(t *testing.T) {
		a, _, _ := navigationTestApp(t)
		bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
		a.EditorGroup.NewFile()
		untitledPath := a.EditorGroup.ActiveFilePath()
		a.EditorGroup.ActiveBuffer().SetLines([]string{"u-one", "u-two", "u-three"})
		a.EditorGroup.ActiveBuffer().Dirty = true
		a.EditorGroup.GoToLineCol(2, 2)

		a.navigateToLocation(bPath, 1, 1)
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: untitledPath, Line: 1, Col: 1}); got != want {
			t.Fatalf("back to untitled = %+v, want %+v", got, want)
		}
		if lines := a.EditorGroup.ActiveBuffer().Lines; !slices.Equal(lines, []string{"u-one", "u-two", "u-three"}) {
			t.Fatalf("untitled lines after back = %q, want the typed content", lines)
		}
		a.NavigateForward()
		if got, want := navTestPosition(a), (navPosition{Path: bPath, Line: 1, Col: 1}); got != want {
			t.Fatalf("forward from untitled = %+v, want %+v", got, want)
		}
	})

	t.Run("untouched placeholder", func(t *testing.T) {
		a, _, _ := navigationTestApp(t)
		bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
		a.EditorGroup.CloseAllTabs()
		untitledPath := a.EditorGroup.ActiveFilePath()

		a.navigateToLocation(bPath, 1, 1)
		a.NavigateBack()
		if got, want := navTestPosition(a), (navPosition{Path: untitledPath, Line: 0, Col: 0}); got != want {
			t.Fatalf("back to placeholder = %+v, want %+v", got, want)
		}
		if lines := a.EditorGroup.ActiveBuffer().Lines; len(lines) != 1 || lines[0] != "" {
			t.Fatalf("placeholder lines after back = %q, want one empty line", lines)
		}
	})
}

// Candidate-added characterization corrected in attempt n=3 to the
// CHECK-confirmed contract for defect NAV-72-1/diff-search-history: the
// actual diff position is a restorable nav position, a diff->diff selection
// records source and destination, and a jump away from a diff records the
// actual diff source immediately before the destination.
func TestNavigationHistoryDiffSearchApplicability(t *testing.T) {
	a, _, _ := navigationTestApp(t)
	a.EditorGroup.OpenDiff("file.txt", diff.FileDiff{}, []string{"old x", "old y"}, []string{"new x", "new y"}, true)
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("diff tab did not activate")
	}

	a.NavigateToSearchMatch("file.txt (diff)", 2, 0)
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatal("diff search navigation left the diff tab")
	}
	if pos, ok := a.currentNavPosition(); !ok || !pos.Diff || pos.Path != "file.txt (diff)" {
		t.Fatalf("current nav position in diff = %+v ok=%v, want the diff position", pos, ok)
	}
	if len(a.navHistory) != 2 || a.navIndex != 1 || !a.navHistory[0].Diff || !a.navHistory[1].Diff ||
		a.navHistory[0].Path != "file.txt (diff)" || a.navHistory[1].Path != "file.txt (diff)" || a.navHistory[1].Line != 1 {
		t.Fatalf("diff->diff selection recorded %+v idx %d, want source and destination diff entries", a.navHistory, a.navIndex)
	}

	bPath := writeNavTarget(t, "b.txt", "b1\nb2\n")
	a.navigateToLocation(bPath, 1, 1)
	wantB := navPosition{Path: bPath, Line: 1, Col: 1}
	if got := navTestPosition(a); got != wantB {
		t.Fatalf("jump from diff = %+v, want %+v", got, wantB)
	}
	last := a.navHistory[len(a.navHistory)-1]
	prev := a.navHistory[len(a.navHistory)-2]
	last.Group = nil // the recorded split view is not part of this assertion
	if last != wantB {
		t.Fatalf("jump from diff recorded last entry %+v, want %+v", last, wantB)
	}
	if !prev.Diff || prev.Path != "file.txt (diff)" {
		t.Fatalf("entry before destination = %+v, want the actual diff source", prev)
	}
	a.NavigateBack()
	if a.EditorGroup.ActiveDiffWidget() == nil {
		t.Fatalf("back from diff-origin jump did not restore the diff tab (position %+v)", navTestPosition(a))
	}
	a.NavigateForward()
	if got := navTestPosition(a); got != wantB {
		t.Fatalf("forward after back to diff = %+v, want %+v", got, wantB)
	}
}

func TestNavigationHistoryLSPRoutesFakeServer(t *testing.T) {
	dir := t.TempDir()
	start := filepath.Join(dir, "start.go")
	target := filepath.Join(dir, "target.go")
	if err := os.WriteFile(start, []byte("package p\ncall()\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package p\nfunc call() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	startPos := navPosition{Path: start, Line: 1, Col: 1}
	targetPos := navPosition{Path: target, Line: 1, Col: 2}

	a := prepareListenTestApp(t)
	a.References.OnNavigate = a.navigateToLocation
	requireNoError(t, a.EditorGroup.OpenFile(start))
	a.EditorGroup.GoToLineCol(2, 2)

	t.Setenv(fakePullServerEnv, "intrafile")
	t.Setenv(fakeNavTargetEnv, FileURI(target))
	t.Setenv(fakePullCapabilitiesEnv, `{"definitionProvider":true,"implementationProvider":true,"typeDefinitionProvider":true,"referencesProvider":true}`)
	exe, err := os.Executable()
	requireNoError(t, err)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe}, Languages: map[string]string{".go": "go"}},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	a.EnsureLSPOpen(start)

	startListenTestEventLoop(t, a)

	navMain := func(fn func() error) {
		t.Helper()
		if err := runExecMain(a, fn); err != nil {
			t.Fatal(err)
		}
	}
	waitPos := func(label string, want navPosition, kickoff func()) {
		t.Helper()
		if kickoff != nil {
			navMain(func() error { kickoff(); return nil })
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			var got navPosition
			navMain(func() error { got = navTestPosition(a); return nil })
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: want %+v, last %+v", label, want, got)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	backToStart := func() {
		navMain(func() error { a.NavigateBack(); return navTestPositionErr(a, startPos) })
	}

	waitPos("implementation", targetPos, func() { a.RequestImplementation(start, "go", 1, 1) })
	backToStart()
	waitPos("typeDefinition", targetPos, func() { a.RequestTypeDefinition(start, "go", 1, 1) })
	backToStart()
	waitPos("definition", targetPos, func() { a.RequestDefinition(start, "go", 1, 1) })
	backToStart()

	navMain(func() error { a.RequestReferences(start, "go", 1, 1); return nil })
	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		navMain(func() error { n = len(a.References.Items); return nil })
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("references: want 2 items, last %d", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	navMain(func() error {
		a.Root.SetFocus(a.References)
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
		a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		return nil
	})
	waitPos("selected reference", targetPos, nil)
	backToStart()
	navMain(func() error { a.NavigateForward(); return navTestPositionErr(a, targetPos) })
}

func navTestPositionErr(a *App, want navPosition) error {
	if got := navTestPosition(a); got != want {
		return errNavPosition{got, want}
	}
	return nil
}

type errNavPosition struct{ got, want navPosition }

func (e errNavPosition) Error() string {
	return fmt.Sprintf("nav position %+v, want %+v", e.got, e.want)
}
