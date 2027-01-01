package ui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestEditorGroupOpenFileErrors(t *testing.T) {
	for _, state := range []string{"directory", "reload-directory", "reload-missing"} {
		t.Run(state, func(t *testing.T) {
			g := NewEditorGroupWidget(nil, 4, false, "extended")
			path := filepath.Join(t.TempDir(), "file.txt")
			if state != "directory" {
				if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := g.OpenFile(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				g.NewFile()
			}
			if state != "reload-missing" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			err := g.OpenFile(path)
			if state == "reload-missing" {
				if err != nil || g.tabs[g.active].FilePath != path {
					t.Fatalf("missing file: error = %v, active path = %q", err, g.tabs[g.active].FilePath)
				}
			} else if err == nil || errors.Is(err, os.ErrNotExist) {
				t.Fatalf("OpenFile = %v, want a non-ENOENT error", err)
			}
		})
	}
}

func TestEditorGroupFailedReloadStillSwitchesTab(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	if err := g.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	g.NewFile()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not prevent reads on this platform or user")
	}
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	if err := g.OpenFile(path); err == nil {
		t.Fatal("reload succeeded")
	}
	tab := g.tabs[g.active]
	if tab.FilePath != path || tab.Preview {
		t.Fatalf("active tab = %+v, want committed file tab", tab)
	}
}

func TestInitialTabIsVirtual(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	if !g.tabs[0].Virtual {
		t.Fatal("expected initial tab to be virtual")
	}
}

func TestNewFileAlwaysCreatesTab(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	if len(g.tabs) != 1 || g.tabs[0].FilePath != "untitled" {
		t.Fatal("expected initial untitled tab")
	}

	g.tabs[0].Buf.Lines = []string{"some content"}
	g.tabs[0].Buf.Dirty = true

	g.NewFile()
	if len(g.tabs) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(g.tabs))
	}
	if g.tabs[1].FilePath != "untitled-2" {
		t.Errorf("expected 'untitled-2', got %q", g.tabs[1].FilePath)
	}
	if g.active != 1 {
		t.Errorf("expected active tab 1, got %d", g.active)
	}
}

func TestNewFileFromTextFillsTheStartupPlaceholder(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")

	g.NewFileFromText("one\r\ntwo\r\n")
	if len(g.tabs) != 1 || g.tabs[0].FilePath != "untitled" {
		t.Fatalf("tabs = %d, first %q; want the untitled placeholder filled", len(g.tabs), g.tabs[0].FilePath)
	}
	buf := g.tabs[0].Buf
	if !slices.Equal(buf.Lines, []string{"one", "two"}) || buf.LineEnding != "\r\n" || buf.Dirty {
		t.Fatalf("buffer = %q ending %q dirty %v, want [one two] CRLF clean", buf.Lines, buf.LineEnding, buf.Dirty)
	}
	if !g.tabs[0].Virtual {
		t.Fatal("piped text should stay unsaved (virtual)")
	}
}

func TestNewFileFromTextKeepsOpenTabs(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.tabs[0].Buf.Lines = []string{"typed"}
	g.tabs[0].Buf.Dirty = true

	g.NewFileFromText("piped\n")
	if len(g.tabs) != 2 || g.tabs[1].FilePath != "untitled-2" || g.active != 1 {
		t.Fatalf("tabs = %d, active %d; want a new active untitled-2 tab", len(g.tabs), g.active)
	}
	if g.tabs[0].Buf.Lines[0] != "typed" || g.tabs[1].Buf.Lines[0] != "piped" {
		t.Fatalf("tab contents = %q, %q", g.tabs[0].Buf.Lines, g.tabs[1].Buf.Lines)
	}
}

func TestNewFileSequentialNaming(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")

	g.NewFile()
	g.NewFile()
	g.NewFile()

	if len(g.tabs) != 4 {
		t.Fatalf("expected 4 tabs, got %d", len(g.tabs))
	}
	expected := []string{"untitled", "untitled-2", "untitled-3", "untitled-4"}
	for i, want := range expected {
		if g.tabs[i].FilePath != want {
			t.Errorf("tab %d: got %q, want %q", i, g.tabs[i].FilePath, want)
		}
	}
}

func TestNewFileReusesNameAfterClose(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.NewFile() // untitled-2

	g.SwitchTab(0)
	g.CloseTab()

	if g.tabs[0].FilePath != "untitled-2" {
		t.Fatalf("expected remaining tab 'untitled-2', got %q", g.tabs[0].FilePath)
	}

	g.NewFile()
	names := make(map[string]bool)
	for _, tab := range g.tabs {
		names[tab.FilePath] = true
	}
	if !names["untitled"] {
		t.Error("expected 'untitled' to be reused after close")
	}
}

