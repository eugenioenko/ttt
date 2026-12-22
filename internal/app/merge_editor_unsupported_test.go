package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/scm"
)

func TestUnsupportedMergeReadHidesToolbar(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "current", true: "edited"}[stale], func(t *testing.T) {
			h := newGitGutterTestHarness(t)
			a := h.a
			path := filepath.Join(filepath.Dir(a.EditorGroup.ActiveFilePath()), "conflict.txt")
			// Git-style markers without index stages cannot form a visual merge.
			requireNoError(t, os.WriteFile(path, []byte("<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> branch\n"), 0600))
			requireNoError(t, a.EditorGroup.OpenFile(path))
			if !a.EditorGroup.HasTextMerge() {
				t.Fatal("missing initial marker detection")
			}
			a.diffOpenTask = NewTask[*diffOpenResult](a, asynctask.TaskOptions{Run: func(fn func()) { h.work = append(h.work, fn) }})
			a.openMergeView(config.MergeTwo, false)
			apply := h.run(t)
			if stale {
				a.EditorGroup.ActiveBuffer().SetLine(1, "new edit")
			}
			apply()
			if a.EditorGroup.HasTextMerge() != stale {
				t.Fatalf("toolbar visible = %v, stale = %v", a.EditorGroup.HasTextMerge(), stale)
			}
			if a.EditorGroup.ActiveBuffer().Lines[0] != "<<<<<<< HEAD" {
				t.Fatal("read changed conflict text")
			}
		})
	}
}

func TestUnsupportedResultEndsExistingMerge(t *testing.T) {
	for _, view := range []string{config.MergeText, config.MergeTwo} {
		t.Run(view, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(a.CloseTasks)
			g := a.EditorGroup
			path := filepath.Join(t.TempDir(), "conflict.txt")
			requireNoError(t, os.WriteFile(path, []byte("<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> branch\n"), 0600))
			requireNoError(t, g.OpenFile(path))
			t.Cleanup(g.CloseAllTabs)
			inputs := scm.ConflictInputs{Current: scm.FileContent{Content: "left\n", Exists: true}, Incoming: scm.FileContent{Content: "right\n", Exists: true}}
			if !g.OpenMerge(inputs, view, nil, nil) {
				t.Fatal("could not open merge fixture")
			}
			buf := g.ActiveBuffer()
			before := slices.Clone(buf.Lines)
			version := buf.Version()
			a.showMerge(&diffOpenResult{MergeUnsupported: true, Path: path, MergeTarget: buf, MergeVersion: version, MergeGroup: g})
			if g.MergeEditor() != nil || g.HasTextMerge() {
				t.Fatal("unsupported result retained merge session or toolbar")
			}
			if buf.Version() != version || !slices.Equal(buf.Lines, before) {
				t.Fatal("ending unsupported merge changed buffer")
			}
		})
	}
}

func TestUnsupportedConflictRecoversWithoutGitGutter(t *testing.T) {
	repo := &gutterConflictRepository{baselineRepository: baselineRepository{testSCMRepository: testSCMRepository{root: t.TempDir()}}, readErr: errors.ErrUnsupported}
	a, _ := newBaselineTestApp(t, repo)
	enabled := false
	a.Settings.Editor.GitGutter = &enabled
	g := a.EditorGroup
	g.SetFileConflicted(g.ActiveFilePath(), true, 0)
	a.onChangesRefreshed()
	if repo.reads != 1 || g.HasTextMerge() {
		t.Fatalf("unsupported recheck: reads=%d toolbar=%v", repo.reads, g.HasTextMerge())
	}
	repo.readErr = nil
	a.onChangesRefreshed()
	if repo.reads != 2 || !g.HasTextMerge() {
		t.Fatalf("supported recheck: reads=%d toolbar=%v", repo.reads, g.HasTextMerge())
	}
}
