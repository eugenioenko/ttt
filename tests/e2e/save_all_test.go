package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestSaveAllKeepsEditorOpen(t *testing.T) {
	h := newTestHarness(t, 100, 28)
	defer h.stop()
	alpha := filepath.Join(h.dir, "alpha.txt")
	beta := filepath.Join(h.dir, "beta.txt")
	h.openFile(alpha)
	h.typeText("alpha edit")
	h.exec("editor.split")
	h.openFile(beta)
	h.typeText("beta edit")
	h.exec("file.new")
	h.typeText("scratch")

	originalGroup, originalBuffer := h.app.EditorGroup, h.app.EditorGroup.ActiveBuffer()
	h.exec("file.saveAll")
	h.assertContains("Save As")
	scratch := filepath.Join(h.dir, "scratch.txt")
	h.typeText(scratch)
	h.pressKey(tcell.KeyEnter, tcell.ModNone)

	if h.app.EditorGroup != originalGroup || h.app.EditorGroup.ActiveBuffer() != originalBuffer {
		t.Fatal("Save As continuation did not restore original tab")
	}
	for path, want := range map[string]string{alpha: "alpha edit", beta: "beta edit", scratch: "scratch"} {
		if got := readFile(t, path); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to contain %q", filepath.Base(path), got, want)
		}
	}
	if !*h.app.Running || h.app.Root.HasOverlay() {
		t.Fatal("Save All must leave the editor open with no dialog")
	}
	for _, group := range h.app.EditorSplit.Groups() {
		if group.AnyDirty() {
			t.Fatal("Save All left a modified buffer")
		}
	}
}

func TestSaveAllCancelKeepsEarlierSaves(t *testing.T) {
	h := newTestHarness(t, 100, 28)
	defer h.stop()
	alpha := filepath.Join(h.dir, "alpha.txt")
	h.openFile(alpha)
	h.typeText("alpha edit")
	h.exec("file.new")
	h.typeText("scratch")

	h.exec("file.saveAll")
	h.assertContains("Save As")
	h.pressKey(tcell.KeyEscape, tcell.ModNone)

	if got := readFile(t, alpha); !strings.Contains(got, "alpha edit") {
		t.Fatalf("alpha.txt = %q, want the earlier save to be kept", got)
	}
	if !*h.app.Running || h.app.Root.HasOverlay() || !h.app.EditorGroup.IsDirty() {
		t.Fatal("cancelling must stop the sequence and keep the unnamed buffer modified")
	}
}

func TestSaveAllFromFileMenu(t *testing.T) {
	h := newTestHarness(t, 100, 28)
	defer h.stop()
	alpha := filepath.Join(h.dir, "alpha.txt")
	h.openFile(alpha)
	h.typeText("alpha edit")

	h.click(h.app.MenuBar.ItemAnchorX(0), h.app.MenuBar.GetRect().Y)
	menu := focusedContextMenu(t, h)
	index := -1
	for i, item := range menu.Items {
		if item.Command == "file.saveAll" {
			index = i
			break
		}
	}
	if index < 1 || menu.Items[index-1].Command != "file.saveAs" {
		t.Fatalf("Save All must sit directly below Save As, got index %d", index)
	}
	r := menu.GetRect()
	h.click(r.X+2, r.Y+1+index)

	if got := readFile(t, alpha); !strings.Contains(got, "alpha edit") {
		t.Fatalf("alpha.txt = %q, want it saved from the menu", got)
	}
}

func TestSaveAllAcrossSplitsWithSearchBarOpen(t *testing.T) {
	for _, bar := range []string{"search.find", "search.replace"} {
		for _, action := range []string{"save all", "save all and quit"} {
			t.Run(bar+"/"+action, func(t *testing.T) {
				h := newTestHarness(t, 100, 28)
				defer h.stop()
				h.app.Settings.Editor.SaveAllOnQuit = true
				alpha := filepath.Join(h.dir, "alpha.txt")
				beta := filepath.Join(h.dir, "beta.txt")
				h.openFile(alpha)
				h.typeText("alpha edit")
				h.exec("editor.split")
				h.openFile(beta)
				h.typeText("beta edit")
				h.exec(bar)

				if action == "save all" {
					h.exec("file.saveAll")
				} else {
					h.exec("editor.quit")
					h.pressRune('s')
				}

				for path, want := range map[string]string{alpha: "alpha edit", beta: "beta edit"} {
					if got := readFile(t, path); !strings.Contains(got, want) {
						t.Errorf("%s = %q, want it to contain %q", filepath.Base(path), got, want)
					}
				}
				if h.app.Root.HasOverlay() {
					t.Error("search bar should close when saving moves to another split")
				}
				if want := action == "save all"; *h.app.Running != want {
					t.Errorf("running = %v, want %v", *h.app.Running, want)
				}
			})
		}
	}
}

