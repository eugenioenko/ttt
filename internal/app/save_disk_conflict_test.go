package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/gdamore/tcell/v3"
)

func TestSaveConflictDuringFormatting(t *testing.T) {
	for _, choice := range []string{"cancel", "overwrite"} {
		t.Run(choice, func(t *testing.T) {
			a, path, _ := multiCompletionApp(t, "edit")
			<-a.lspDocs.target(path, "go").sent
			a.Settings.Editor.FormatOnSave = true
			const external = "external change\n"
			a.EditorGroup.Editor.OnChange = func() {
				requireNoError(t, os.WriteFile(path, []byte(external), 0600))
				a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
			}
			saves := 0
			a.saveFile(func() { saves++ })
			data, err := os.ReadFile(path)
			requireNoError(t, err)
			if string(data) != external || saves != 0 || !a.Root.HasModalOverlay() || !a.editorBuffer().Dirty {
				t.Fatalf("expected pending conflict, disk=%q saves=%d", data, saves)
			}
			a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, choice[:1], 0))
			want, count := external, 0
			if choice == "overwrite" {
				want, count = "edit(s)\n", 1
			}
			data, err = os.ReadFile(path)
			requireNoError(t, err)
			if string(data) != want || saves != count || a.Root.HasModalOverlay() || a.editorBuffer().Dirty != (count == 0) {
				t.Fatalf("disk=%q saves=%d dirty=%v", data, saves, a.editorBuffer().Dirty)
			}
		})
	}
}

func TestSaveOnRenameLeavesDiskConflictDirty(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"a.go": "old\n", "b.go": "old\n"})
	a.Settings.LSP.SaveOnRename = true
	first, second := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go")
	requireNoError(t, a.EditorGroup.OpenFile(second))
	a.EditorGroup.CommitActiveTab()
	a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 3, 3, " + local")})
	requireNoError(t, os.WriteFile(second, []byte("external change\n"), 0600))
	requireNoError(t, a.EditorGroup.OpenFile(first))
	a.EditorGroup.CommitActiveTab()
	a.ApplyWorkspaceEdit(&lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
		FileURI(first):  {utf16Edit(0, 0, 3, "new")},
		FileURI(second): {utf16Edit(0, 0, 3, "new")},
	}})
	for path, want := range map[string]string{first: "new\n", second: "external change\n"} {
		data, err := os.ReadFile(path)
		requireNoError(t, err)
		if string(data) != want {
			t.Errorf("%s = %q, want %q", path, data, want)
		}
	}
	buf := a.editorBufferForPath(second)
	if buf == nil || !buf.Dirty || buf.Lines[0] != "new + local" || a.EditorGroup.ActiveFilePath() != first {
		t.Fatal("rename did not preserve unsaved edits and restore focus")
	}
	if !strings.Contains(a.Status.Notification, "b.go changed on disk") {
		t.Fatalf("missing conflict warning: %q", a.Status.Notification)
	}
}

func TestSaveOnRenameDoesNotReloadChangedCleanTab(t *testing.T) {
	a, dir := workspaceEditTestApp(t, map[string]string{"a.go": "old\n"})
	a.Settings.LSP.SaveOnRename = true
	path := filepath.Join(dir, "a.go")
	requireNoError(t, a.EditorGroup.OpenFile(path))
	requireNoError(t, os.WriteFile(path, []byte("external change\n"), 0600))
	a.ApplyWorkspaceEdit(&lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{
		FileURI(path): {utf16Edit(0, 0, 3, "new")},
	}})
	data, err := os.ReadFile(path)
	requireNoError(t, err)
	if string(data) != "external change\n" || !a.editorBuffer().Dirty || a.editorBuffer().Lines[0] != "new" {
		t.Fatalf("disk=%q buffer=%v", data, a.editorBuffer().Lines)
	}
}

