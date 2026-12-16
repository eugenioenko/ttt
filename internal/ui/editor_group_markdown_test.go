package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/core/clipboard"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/gdamore/tcell/v3"
)

func renderMarkdownGroup(g *EditorGroupWidget, w, h int) string {
	g.SetRect(Rect{W: w, H: h})
	grid := makeGrid(w, h)
	g.Render(NewRenderSurface(grid, Rect{W: w, H: h}))
	var text strings.Builder
	for _, row := range grid {
		for _, cell := range row {
			text.WriteRune(cell.Ch)
		}
		text.WriteByte('\n')
	}
	return text.String()
}

func TestRestoredMarkdownPreviewUsesLateBoundModifiers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readme.md")
	g := newRenameGroup(t, path, "**text**")
	g.MarkdownPreviewDefault = func() bool { return true }
	g.CloseTab()
	if err := g.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	modifiers := tcell.ModMeta
	g.ControlModifiers = &modifiers
	renderMarkdownGroup(g, 60, 15)
	p := g.activeTab().previewView
	if p == nil || p.markdown.ControlModifiers != &modifiers {
		t.Fatal("startup preview did not acquire the configured shortcut modifiers")
	}
}

func TestRestoredMarkdownPreviewFocusAfterTabReplacement(t *testing.T) {
	dir := t.TempDir()
	g := newRenameGroup(t, filepath.Join(dir, "first.md"), "first")
	g.PreviewTabs = true
	g.MarkdownPreviewDefault = func() bool { return true }
	g.SetFocused(true)
	for _, name := range []string{"second.md", "third.md"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("<details><summary>More</summary>\n\nHidden text\n\n</details>"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := g.OpenFile(path); err != nil {
			t.Fatal(err)
		}
	}
	p := g.activeTab().previewView
	if p == nil || !p.markdown.IsFocused() || p.markdown.FocusedDetailID() == 0 {
		t.Fatal("replacement preview did not focus its first detail")
	}
	g.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if text := renderMarkdownGroup(g, 60, 15); !strings.Contains(text, "Hidden text") {
		t.Fatalf("Enter did not expand the focused detail:\n%s", text)
	}
}

func TestReadOnlyMarkdownOpensUsePreviewDefault(t *testing.T) {
	for _, fromBuffer := range []bool{false, true} {
		t.Run(map[bool]string{false: "file", true: "buffer"}[fromBuffer], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "readme.md")
			g := newRenameGroup(t, path, "**text**")
			g.MarkdownPreviewDefault = func() bool { return true }
			open := func() {
				if fromBuffer {
					g.OpenBufferReadOnly("Readme", path, []string{"**text**"})
				} else if err := g.OpenFileReadOnly(path, "Readme"); err != nil {
					t.Fatal(err)
				}
			}
			open()
			if g.activeTab().previewView == nil {
				t.Fatal("read-only Markdown did not restore preview")
			}
			g.ShowMarkdownSource()
			open()
			if !g.IsEditorActive() {
				t.Fatal("reopening an existing read-only tab changed its view")
			}
		})
	}
}

