package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/core/undo"
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func newBlameTestHarness(t *testing.T) *gitGutterTestHarness {
	t.Helper()
	h := newDefaultBlameHarness(t)
	h.a.Settings.Editor.InlineBlame = true
	return h
}

func newDefaultBlameHarness(t *testing.T) *gitGutterTestHarness {
	t.Helper()
	h := newGitGutterTestHarness(t)
	h.a.Repository.SetDirs([]string{filepath.Dir(h.a.EditorGroup.ActiveFilePath())})
	h.a.Repository.RefreshNow(RepositoryWorktree)
	h.a.blame.debounce = NewTask[blameKey](h.a, asynctask.TaskOptions{
		Delay: blameDelay, Clock: &h.clock,
		Run: func(fn func()) { h.work = append(h.work, fn) },
	})
	h.a.blame.read = NewTask[*git.BlameInfo](h.a, asynctask.TaskOptions{
		Run: func(fn func()) { h.work = append(h.work, fn) },
	})
	return h
}

func blameText(a *App) string {
	for _, segment := range a.Status.LeftSegments() {
		if segment.ID == "blame" {
			return segment.Text
		}
	}
	return ""
}

func settleBlame(t *testing.T, h *gitGutterTestHarness) {
	t.Helper()
	h.clock.advance(blameDelay)
	h.run(t)()
	h.run(t)()
}

func TestInlineBlameOptIn(t *testing.T) {
	h := newDefaultBlameHarness(t)
	a := h.a
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	a.SyncBlame()
	settleBlame(t, h)
	status := blameText(a)
	if !strings.Contains(status, "Test") || blameGhostCount(a, 0) != 0 || a.blame.hoverTooltip != "" {
		t.Fatal("default settings should show blame only in the status bar")
	}

	a.ToggleInlineBlame()
	saved, err := a.readSettings()
	if err != nil || !saved.Editor.InlineBlame || !strings.Contains(blameEditorRow(t, a, 0), "Test") {
		t.Fatalf("enabling blame should persist and annotate the current line: %v", err)
	}
	a.ToggleInlineBlame()
	if blameText(a) != status || a.blame.hoverTooltip != "" || strings.Contains(blameEditorRow(t, a, 0), "Test") {
		t.Fatal("disabling inline blame should preserve only status-bar attribution")
	}

	a.ApplySettings(saved)
	a.EditorGroup.Editor.Cursor.Line = 1
	a.SyncBlame()
	h.clock.advance(blameDelay)
	h.run(t)()
	deliver := h.run(t)
	a.ReloadSettings()
	deliver()
	if a.Settings.Editor.InlineBlame || !strings.Contains(blameText(a), "Test") || blameGhostCount(a, 1) != 0 || a.blame.hoverTooltip != "" {
		t.Fatal("late result should update only status-bar blame")
	}
}

func TestBlameKeyDeduplicatesPendingAndCompletedWork(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	a.SyncBlame()
	h.clock.advance(blameDelay - time.Millisecond)
	a.SyncBlame()
	if len(h.work) != 0 {
		t.Fatal("blame started before the delay elapsed")
	}
	h.clock.advance(time.Millisecond)
	trigger := h.run(t)
	a.SyncBlame()
	if a.blame.read.Pending() {
		t.Fatal("blame read started before UI delivery")
	}
	trigger()
	a.SyncBlame()
	h.run(t)()
	if !strings.Contains(blameText(a), "Test") {
		t.Fatalf("committed line blame = %q", blameText(a))
	}
	a.EditorGroup.Editor.Cursor.Col++
	a.SyncBlame()
	a.Repository.RefreshNow(RepositoryWorktree)
	a.SyncBlame()
	h.clock.advance(blameDelay)
	if len(h.work) != 0 || a.blame.debounce.Pending() || a.blame.read.Pending() {
		t.Fatal("cursor column or unchanged repository refresh restarted completed blame")
	}
}

func blameEditorRow(t *testing.T, a *App, line int) string {
	t.Helper()
	e := a.EditorGroup.Editor
	r := e.GetRect()
	if r.W < 80 {
		e.SetRect(ui.Rect{W: 100, H: 10})
		e.Viewport.Width, e.Viewport.Height = 100, 10
	}
	r = e.GetRect()
	grid := make([][]term.Cell, r.H)
	for y := range grid {
		grid[y] = make([]term.Cell, r.W)
	}
	e.Render(ui.NewRenderSurface(grid, ui.Rect{W: r.W, H: r.H}))
	var sb strings.Builder
	for x := e.GutterWidth(); x < r.W; x++ {
		sb.WriteRune(grid[line][x].Ch)
	}
	return strings.TrimRight(sb.String(), " ")
}