func TestSaveAllRestoresActiveTabAndGroup(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%v", split), func(t *testing.T) {
			h := newTestHarness(t, 100, 28)
			defer h.stop()
			h.openFile(filepath.Join(h.dir, "alpha.txt"))
			h.typeText("alpha edit")
			if split {
				h.exec("editor.split")
			}
			h.openFile(filepath.Join(h.dir, "beta.txt"))
			h.typeText("beta edit")
			h.openFile(filepath.Join(h.dir, "gamma.txt"))
			group, buf := h.app.EditorGroup, h.app.EditorGroup.ActiveBuffer()
			h.exec("file.saveAll")
			if h.app.EditorGroup != group || group.ActiveBuffer() != buf || h.app.Root.Focused != group {
				t.Fatal("Save All changed the active tab, group, or editor focus")
			}
			h.typeText("after save")
			if !strings.Contains(strings.Join(buf.Lines, "\n"), "after save") {
				t.Fatal("typing after Save All edited another buffer")
			}
		})
	}
}

func TestSaveAllFailureKeepsFailingTab(t *testing.T) {
	for _, unnamed := range []bool{false, true} {
		t.Run(fmt.Sprintf("unnamed=%v", unnamed), func(t *testing.T) {
			h := newTestHarness(t, 100, 28)
			defer h.stop()
			path := filepath.Join(h.dir, "alpha.txt")
			if unnamed {
				h.exec("file.new")
			} else {
				h.openFile(path)
			}
			h.typeText("unsaved")
			failing := h.app.EditorGroup.ActiveBuffer()
			var saveError string
			h.app.EditorGroup.OnError = func(message string) { saveError = message }
			if !unnamed {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			h.exec("editor.split")
			h.openFile(filepath.Join(h.dir, "beta.txt"))
			h.exec("file.saveAll")
			if unnamed {
				h.assertContains("Save As")
				h.pressKey(tcell.KeyEscape, tcell.ModNone)
			} else {
				h.assertContains("modified on disk")
				if !h.app.Root.HasModalOverlay() {
					t.Fatal("missing overwrite confirmation")
				}
				h.pressRune('o')
				if !strings.Contains(saveError, "Failed to save "+path) {
					t.Fatalf("missing save error: %q", saveError)
				}
				if h.app.Root.HasModalOverlay() {
					t.Fatal("save error left overwrite confirmation open")
				}
			}
			if h.app.EditorGroup.ActiveBuffer() != failing || !failing.Dirty {
				t.Fatal("failed/cancelled Save All left the failing buffer")
			}
		})
	}
}

func TestSaveAllRestoresTabAfterOverwriteRemovesEarlierTab(t *testing.T) {
	for _, start := range []string{"gamma", "gamma with later tab", "replaced target"} {
		t.Run(start, func(t *testing.T) {
			h := newTestHarness(t, 100, 28)
			defer h.stop()
			target := filepath.Join(h.dir, "alpha.txt")
			h.openFile(target)
			h.app.EditorGroup.CommitActiveTab()
			h.exec("file.new")
			h.typeText("replacement")
			replacement := h.app.EditorGroup.ActiveBuffer()
			h.openFile(filepath.Join(h.dir, "gamma.txt"))
			group, original := h.app.EditorGroup, h.app.EditorGroup.ActiveBuffer()
			group.CommitActiveTab()
			if start == "gamma with later tab" {
				h.openFile(filepath.Join(h.dir, "beta.txt"))
				group.SwitchToTabByPath(filepath.Join(h.dir, "gamma.txt"))
			}
			if start == "replaced target" {
				group.SwitchToTabByPath(target)
				original = replacement
			}
			h.exec("file.saveAll")
			h.assertContains("Save As")
			h.typeText(target)
			h.pressKey(tcell.KeyEnter, tcell.ModNone)
			h.assertContains("Replace")
			h.pressKey(tcell.KeyRight, tcell.ModNone)
			h.pressKey(tcell.KeyEnter, tcell.ModNone)
			if h.app.Root.HasModalOverlay() || group.AnyDirty() {
				t.Fatal("overwrite did not finish Save All")
			}
			if h.app.EditorGroup != group || group.ActiveBuffer() != original {
				t.Fatal("Save All restored the wrong buffer after tab removal")
			}
			if got := readFile(t, target); got != "replacement\n" {
				t.Fatalf("saved %q", got)
			}
			h.typeText(" after save")
			if !strings.Contains(strings.Join(original.Lines, "\n"), " after save") {
				t.Fatal("typing reached another buffer")
			}
		})
	}
}