func TestMarkdownPreviewPreservesDocument(t *testing.T) {
	clipboard.DisableSystem()
	g := newRenameGroup(t, filepath.Join(t.TempDir(), "readme.md"), "**original**\nsecond line")
	defer g.CloseAllTabs()
	g.SetFocused(true)
	g.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "X", 0))
	g.Editor.Cursor.Line, g.Editor.Cursor.Col = 1, 4
	g.Editor.Viewport.TopLine = 1
	g.Editor.Selection.Start(1, 1)
	tab := g.activeTab()
	buf, cur, vp, undo, sel, id := tab.Buf, tab.Cur, tab.Vp, tab.Undo, tab.Sel, tab.ID
	g.ToggleMarkdownPreview()
	if g.IsEditorActive() || g.ActiveBuffer() != buf || g.ActiveFilePath() != tab.FilePath || g.TabCount() != 1 {
		t.Fatal("preview changed document identity")
	}
	if _, _, visible := g.CursorPosition(); visible {
		t.Fatal("preview shows editor cursor")
	}
	text := renderMarkdownGroup(g, 70, 20)
	if !strings.Contains(text, "Xoriginal") || strings.Contains(text, "**original**") {
		t.Fatalf("preview did not render unsaved text: %s", text)
	}
	version := buf.Version()
	g.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "z", 0))
	g.Undo()
	g.Cut()
	if buf.Version() != version {
		t.Fatal("preview mutated source")
	}
	g.SelectAll()
	if !g.ActiveTextSelection().CopyTextSelection() {
		t.Fatal("preview selection did not copy")
	}
	if got := clipboard.Get(); !strings.Contains(got, "Xoriginal") || strings.Contains(got, "**original**") {
		t.Fatalf("copied %q", got)
	}
	if !g.Save() {
		t.Fatal("cannot save underlying source in preview")
	}
	saved, err := os.ReadFile(tab.FilePath)
	if err != nil || string(saved) != "X**original**\nsecond line" {
		t.Fatalf("saved %q: %v", saved, err)
	}
	g.ToggleMarkdownPreview()
	tab = g.activeTab()
	if tab.Buf != buf || tab.Cur != cur || tab.Vp != vp || tab.Undo != undo || tab.Sel != sel || tab.ID != id || cur.Line != 1 || cur.Col != 4 || vp.TopLine != 1 || !sel.Active {
		t.Fatal("source view state changed")
	}
	g.Undo()
	if buf.Lines[0] != "**original**" {
		t.Fatal("toggle lost undo history")
	}
	g.ToggleMarkdownPreview()
	if text := renderMarkdownGroup(g, 70, 20); strings.Contains(text, "Xoriginal") {
		t.Fatal("preview did not refresh")
	}
}

func TestMarkdownPreviewEligibilityAndIndependentSplits(t *testing.T) {
	for _, name := range []string{"readme.md", "readme.markdown", "readme.mdx", "notes.txt"} {
		t.Run(name, func(t *testing.T) {
			g := newRenameGroup(t, filepath.Join(t.TempDir(), name), "**text**")
			defer g.CloseAllTabs()
			renderMarkdownGroup(g, 60, 15)
			eligible := name != "notes.txt"
			if (g.TabBar.PreviewButton != nil) != eligible {
				t.Fatal("incorrect preview button visibility")
			}
			g.ToggleMarkdownPreview()
			if (g.activeTab().previewView != nil) != eligible {
				t.Fatal("incorrect preview eligibility")
			}
			if !eligible {
				return
			}
			right := NewEditorGroupWidget(nil, 4, false, "extended")
			defer right.CloseAllTabs()
			if !g.CloneActiveTabTo(right) || !right.IsEditorActive() || g.IsEditorActive() {
				t.Fatal("split shared preview state")
			}
			right.Editor.HandleEvent(tcell.NewEventKey(tcell.KeyRune, "X", 0))
			if text := renderMarkdownGroup(g, 60, 15); !strings.Contains(text, "Xtext") {
				t.Fatal("preview did not refresh shared edits")
			}
			g.SwitchTab(g.active)
			if g.activeTab().previewView == nil {
				t.Fatal("switching tabs lost preview")
			}
			if !g.EnableInlineDiff(g.ActiveFilePath(), []string{"old"}) || g.activeTab().previewView != nil || g.TabBar.PreviewButton != nil {
				t.Fatal("preview covered inline diff")
			}
		})
	}
}