func TestBlameInlineHintTracksCurrentLineAndClears(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	a.SyncBlame()
	settleBlame(t, h)
	row := blameEditorRow(t, a, 0)
	if !strings.Contains(row, icons.Get(a.Settings.Appearance.Icons, icons.GitMerge)+"  Test,") {
		t.Fatalf("inline blame row = %q", row)
	}
	if a.blame.info == nil || a.blame.info.Hash == "" {
		t.Fatal("SHA for the blame tooltip was not captured")
	}

	a.EditorGroup.Editor.Cursor.Line = 1
	a.SyncBlame()
	if blameGhostCount(a, 0) != 0 {
		t.Fatal("moving off the line kept its inline hint")
	}
	settleBlame(t, h)
	if row := blameEditorRow(t, a, 1); !strings.Contains(row, "Test") {
		t.Fatalf("inline blame row on line 2 = %q", row)
	}

	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 1, Col: 0, Rune: 'X'})
	a.SyncBlame()
	if blameGhostCount(a, 1) != 0 {
		t.Fatal("editing the line kept its inline hint")
	}
}

func TestBlameFollowsGroupOnSameLine(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	left := a.EditorGroup
	path := left.ActiveFilePath()
	left.SetDecorations("plugin:test", path, []ui.Decoration{{GhostAtCol: true, GhostText: "preview"}})
	a.SyncBlame()
	settleBlame(t, h)
	a.SplitEditor()
	right := a.EditorGroup
	if right == left || !right.OpenSharedFileFrom(left, path) {
		t.Fatal("could not open shared file in split")
	}
	a.SyncBlame()
	if len(left.Editor.DiffOverlay.GhostText[0]) != 1 || blameGhostCount(a, 0) != 1 {
		t.Fatal("only the plugin preview should remain in both groups during debounce")
	}
	settleBlame(t, h)
	if row := blameEditorRow(t, a, 0); !strings.Contains(row, "preview") || !strings.Contains(row, "Test,") {
		t.Fatalf("active split row = %q", row)
	}
	a.activateEditorGroup(left)
	a.SyncBlame()
	settleBlame(t, h)
	if blameGhostCount(a, 0) != 2 || len(right.Editor.DiffOverlay.GhostText[0]) != 1 {
		t.Fatal("blame did not move back to the original group")
	}
}

func TestBlameHoverLayoutAndCopy(t *testing.T) {
	clipboard.DisableSystem()
	a := newBlameTestHarness(t).a
	mode := a.Settings.Appearance.Icons
	info := &git.BlameInfo{
		Author: "A. Dev", Email: "a_dev@example.org",
		Time: time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC),
		Hash: strings.Repeat("abcdef12", 5), ShortHash: "abcdef1",
	}
	for _, summary := range []string{"Fix `a_b` (#42)", "Fix `a_b` (#42) and wrap a much longer commit message without clipping"} {
		info.Summary = summary
		a.hover.blame = ui.HitRegion{X: 4, Y: 1, W: 10}
		a.showBlameHover(blameTooltip(info, mode), info, 4, 1)
		h := a.EditorGroup.Hover
		grid := make([][]term.Cell, 16)
		for y := range grid {
			grid[y] = make([]term.Cell, 48)
		}
		h.Render(ui.NewRenderSurface(grid, ui.Rect{W: 48, H: 16}))
		r := h.GetRect()
		var rows []string
		for _, line := range grid[r.Y+1 : r.Y+r.H-1] {
			var b strings.Builder
			for _, c := range line[r.X+1 : r.X+r.W-1] {
				b.WriteRune(c.Ch)
			}
			rows = append(rows, strings.TrimSpace(b.String()))
		}
		last := len(rows) - 1
		if rows[0] != icons.Get(mode, icons.BlameAuthor)+" A. Dev <a_dev@example.org>" ||
			strings.Join(rows[1:last], " ") != summary ||
			!strings.HasPrefix(rows[last], "Jan 2, 2026 15:04  ") ||
			!strings.HasSuffix(rows[last], "abcdef1 "+icons.Get(mode, icons.Copy)) {
			t.Fatalf("blame popup: %q", rows)
		}
		clipboard.Set("")
		for _, btn := range []tcell.ButtonMask{tcell.ButtonNone, tcell.Button1} {
			ev := tcell.NewEventMouse(r.X+r.W-3, r.Y+r.H-2, btn, tcell.ModNone)
			a.TrackMouseHover(ev)
			a.EditorGroup.HandleEvent(ev)
		}
		if clipboard.Get() != info.Hash {
			t.Fatal("copy icon did not copy the full SHA")
		}
	}
}

func blameGhostCount(a *App, line int) int {
	o := a.EditorGroup.Editor.DiffOverlay
	if o == nil {
		return 0
	}
	return len(o.GhostText[line])
}

func TestBlameCurrentLineEditClearsAuthorAndDebounces(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	a.SyncBlame()
	settleBlame(t, h)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'X'})
	a.SyncBlame()
	if blameText(a) != "" {
		t.Fatal("edit retained the committed author")
	}
	h.clock.advance(blameDelay - time.Millisecond)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 1, Rune: 'Y'})
	a.SyncBlame()
	h.clock.advance(blameDelay - time.Millisecond)
	if len(h.work) != 0 {
		t.Fatal("typing restarted blame before the trailing delay")
	}
	h.clock.advance(time.Millisecond)
	h.run(t)()
	h.run(t)()
	if blameText(a) != "" || blameGhostCount(a, 0) != 0 || a.blame.info != nil {
		t.Fatalf("uncommitted line blame = %q", blameText(a))
	}
}

