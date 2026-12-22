package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/render"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestNavigationGrace(t *testing.T) {
	a, b, c := lsp.Location{URI: FileURI("a")}, lsp.Location{URI: FileURI("b")}, lsp.Location{URI: FileURI("c")}
	primary := locationReply{0, []lsp.Location{a, b}}
	secondary := locationReply{1, []lsp.Location{b, b}}
	third := locationReply{2, []lsp.Location{c}}
	empty := locationReply{0, nil}
	for _, grace := range []time.Duration{0, 100 * time.Millisecond} {
		replies := make(chan locationReply, 2)
		replies <- primary
		replies <- third
		got := collectLocations(t.Context(), replies, 3, grace)
		want := []lsp.Location{a, b, c}
		if grace == 0 {
			want = want[:2]
		}
		if !slices.Equal(got, want) {
			t.Fatalf("queued replies with %v grace = %v", grace, got)
		}
	}
	for _, tc := range []struct {
		name    string
		grace   int
		replies []locationReply
		want    []lsp.Location
		ms      int
	}{
		{"primary first", 100, []locationReply{primary, third}, []lsp.Location{a, b}, 0},
		{"primary during grace", 100, []locationReply{third, secondary, primary}, []lsp.Location{a, b, c}, 60},
		{"one deadline", 100, []locationReply{third, secondary}, []lsp.Location{b, c}, 100},
		{"no wait", 0, []locationReply{third, primary}, []lsp.Location{c}, 0},
		{"empty primary", 100, []locationReply{empty, secondary}, []lsp.Location{b}, 30},
		{"empty primary during grace", 100, []locationReply{third, empty}, []lsp.Location{c}, 30},
		{"all empty", 100, []locationReply{empty, {rank: 1}, {rank: 2}}, nil, 60},
		{"cancel", 100, nil, nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				replies := make(chan locationReply, 3)
				ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
				defer cancel()
				for i, reply := range tc.replies {
					time.AfterFunc(time.Duration(i)*30*time.Millisecond, func() { replies <- reply })
				}
				start := time.Now()
				got := collectLocations(ctx, replies, 3, time.Duration(tc.grace)*time.Millisecond)
				if !slices.Equal(got, tc.want) || time.Since(start) != time.Duration(tc.ms)*time.Millisecond {
					t.Fatalf("got %v after %v, want %v at %dms", got, time.Since(start), tc.want, tc.ms)
				}
			})
		})
	}
}

func TestMultiLSPNavigation(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	a.Root.SetFocus(a.EditorGroup)
	a.Settings.LSP.ProviderGracePeriod = 0
	a.RequestDefinition(path, "go", 0, 1)
	reply := syncFailureEvent(t, sim).(*LocationResult)
	moveCursor(a, 0, 0)
	a.handleLocations(reply)
	if a.Root.HasOverlay() {
		t.Fatal("stale request opened menu")
	}
	moveCursor(a, 0, 1)
	open := func() *ui.LocationMenu {
		t.Helper()
		a.RequestDefinition(path, "go", 0, 1)
		a.handleLocations(syncFailureEvent(t, sim).(*LocationResult))
		menu, ok := a.Root.TopOverlayWidget().(*ui.LocationMenu)
		if !ok || len(menu.Config.Items) != 2 || menu.SelectedIndex() != 0 {
			t.Fatal("missing location choices from secondary")
		}
		return menu
	}
	key := func(k tcell.Key) { a.Root.HandleEvent(tcell.NewEventKey(k, "", 0)) }
	open()
	a.PasteText("ignored")
	if a.EditorGroup.ActiveBuffer().Lines[0] != "s" {
		t.Fatal("pasted into the editor behind the menu")
	}
	key(tcell.KeyDown)
	key(tcell.KeyEscape)
	if _, col := a.EditorGroup.ActiveCursor(); col != 1 || a.Root.Focused != a.EditorGroup {
		t.Fatal("dismissal changed cursor or focus")
	}
	open()
	key(tcell.KeyDown)
	key(tcell.KeyEnter)
	if _, col := a.EditorGroup.ActiveCursor(); col != 0 || a.Root.HasOverlay() {
		t.Fatal("second destination not selected")
	}
	moveCursor(a, 0, 1)
	menu := open()
	menu.Render(ui.NewRenderSurface(new(render.Renderer).NextFrame(54, 10), ui.Rect{W: 54, H: 10}))
	r := menu.GetRect()
	a.Root.HandleEvent(tcell.NewEventMouse(r.X+1, r.Y+1, tcell.Button1, 0))
	if _, col := a.EditorGroup.ActiveCursor(); col != 0 || a.Root.HasOverlay() {
		t.Fatal("click missed second destination")
	}
	moveCursor(a, 0, 1)
	open()
	a.lspDocs.beginRestart("extra", true)
	key(tcell.KeyDown)
	key(tcell.KeyEnter)
	if _, col := a.EditorGroup.ActiveCursor(); col != 1 || a.Root.HasOverlay() {
		t.Fatal("selected a stale result after restart")
	}
}

func TestLocationColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.go")
	requireNoError(t, os.WriteFile(path, []byte(strings.Repeat("a", 65536)+"\n😀 x"), 0o600))
	uri := FileURI(path)
	columns := locationColumns(t.Context(), []lsp.Location{
		{URI: uri, Range: utf16Edit(1, 3, 4, "").Range},
		{URI: uri, Range: utf16Edit(1, 2, 3, "").Range},
	})
	if columns[0] != 2 || columns[1] != 1 {
		t.Fatalf("columns = %v", columns)
	}
}

func TestNavigationRejectsReloadedDestination(t *testing.T) {
	a := completionTestApp(t, "dest.go", "target")
	dest := a.EditorGroup.ActiveFilePath()
	requireNoError(t, a.EditorGroup.OpenFile(dest))
	source := filepath.Join(filepath.Dir(dest), "source.go")
	requireNoError(t, os.WriteFile(source, []byte("source"), 0o600))
	requireNoError(t, a.EditorGroup.OpenFile(source))
	open := func() *ui.LocationMenu {
		buf := a.editorBuffer()
		a.navigation = &navigationRequest{cancel: func() {}, group: a.EditorGroup, buf: buf, version: buf.Version(), targets: []lspDocumentTarget{{path: source}}}
		a.handleLocations(&LocationResult{request: a.navigation, Locations: []lsp.Location{{URI: FileURI(dest)}, {URI: FileURI(source)}}})
		return a.Root.TopOverlayWidget().(*ui.LocationMenu)
	}
	menu := open()
	requireNoError(t, os.WriteFile(dest, []byte("new\ntarget"), 0o600))
	menu.OnSelect(0)
	if a.EditorGroup.ActiveFilePath() != source || a.Root.HasOverlay() {
		t.Fatal("opened a destination with a pending disk change")
	}
	menu = open()
	if !a.EditorGroup.ReloadFile(dest) {
		t.Fatal("reload failed")
	}
	menu.OnSelect(0)
	if a.EditorGroup.ActiveFilePath() != source || a.Root.HasOverlay() {
		t.Fatal("opened a reloaded destination")
	}
	version := a.editorBufferForPath(dest).Version()
	open().OnSelect(0)
	if a.EditorGroup.ActiveFilePath() != dest || a.editorBuffer().Version() != version {
		t.Fatal("unchanged destination was skipped or reloaded")
	}
}

func TestApplyLocationResultRejectsPendingDiskChange(t *testing.T) {
	a := completionTestApp(t, "dest.go", "target")
	dest := a.EditorGroup.ActiveFilePath()
	requireNoError(t, a.EditorGroup.OpenFile(dest))
	source := filepath.Join(filepath.Dir(dest), "source.go")
	requireNoError(t, os.WriteFile(source, []byte("source"), 0o600))
	requireNoError(t, a.EditorGroup.OpenFile(source))

	// The clean destination buffer now has a pending disk change: the
	// shared opener must reject instead of reloading it under the stale
	// location.
	requireNoError(t, os.WriteFile(dest, []byte("new\ntarget"), 0o600))
	loc := lsp.Location{URI: FileURI(dest), Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1}}}
	if a.applyLocationResultAt(dest, loc) {
		t.Fatal("navigated despite a pending disk change")
	}
	if a.EditorGroup.ActiveFilePath() != source {
		t.Fatal("rejected navigation switched tabs")
	}
	if a.Status.Notification == "" || !strings.Contains(a.Status.Notification, "dest.go") {
		t.Fatalf("stale destination rejection reported no warning, notification = %q", a.Status.Notification)
	}

	if !a.EditorGroup.ReloadFile(dest) {
		t.Fatal("reload failed")
	}
	version := a.editorBufferForPath(dest).Version()
	if !a.applyLocationResultAt(dest, loc) {
		t.Fatal("navigation after reload failed")
	}
	if a.EditorGroup.ActiveFilePath() != dest {
		t.Fatal("navigation did not switch to the destination")
	}
	if a.editorBufferForPath(dest).Version() != version {
		t.Fatal("navigation reloaded an unchanged open buffer")
	}
}

