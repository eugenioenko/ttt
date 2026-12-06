package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/config"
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