func TestEditorGroupOpenFileNotFound(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	var errMsg string
	g.OnError = func(msg string) { errMsg = msg }

	path := "/nonexistent/path/file.txt"
	requireNoError(t, g.OpenFile(path))

	if errMsg != "" {
		t.Fatalf("unexpected error for new file: %s", errMsg)
	}
	if g.tabs[g.active].FilePath != path {
		t.Fatalf("expected tab with path %q, got %q", path, g.tabs[g.active].FilePath)
	}
	if g.tabs[g.active].Buf.Lines[0] != "" {
		t.Fatal("expected empty buffer for new file")
	}
}

func TestEditorGroupOpenFileSuccess(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	requireNoError(t, os.WriteFile(path, []byte("hello\nworld"), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	var errMsg string
	g.OnError = func(msg string) { errMsg = msg }

	requireNoError(t, g.OpenFile(path))

	if errMsg != "" {
		t.Fatalf("unexpected error: %s", errMsg)
	}
	if len(g.tabs) != 1 {
		t.Fatalf("expected 1 tab replacing untitled, got %d", len(g.tabs))
	}
	if g.tabs[g.active].FilePath != path {
		t.Fatalf("expected active tab to be %s, got %s", path, g.tabs[g.active].FilePath)
	}
}

func TestEditorGroupOpenFileKeepsTouchedUntitled(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	requireNoError(t, os.WriteFile(path, []byte("hello"), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.tabs[0].Buf.Lines = []string{"typed text"}
	g.tabs[0].Buf.Dirty = true

	requireNoError(t, g.OpenFile(path))

	if len(g.tabs) != 2 {
		t.Fatalf("expected 2 tabs when untitled is dirty, got %d", len(g.tabs))
	}
	if g.tabs[0].FilePath != "untitled" || g.tabs[1].FilePath != path {
		t.Fatalf("expected [untitled, %s], got [%s, %s]", path, g.tabs[0].FilePath, g.tabs[1].FilePath)
	}
}

func TestEditorGroupOpenFileKeepsNewFileTab(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	requireNoError(t, os.WriteFile(path, []byte("hello"), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.NewFile()
	g.SwitchTab(0)
	g.CloseTab()

	requireNoError(t, g.OpenFile(path))

	if len(g.tabs) != 2 {
		t.Fatalf("expected 2 tabs when user created new file, got %d", len(g.tabs))
	}
	if g.tabs[0].FilePath != "untitled-2" || g.tabs[1].FilePath != path {
		t.Fatalf("expected [untitled-2, %s], got [%s, %s]", path, g.tabs[0].FilePath, g.tabs[1].FilePath)
	}
}

func TestEditorGroupOpenFileKeepsPinnedPlaceholder(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	requireNoError(t, os.WriteFile(path, []byte("hello"), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	g.TogglePinTab()

	requireNoError(t, g.OpenFile(path))

	if len(g.tabs) != 2 {
		t.Fatalf("expected 2 tabs when placeholder is pinned, got %d", len(g.tabs))
	}
	if g.tabs[0].FilePath != "untitled" || g.tabs[1].FilePath != path {
		t.Fatalf("expected [untitled, %s], got [%s, %s]", path, g.tabs[0].FilePath, g.tabs[1].FilePath)
	}
	if g.pinnedCount != 1 {
		t.Fatalf("expected pinnedCount to remain 1, got %d", g.pinnedCount)
	}
	if g.IsActiveTabPinned() {
		t.Fatal("expected newly opened tab to not be pinned")
	}
}

func TestOpenFileWithErrorHandlerRejectsMissingNewFile(t *testing.T) {
	g := NewEditorGroupWidget(nil, 4, false, "extended")
	missing := filepath.Join(t.TempDir(), "missing.txt")
	var reported string
	err := g.OpenFileWithErrorHandler(missing, func(msg string) { reported = msg })
	if err == nil {
		t.Fatal("OpenFileWithErrorHandler on a missing path unexpectedly succeeded")
	}
	if reported == "" {
		t.Fatal("missing-path error was not reported through the handler")
	}
	if got := g.workingFileTabIndex(missing); got >= 0 {
		t.Fatalf("missing path opened as tab %d, want no new tab", got)
	}

	// Ordinary OpenFile still creates a new document for a missing path.
	requireNoError(t, g.OpenFile(missing))
	if got := g.workingFileTabIndex(missing); got < 0 {
		t.Fatal("OpenFile no longer creates a new tab for a missing path")
	}
}

func TestOpenFileWithErrorHandlerRejectsUnreadableImageWithoutTab(t *testing.T) {
	// PNG magic passes sniffing as an image, but the truncated body fails
	// DecodeConfig in the constructor.
	path := filepath.Join(t.TempDir(), "broken.png")
	requireNoError(t, os.WriteFile(path, append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("garbage")...), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	var reported string
	err := g.OpenFileWithErrorHandler(path, func(msg string) { reported = msg })
	if err == nil {
		t.Fatal("OpenFileWithErrorHandler on an unreadable image unexpectedly succeeded")
	}
	if reported == "" {
		t.Fatal("image error was not reported through the handler")
	}
	hasTab := func(group *EditorGroupWidget) bool {
		for _, tab := range group.tabs {
			if tab.FilePath == path {
				return true
			}
		}
		return false
	}
	if hasTab(g) {
		t.Fatal("unreadable image opened a tab, want no tab")
	}

	// Ordinary OpenFile still commits the error tab and returns the error.
	g2 := NewEditorGroupWidget(nil, 4, false, "extended")
	if err := g2.OpenFile(path); err == nil {
		t.Fatal("OpenFile on an unreadable image unexpectedly succeeded")
	}
	if !hasTab(g2) {
		t.Fatal("OpenFile no longer commits the error tab for an unreadable image")
	}
}

type closableBinaryWidget struct {
	*BinaryFileWidget
	closed *bool
}

func (w closableBinaryWidget) Close() { *w.closed = true }

func TestOpenFileWithErrorHandlerRejectsMissingBinaryPluginTarget(t *testing.T) {
	var callbackPath string
	var closed bool
	setup := func(t *testing.T) (*EditorGroupWidget, string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "data.bin")
		requireNoError(t, os.WriteFile(path, []byte{0x00, 0x01, 0x02}, 0644))
		g := NewEditorGroupWidget(nil, 4, false, "extended")
		closed = false
		callbackPath = ""
		g.OnContentTabClose = func(id string) { callbackPath = id }
		// The handler deletes the target (as a racing external process would
		// after sniffing/stat) and still claims it without reading the disk.
		g.FileHandler = func(p string, _ []byte) Widget {
			_ = os.Remove(p)
			return closableBinaryWidget{BinaryFileWidget: NewBinaryFileWidget(p), closed: &closed}
		}
		return g, path
	}
	hasTab := func(g *EditorGroupWidget, path string) bool {
		for _, tab := range g.tabs {
			if tab.FilePath == path {
				return true
			}
		}
		return false
	}

	g, path := setup(t)
	var reported string
	if err := g.OpenFileWithErrorHandler(path, func(msg string) { reported = msg }); err == nil {
		t.Fatal("symbol-specific load of a missing plugin-claimed binary unexpectedly succeeded")
	}
	if reported == "" {
		t.Fatal("missing-target error was not reported through the handler")
	}
	if hasTab(g, path) {
		t.Fatal("missing plugin-claimed target opened a tab, want no tab")
	}
	if !closed {
		t.Fatal("uncommitted handler content was not closed on rejection")
	}
	if callbackPath != path {
		t.Fatalf("OnContentTabClose got %q, want %q (handler registration rollback)", callbackPath, path)
	}

	// Ordinary OpenFile still lets the handler commit its tab.
	g2, path2 := setup(t)
	requireNoError(t, g2.OpenFile(path2))
	if !hasTab(g2, path2) {
		t.Fatal("OpenFile no longer commits the plugin-claimed tab")
	}
	if closed || callbackPath != "" {
		t.Fatal("committed handler tab was rolled back by ordinary OpenFile")
	}
}

func TestOpenFileWithErrorHandlerRollbackKeepsOtherContentView(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.bin")
	requireNoError(t, os.WriteFile(path, []byte{0x00, 0x01, 0x02}, 0644))

	g1 := NewEditorGroupWidget(nil, 4, false, "extended")
	g2 := NewEditorGroupWidget(nil, 4, false, "extended")
	related := func() []*EditorGroupWidget { return []*EditorGroupWidget{g1, g2} }
	g1.RelatedGroups = related
	g2.RelatedGroups = related

	calls := 0
	closedA, closedB := false, false
	callbacks := 0
	handler := func(p string, _ []byte) Widget {
		calls++
		if calls == 1 {
			return closableBinaryWidget{BinaryFileWidget: NewBinaryFileWidget(p), closed: &closedA}
		}
		_ = os.Remove(p)
		return closableBinaryWidget{BinaryFileWidget: NewBinaryFileWidget(p), closed: &closedB}
	}
	g1.FileHandler = handler
	g2.FileHandler = handler
	g2.OnContentTabClose = func(string) { callbacks++ }

	requireNoError(t, g1.OpenFile(path))
	if err := g2.OpenFileWithErrorHandler(path, func(string) {}); err == nil {
		t.Fatal("second opening of a missing plugin-claimed target unexpectedly succeeded")
	}
	if !closedB {
		t.Fatal("rejected second handler content was not closed")
	}
	if callbacks != 0 {
		t.Fatalf("OnContentTabClose fired %d times, want 0 while the first split still shows the file", callbacks)
	}
	if closedA {
		t.Fatal("the still-open first panel was closed")
	}
	found := false
	for _, tab := range g1.tabs {
		if tab.FilePath == path && tab.Content != nil {
			found = true
		}
	}
	if !found {
		t.Fatal("first split no longer shows the plugin panel")
	}
}

func TestOpenFileWithErrorHandlerRejectsBrokenExistingContentTab(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.png")
	requireNoError(t, os.WriteFile(broken, append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("garbage")...), 0644))
	other := filepath.Join(dir, "other.txt")
	requireNoError(t, os.WriteFile(other, []byte("other\n"), 0644))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	// Ordinary OpenFile commits the error tab; switch away to a text tab.
	if err := g.OpenFile(broken); err == nil {
		t.Fatal("OpenFile on an unreadable image unexpectedly succeeded")
	}
	brokenIdx := -1
	for i := range g.tabs {
		if g.tabs[i].FilePath == broken {
			brokenIdx = i
			g.tabs[i].Preview = false
		}
	}
	if brokenIdx < 0 {
		t.Fatal("broken image tab was not committed by OpenFile")
	}
	requireNoError(t, g.OpenFile(other))
	if g.tabs[brokenIdx].FilePath != broken {
		t.Fatal("opening the text file replaced the broken image tab")
	}
	g.tabs[brokenIdx].Preview = true
	activeBefore := g.active

	var reported string
	if err := g.OpenFileWithErrorHandler(broken, func(msg string) { reported = msg }); err == nil {
		t.Fatal("symbol-specific load of a broken existing tab unexpectedly succeeded")
	}
	if reported == "" {
		t.Fatal("broken-target error was not reported through the handler")
	}
	if g.active != activeBefore {
		t.Fatalf("rejected open switched the active tab %d -> %d", activeBefore, g.active)
	}
	if !g.tabs[brokenIdx].Preview {
		t.Fatal("rejected open cleared Preview on the broken tab")
	}

	// Ordinary OpenFile still activates the tab, clears Preview, and
	// returns the error.
	if err := g.OpenFile(broken); err == nil {
		t.Fatal("OpenFile on a broken image unexpectedly succeeded")
	}
	if g.active != brokenIdx {
		t.Fatalf("OpenFile active tab = %d, want broken tab %d", g.active, brokenIdx)
	}
	if g.tabs[brokenIdx].Preview {
		t.Fatal("OpenFile no longer clears Preview on the broken tab")
	}
}

func TestOpenFileWithErrorHandlerFailedReloadKeepsActiveTab(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 0000 does not prevent reads on this platform or user")
	}
	path := filepath.Join(t.TempDir(), "file.txt")
	requireNoError(t, os.WriteFile(path, []byte("hello"), 0600))

	g := NewEditorGroupWidget(nil, 4, false, "extended")
	requireNoError(t, g.OpenFile(path))
	targetIdx := g.active
	g.NewFile()
	activeBefore := g.active
	g.tabs[targetIdx].Preview = true

	requireNoError(t, os.Chmod(path, 0000))
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })

	var reported string
	if err := g.OpenFileWithErrorHandler(path, func(msg string) { reported = msg }); err == nil {
		t.Fatal("symbol-specific reload of an unreadable file unexpectedly succeeded")
	}
	if reported == "" {
		t.Fatal("reload error was not reported through the handler")
	}
	if g.active != activeBefore {
		t.Fatalf("rejected reload switched the active tab %d -> %d", activeBefore, g.active)
	}
	if !g.tabs[targetIdx].Preview {
		t.Fatal("rejected reload cleared Preview on the target tab")
	}

	// Ordinary OpenFile still switches to the tab and returns the error.
	if err := g.OpenFile(path); err == nil {
		t.Fatal("reload of an unreadable file unexpectedly succeeded")
	}
	if g.active != targetIdx {
		t.Fatalf("OpenFile active tab = %d, want %d", g.active, targetIdx)
	}
	if g.tabs[targetIdx].Preview {
		t.Fatal("OpenFile no longer clears Preview on the target tab")
	}
}