func TestPasteDefersLocationResultInterrupt(t *testing.T) {
	a := prepareListenTestApp(t)
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest.go")
	requireNoError(t, os.WriteFile(dest, []byte("target"), 0o600))
	source := filepath.Join(dir, "source.go")
	requireNoError(t, os.WriteFile(source, []byte("source"), 0o600))
	requireNoError(t, a.EditorGroup.OpenFile(dest))
	requireNoError(t, a.EditorGroup.OpenFile(source))

	buf := a.editorBuffer()
	a.navigation = &navigationRequest{cancel: func() {}, group: a.EditorGroup, buf: buf, version: buf.Version(), targets: []lspDocumentTarget{{path: source}}}
	result := &LocationResult{request: a.navigation, Locations: []lsp.Location{{URI: FileURI(dest)}}}
	for _, event := range []tcell.Event{
		tcell.NewEventPaste(true),
		tcell.NewEventInterrupt(result),
		tcell.NewEventPaste(false),
	} {
		requireNoError(t, a.Screen.PostEvent(event))
	}
	startListenTestEventLoop(t, a)
	requireNoError(t, runExecMain(a, func() error {
		if got := a.EditorGroup.ActiveFilePath(); got != dest {
			return fmt.Errorf("location reply consumed by the empty paste was lost: active file = %q, want %q", got, dest)
		}
		return nil
	}))
}

func TestPrepareImplementationListReadsClosedFileLabelsInBackground(t *testing.T) {
	a := completionTestApp(t, "source.go", "package x")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	sim.SetSize(80, 24)
	a.Screen = term.NewTcellScreenFrom(sim)

	closed := filepath.Join(t.TempDir(), "Impl.cs")
	requireNoError(t, os.WriteFile(closed, []byte("interface ITarget {}\nclass Foo : ITarget {}\n"), 0o600))
	source := a.EditorGroup.ActiveFilePath()
	buf := a.editorBuffer()
	r := &navigationRequest{cancel: func() {}, group: a.EditorGroup, buf: buf, version: buf.Version(), targets: []lspDocumentTarget{{path: source}}}
	a.navigation = r
	a.prepareImplementationList(r, []lsp.Location{
		{URI: FileURI(closed), Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 6}, End: lsp.Position{Line: 1, Character: 9}}},
		{URI: FileURI(closed), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 10}, End: lsp.Position{Line: 0, Character: 17}}},
	})

	interrupt := make(chan *implementationListResult, 1)
	go func() {
		for {
			ev := a.Screen.PollEvent()
			if in, ok := ev.(*tcell.EventInterrupt); ok {
				if result, ok := in.Data().(*implementationListResult); ok {
					interrupt <- result
					return
				}
			}
		}
	}()
	var result *implementationListResult
	select {
	case result = <-interrupt:
	case <-time.After(10 * time.Second):
		t.Fatal("background label preparation did not deliver a result")
	}
	if len(result.items) != 2 {
		t.Fatalf("prepared %d items, want 2", len(result.items))
	}
	for i, want := range []string{"Foo", "ITarget"} {
		if !strings.HasPrefix(result.items[i].Label, want+" — ") {
			t.Fatalf("item %d label = %q, want name %q extracted from the closed file", i, result.items[i].Label, want)
		}
	}

	a.showImplementationList(result)
	if !a.Root.HasModalOverlay() {
		t.Fatal("implementation dialog was not shown for the current request")
	}
}

// The request goroutine must not cancel the navigation context when it
// posts the location result: the implementation label worker runs after
// that post and shares the context, so cancelling there loses the picker.
func TestImplementationPickerShownAfterRequestCompletes(t *testing.T) {
	a := prepareListenTestApp(t)
	path := filepath.Join(t.TempDir(), "a.go")
	requireNoError(t, os.WriteFile(path, []byte("s"), 0o644))
	requireNoError(t, a.EditorGroup.OpenFile(path))
	exe, err := os.Executable()
	requireNoError(t, err)
	langs := map[string]string{".go": "go"}
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{exe, "fake-completion:go"}, Languages: langs},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	t.Cleanup(a.CloseTasks)
	moveCursor(a, 0, 1)
	a.NotifyLSPOpen(path, "go", []string{""})
	a.NotifyLSPChange(path, "go", []string{"s"})
	startListenTestEventLoop(t, a)
	requireNoError(t, runExecMain(a, func() error {
		a.requestLocation("textDocument/implementation", path, "go", 0, 1)
		return nil
	}))
	deadline := time.Now().Add(10 * time.Second)
	for {
		var shown bool
		requireNoError(t, runExecMainTimeout(a, func() error {
			shown = a.Root.HasModalOverlay()
			return nil
		}, 5*time.Second))
		if shown {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("implementation picker was not shown after the request completed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestShowImplementationListDropsSupersededRequest(t *testing.T) {
	a := completionTestApp(t, "source.go", "package x")
	r := &navigationRequest{cancel: func() {}, group: a.EditorGroup}
	a.showImplementationList(&implementationListResult{
		request: r,
		items:   []widgets.SelectItem{{ID: "0", Label: "Foo"}},
		targets: []implementationTarget{{path: "x.go"}},
	})
	if a.Root.HasModalOverlay() {
		t.Fatal("superseded implementation list was shown")
	}
}