func TestCloseTabWaitsForSaveConflictDecision(t *testing.T) {
	for _, choice := range []string{"cancel", "overwrite"} {
		t.Run(choice, func(t *testing.T) {
			a, path, _ := multiCompletionApp(t, "edit")
			<-a.lspDocs.target(path, "go").sent
			a.Settings.Editor.FormatOnSave = true
			a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 1, "local")})
			a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
			a.EditorGroup.Editor.OnChange = func() {
				requireNoError(t, os.WriteFile(path, []byte("external change\n"), 0600))
			}
			a.CloseTab()
			a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "s", 0))
			if !a.Root.HasModalOverlay() || a.EditorGroup.ActiveFilePath() != path {
				t.Fatal("expected overwrite prompt with tab still open")
			}
			a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, choice[:1], 0))
			data, err := os.ReadFile(path)
			requireNoError(t, err)
			open := a.EditorGroup.BufferForPath(path) != nil
			if choice == "cancel" {
				if !open || !a.EditorGroup.IsDirty() || string(data) != "external change\n" {
					t.Fatalf("cancel left tab open=%v disk=%q", open, data)
				}
			} else if open || string(data) != "edit(local)\n" {
				t.Fatalf("overwrite left tab open=%v disk=%q", open, data)
			}
		})
	}
}

func TestSaveAsToTheSamePathChecksDiskConflict(t *testing.T) {
	for _, choice := range []string{"cancel", "overwrite", "no conflict"} {
		t.Run(choice, func(t *testing.T) {
			a := formatterTestApp(t, "original\n")
			path := a.EditorGroup.ActiveFilePath()
			a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 8, "local")})
			a.SaveFileAs()
			want := "local\n"
			if choice != "no conflict" {
				requireNoError(t, os.WriteFile(path, []byte("from other editor\n"), 0600))
			}
			a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", 0))
			if conflict := choice != "no conflict"; a.Root.HasModalOverlay() != conflict {
				t.Fatalf("conflict dialog shown = %v, want %v", !conflict, conflict)
			}
			if choice != "no conflict" {
				a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, choice[:1], 0))
			}
			if choice == "cancel" {
				want = "from other editor\n"
			}
			data, err := os.ReadFile(path)
			requireNoError(t, err)
			if string(data) != want || a.EditorGroup.IsDirty() != (choice == "cancel") {
				t.Fatalf("disk = %q, want %q, dirty = %v", data, want, a.EditorGroup.IsDirty())
			}
		})
	}
}

func TestSaveNewFileChecksForAFileCreatedMeanwhile(t *testing.T) {
	const external = "from other editor\n"
	for _, choice := range []string{"cancel", "overwrite", "no conflict"} {
		t.Run(choice, func(t *testing.T) {
			a := formatterTestApp(t, "")
			path := filepath.Join(t.TempDir(), "new.txt")
			requireNoError(t, a.EditorGroup.OpenFile(path))
			a.ApplyTextEdits([]lsp.TextEdit{utf16Edit(0, 0, 0, "local")})
			conflict := choice != "no conflict"
			if conflict {
				requireNoError(t, os.WriteFile(path, []byte(external), 0600))
			}
			a.SaveFile()
			if a.Root.HasModalOverlay() != conflict {
				t.Fatalf("conflict dialog shown = %v, want %v", !conflict, conflict)
			}
			want := "local\n"
			if conflict {
				a.Root.HandleEvent(tcell.NewEventKey(tcell.KeyRune, choice[:1], 0))
			}
			if choice == "cancel" {
				want = external
			}
			data, err := os.ReadFile(path)
			requireNoError(t, err)
			if strings.TrimSpace(string(data)) != strings.TrimSpace(want) || a.EditorGroup.IsDirty() != (choice == "cancel") {
				t.Fatalf("disk = %q, want %q, dirty = %v", data, want, a.EditorGroup.IsDirty())
			}
			a.SaveFile()
			if choice != "cancel" && a.Root.HasModalOverlay() {
				t.Fatal("a second save asks again")
			}
		})
	}
}

func TestNewEmptyTabLoadsAFileCreatedMeanwhile(t *testing.T) {
	a := formatterTestApp(t, "")
	path := filepath.Join(t.TempDir(), "new.txt")
	requireNoError(t, a.EditorGroup.OpenFile(path))
	requireNoError(t, os.WriteFile(path, []byte("from other editor\n"), 0600))
	a.HandleFileChanged(path)
	if got := a.editorBuffer().Lines[0]; got != "from other editor" || a.EditorGroup.IsDirty() {
		t.Fatalf("got %q, dirty = %v", got, a.EditorGroup.IsDirty())
	}
}