func TestBlameDirtyStateRefreshesAfterSave(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 1, Col: 0, Rune: 'X'})
	a.SyncBlame()
	settleBlame(t, h)
	if !strings.Contains(blameText(a), "Test") {
		t.Fatal("editing another line cleared the committed line's author")
	}
	buf := a.EditorGroup.ActiveBuffer()
	version := buf.Version()
	if !a.EditorGroup.Save() {
		t.Fatal("save failed")
	}
	if buf.Version() != version || buf.Dirty {
		t.Fatal("save changed the version or retained dirty state")
	}
	a.SyncBlame()
	if blameText(a) != "" || !a.blame.debounce.Pending() {
		t.Fatal("dirty-state change did not refresh blame")
	}
	settleBlame(t, h)
	if !strings.Contains(blameText(a), "Test") {
		t.Fatalf("saved committed line blame = %q", blameText(a))
	}
}

func TestBlameUTF8BOMPreservesUneditedFirstLineAuthor(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	path := a.EditorGroup.ActiveFilePath()
	repo := filepath.Dir(path)
	if err := os.WriteFile(path, []byte("\ufeffone\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTreeGit(t, repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qam", "add BOM")
	if !a.EditorGroup.ReloadFile(path) {
		t.Fatal("reload failed")
	}
	a.Repository.RefreshNow(RepositoryWorktree)
	a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 1, Col: 0, Rune: 'X'})
	a.SyncBlame()
	settleBlame(t, h)
	if !strings.Contains(blameText(a), "Test") {
		t.Fatalf("editing another line cleared the BOM file's first-line author: %q", blameText(a))
	}
}

func TestBlameRepositoryChangesRefreshSamePosition(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	a.SyncBlame()
	settleBlame(t, h)
	path := a.EditorGroup.ActiveFilePath()
	repo := filepath.Dir(path)
	if err := os.WriteFile(path, []byte("changed\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTreeGit(t, repo, "-c", "user.name=New Author", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qam", "new author")
	a.Repository.RefreshNow(RepositoryWorktree)
	a.SyncBlame()
	if blameText(a) != "" {
		t.Fatal("repository refresh retained old author")
	}
	settleBlame(t, h)
	if !strings.Contains(blameText(a), "New Author") {
		t.Fatalf("refreshed blame = %q", blameText(a))
	}
}

func TestBlameDropsQueuedWorkAfterEditOrShutdown(t *testing.T) {
	for _, stage := range []string{"debounce", "read"} {
		for _, action := range []string{"edit", "shutdown"} {
			t.Run(stage+"/"+action, func(t *testing.T) {
				h := newBlameTestHarness(t)
				a := h.a
				a.SyncBlame()
				h.clock.advance(blameDelay)
				if stage == "read" {
					h.run(t)()
				}
				stale := h.run(t)
				if action == "shutdown" {
					a.CloseTasks()
				} else {
					a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: 0, Rune: 'X'})
					a.SyncBlame()
				}
				stale()
				if len(h.work) != 0 || blameText(a) != "" {
					t.Fatal("stale blame started or applied")
				}
			})
		}
	}
}

func TestBlameTargetChangesDropQueuedRead(t *testing.T) {
	for _, target := range []string{"line", "file", "virtual", "outside repo"} {
		t.Run(target, func(t *testing.T) {
			h := newBlameTestHarness(t)
			a := h.a
			a.SyncBlame()
			h.clock.advance(blameDelay)
			h.run(t)()
			stale := h.run(t)
			switch target {
			case "line":
				a.EditorGroup.Editor.Cursor.Line++
			case "virtual":
				a.EditorGroup.NewFile()
			default:
				dir := filepath.Dir(a.EditorGroup.ActiveFilePath())
				if target == "outside repo" {
					dir = t.TempDir()
				}
				path := filepath.Join(dir, "other.txt")
				if err := os.WriteFile(path, []byte("other\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				requireNoError(t, a.EditorGroup.OpenFile(path))
			}
			a.SyncBlame()
			stale()
			if blameText(a) != "" || a.blame.read.Pending() {
				t.Fatal("target change retained or applied old blame")
			}
		})
	}
}

func TestBlameDebounceDoesNotCopyBufferOnEachEdit(t *testing.T) {
	h := newBlameTestHarness(t)
	a := h.a
	lines := make([]string, 100_000)
	for i := range lines {
		lines[i] = "line"
	}
	a.EditorGroup.Editor.ExecCommand(&undo.ReplaceLinesCommand{
		OldLines: slices.Clone(a.EditorGroup.ActiveBuffer().Lines), NewLines: lines,
	})
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range 20 {
		a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: i, Rune: 'X'})
		a.SyncBlame()
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 1<<20 {
		t.Fatalf("debouncing allocated %d bytes, want less than one 100k-line snapshot", allocated)
	}
}
