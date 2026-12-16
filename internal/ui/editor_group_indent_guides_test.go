package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/diff"
)

func TestEditorGroupFirstIndentGuideHighlightReachesDiffPanes(t *testing.T) {
	for _, timing := range []string{"before opening", "after opening"} {
		t.Run(timing, func(t *testing.T) {
			g := NewEditorGroupWidget(nil, 4, false, "relative")
			t.Cleanup(g.CloseAllTabs)
			g.SetIndentGuides(true)
			if timing == "before opening" {
				g.SetHighlightFirstIndentGuide(false)
			}
			fd := diff.Parse("--- a/test.txt\n+++ b/test.txt\n@@ -1 +1 @@\n-    old\n+    new\n")
			g.OpenDiff("test.txt", fd, nil, nil, false)
			standalone := g.activeTab().Content.(*DiffEditorWidget)

			g.NewFileFromText("    new")
			if !g.EnableInlineDiff(g.activeTab().FilePath, []string{"    old"}) {
				t.Fatal("failed to open editable diff")
			}
			editable := g.ActiveInlineDiff()
			editable.bind(g.Editor)

			detail := NewCommitDetailWidget("/repo", "ref", "abcdef0", false)
			g.ApplyDiffDefaults(detail)
			g.OpenPluginTab("commit", "Commit", detail)
			detail.SetDetail("Subject", []CommitDetailFile{{Path: "test.txt", Diff: fd}}, "")
			if timing == "after opening" {
				g.SetHighlightFirstIndentGuide(false)
			}
			check := func(disabled bool) {
				t.Helper()
				for name, d := range map[string]*DiffEditorWidget{
					"standalone": standalone, "editable": editable, "commit": detail.Files[0].view,
				} {
					if d == nil {
						t.Fatalf("%s diff was not created", name)
					}
					for i, pane := range d.viewPanes() {
						if !pane.IndentGuides || pane.DisableFirstIndentGuideHighlight != disabled {
							t.Errorf("%s pane %d: guides=%v, disable first highlight=%v; want true, %v", name, i, pane.IndentGuides, pane.DisableFirstIndentGuideHighlight, disabled)
						}
					}
				}
			}
			check(true)
			detail.SetDetail("Reloaded", []CommitDetailFile{{Path: "later.txt", Diff: fd}}, "")
			check(true)
			g.SetHighlightFirstIndentGuide(true)
			check(false)
		})
	}
}