func TestMarkdownPreviewButtonLayoutAndClick(t *testing.T) {
	g := newRenameGroup(t, filepath.Join(t.TempDir(), "long-markdown-filename.md"), "**text**")
	defer g.CloseAllTabs()
	for _, style := range []string{"extended", "compact", "hidden", "auto-hide"} {
		g.TabBar.SetStyle(style)
		for _, width := range []int{70, 20, 14, 13, 12, 11, 7} {
			renderMarkdownGroup(g, width, 15)
			r := g.TabBar.PreviewButton.GetRect()
			visible := style != "hidden" && style != "auto-hide" && width >= 14
			if (r.W > 0) != visible {
				t.Fatalf("%s/%d: unexpected button rect %+v", style, width, r)
			}
			if !visible {
				if style != "hidden" && style != "auto-hide" && width >= 11 && g.TabBar.MoreButton.GetRect().W == 0 {
					t.Fatal("narrow header lost More button")
				}
				continue
			}
			if r.X < g.TabBar.renderInnerRight || r.X+r.W > g.TabBar.MoreButton.GetRect().X {
				t.Fatal("preview button overlaps tabs or More")
			}
			if g.TabBar.PointerShapeAt(r.X+1, r.Y) != "pointer" {
				t.Fatal("preview button missing hand pointer")
			}
			if _, _, _, ok := g.TabBar.PreviewHintAt(r.X+1, r.Y); !ok {
				t.Fatal("missing preview tooltip")
			}
			before := g.activeTab().previewView != nil
			g.HandleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.Button1, 0))
			renderMarkdownGroup(g, width, 15)
			g.HandleEvent(tcell.NewEventMouse(r.X+1, r.Y, tcell.ButtonNone, 0))
			if (g.activeTab().previewView != nil) == before {
				t.Fatal("button did not toggle view")
			}
			want := icons.Preview
			if !before {
				want = icons.Source
			}
			if g.TabBar.PreviewButton.Icon != want {
				t.Fatal("button icon did not follow view")
			}
		}
	}
}

func TestMarkdownPreviewTabSwitchEndsSelectionDrag(t *testing.T) {
	clipboard.DisableSystem()
	g := newRenameGroup(t, filepath.Join(t.TempDir(), "readme.md"), "**alpha bravo**")
	defer g.CloseAllTabs()
	g.PreviewTabs = false
	g.SetFocused(true)
	g.ToggleMarkdownPreview()
	renderMarkdownGroup(g, 60, 15)
	y := g.ContentRect().Y
	g.HandleEvent(tcell.NewEventMouse(2, y, tcell.Button1, 0))
	g.HandleEvent(tcell.NewEventMouse(5, y, tcell.Button1, 0))
	txt := filepath.Join(t.TempDir(), "other.txt")
	requireNoError(t, os.WriteFile(txt, []byte("other"), 0644))
	requireNoError(t, g.OpenFile(txt))
	renderMarkdownGroup(g, 60, 15)
	g.HandleEvent(tcell.NewEventMouse(5, y, tcell.ButtonNone, 0))
	g.SwitchTab(0)
	renderMarkdownGroup(g, 60, 15)
	g.HandleEvent(tcell.NewEventMouse(8, y, tcell.Button1, 0))
	g.HandleEvent(tcell.NewEventMouse(13, y, tcell.Button1, 0))
	g.HandleEvent(tcell.NewEventMouse(13, y, tcell.ButtonNone, 0))
	if !g.ActiveTextSelection().CopyTextSelection() || clipboard.Get() != "bravo" {
		t.Fatalf("new drag extended stale selection: %q", clipboard.Get())
	}
}

func TestMarkdownPreviewFindInitialNavigation(t *testing.T) {
	for _, newTab := range []bool{false, true} {
		for _, delta := range []int{-1, 1} {
			g := newRenameGroup(t, filepath.Join(t.TempDir(), "first.md"), "needle one\n\nneedle two\n\nneedle three")
			g.PreviewTabs = false
			g.ToggleMarkdownPreview()
			g.SetFindSearch("needle", nil, SearchOptions{})
			if newTab {
				matches, err := FindInLines(g.ActiveMarkdownPreview().SearchLines(), "needle", SearchOptions{})
				requireNoError(t, err)
				g.SetFindSearch("needle", matches, SearchOptions{})
				g.SetSearchActive(1)
				path := filepath.Join(t.TempDir(), "second.md")
				requireNoError(t, os.WriteFile(path, []byte("needle A\n\nneedle B\n\nneedle C"), 0644))
				requireNoError(t, g.OpenFile(path))
				g.ToggleMarkdownPreview()
			}
			g.ClearFindHighlights()
			if delta > 0 {
				g.FindNext()
			} else {
				g.FindPrev()
			}
			want := 0
			if delta < 0 {
				want = 2
			}
			if g.find.activeMatch != want {
				t.Fatalf("newTab=%v delta=%d: active=%d, want %d", newTab, delta, g.find.activeMatch, want)
			}
			g.CloseAllTabs()
		}
	}
}
