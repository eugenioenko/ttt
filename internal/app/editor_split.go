package app

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/fold"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func (a *App) editorGroups() []*ui.EditorGroupWidget {
	if a.EditorSplit == nil {
		if a.EditorGroup == nil {
			return nil
		}
		return []*ui.EditorGroupWidget{a.EditorGroup}
	}
	return a.EditorSplit.Groups()
}

func (a *App) editorTabGroupAt(x, y int) *ui.EditorGroupWidget {
	if a.ContentSplit.Top != a.EditorSplit {
		return nil
	}
	for _, group := range a.editorGroups() {
		if group.TabBar.GetRect().Contains(x, y) {
			return group
		}
	}
	return nil
}

func (a *App) wireEditorGroupActivation(g *ui.EditorGroupWidget) {
	a.nextGroupID++
	g.GroupID = a.nextGroupID
	g.BeginMouseActivation = func() func() {
		if g == a.EditorGroup {
			return nil
		}
		// The same click can both focus a split and jump inside it.
		return a.beginEditorJump()
	}
	g.OnFileViewChange = func() {
		if g == a.EditorGroup {
			a.activeView = a.navigationView()
		}
	}
	g.Editor.OnCursorJump = func(line, col int) { a.recordCursorJump(g, line, col) }
	g.OnActivate = func() {
		a.activateEditorGroup(g)
		if !a.Root.HasModalOverlay() {
			a.Root.SetFocus(g)
		}
	}
	g.OnEmpty = func() { a.editorGroupEmpty(g) }
	a.wireEditorTabDrag(g)
	g.RelatedGroups = a.editorGroups
	g.OpenFileElsewhere = func(path string) bool {
		for _, other := range a.editorGroups() {
			if other != g && g.OpenSharedFileFrom(other, path) {
				return true
			}
		}
		return false
	}
}

func (a *App) activateEditorGroup(g *ui.EditorGroupWidget) {
	if a.EditorGroup == g {
		return
	}
	a.FlushEditorOnChange()
	a.closeFindBarOnGroupChange()
	a.CloseAutocomplete()
	a.DismissHover()
	a.DismissSignatureHelp()
	a.Root.ClearEditorLinkHover()
	if a.EditorGroup.Editor.Undo != nil {
		a.EditorGroup.Editor.Undo.BreakGroup()
	}
	a.EditorGroup = g
	if g.OnActiveTabChange != nil {
		g.OnActiveTabChange()
	}
}

func (a *App) SplitEditor()     { a.splitEditor(ui.SplitRight) }
func (a *App) SplitEditorDown() { a.splitEditor(ui.SplitBottom) }

func (a *App) splitEditor(position ui.SplitPosition) {
	if a.Root.HasOverlay() || len(a.editorGroups()) >= ui.MaxEditorGroups {
		return
	}
	a.FlushEditorOnChange()
	left := a.EditorGroup
	right := a.newEditorGroupLike(left)
	a.EditorSplit.SplitGroup(left, right, position)
	a.activateEditorGroup(right)
	a.FocusEditor()
}

func (a *App) CloseEditorSplit() { a.removeEditorGroup(a.EditorGroup, true) }

func (a *App) editorGroupEmpty(group *ui.EditorGroupWidget) {
	if len(a.editorGroups()) > 1 {
		a.removeEditorGroup(group, false)
		return
	}
	if a.welcomeWhenEmpty && len(a.Workspace.Paths()) == 0 {
		a.ShowEmptyState()
	}
}

func (a *App) removeEditorGroup(closing *ui.EditorGroupWidget, merge bool) {
	if a.Root.HasOverlay() || a.EditorSplit == nil || len(a.editorGroups()) < 2 {
		return
	}
	defer a.beginEditorJump()()
	a.FlushEditorOnChange()
	a.Root.CancelPointerCapture()
	groups := a.editorGroups()
	var keep *ui.EditorGroupWidget
	for i, group := range groups {
		if group == closing {
			keep = groups[(i+len(groups)-1)%len(groups)]
			break
		}
	}
	wasActive := closing == a.EditorGroup
	if wasActive {
		a.activateEditorGroup(keep)
	} else if a.hover.tab.Group == closing {
		a.DismissHover()
	}
	closing.OnEmpty = nil
	if merge {
		keep.DiscardDuplicateViews(closing)
		keep.MergeTabsFrom(closing)
	}
	a.EditorSplit.RemoveGroup(closing)
	closing.OnEmpty, closing.OnActivate, closing.OpenFileElsewhere = nil, nil, nil
	closing.CloseAllTabs()
	if closing.FoldTask != nil {
		a.releaseTask(closing.FoldTask)
	}
	if closing.FoldDelay != nil {
		a.releaseTask(closing.FoldDelay)
	}
	if closing.TabBar.AutoShowTask != nil {
		a.releaseTask(closing.TabBar.AutoShowTask)
	}
	if closing.TabBar.AutoHideTask != nil {
		a.releaseTask(closing.TabBar.AutoHideTask)
	}
	if wasActive {
		a.FocusEditor()
	}
}

func (a *App) focusEditorAfterClick() {
	if !a.Root.HasModalOverlay() && !a.Root.FocusClaimed() {
		a.FocusEditor()
	}
}

func (a *App) EqualizeEditorGroups() { a.EditorSplit.Equalize() }
func (a *App) FocusEditorLeft()      { a.focusEditorDirection(-1, 0) }
func (a *App) FocusEditorRight()     { a.focusEditorDirection(1, 0) }
func (a *App) FocusEditorUp()        { a.focusEditorDirection(0, -1) }
func (a *App) FocusEditorDown()      { a.focusEditorDirection(0, 1) }
func (a *App) focusEditorDirection(dx, dy int) {
	if a.Root.HasOverlay() {
		return
	}
	if next := a.EditorSplit.Neighbor(a.EditorGroup, dx, dy); next != nil {
		a.Root.SetFocus(next)
	}
}

func (a *App) newEditorGroupLike(left *ui.EditorGroupWidget) *ui.EditorGroupWidget {
	right := newEditorGroup(a.Settings, a.Borders, left.BracketColorStyles)
	a.wireMarkdownViewState(right)
	right.FoldTask = NewTask[[]fold.Range](a, asynctask.TaskOptions{})
	right.FoldDelay = NewTask[struct{}](a, asynctask.TaskOptions{Delay: ui.FoldRecomputeDelay})
	right.InheritDocumentSources(left)
	right.ShareClosedTabHistory(left)
	a.wireEditorTabAutoHide(right)
	right.ControlModifiers = left.ControlModifiers
	right.SetChevrons(left.ChevronCollapsed, left.ChevronExpanded)
	right.SetImageCellSize(a.imageCellW, a.imageCellH)
	right.SetImageRedraw(left.ImageRedraw)
	right.TabBar.OnTabClose = left.TabBar.OnTabClose
	right.TabBar.OnTabUnpin = left.TabBar.OnTabUnpin
	right.TabBar.OnTabRightClick = left.TabBar.OnTabRightClick
	right.TabBar.MoreButton.OnClick = left.TabBar.MoreButton.OnClick
	if left.TabBar.PostDragAutoScrollTick != nil {
		a.wireEditorAutoScroll(right)
	}
	right.Editor.OnChange = left.Editor.OnChange
	right.OnError = left.OnError
	right.OnNotify = left.OnNotify
	right.OnFileOpen = left.OnFileOpen
	right.OnFileReload = left.OnFileReload
	right.OnFileClose = left.OnFileClose
	right.OnContentTabClose = left.OnContentTabClose
	right.OnDiagnosticsChanged = left.OnDiagnosticsChanged
	right.FileHandler = left.FileHandler
	right.OnFileHandled = left.OnFileHandled
	right.LinkWorkDir = left.LinkWorkDir
	right.NativeLinks = left.NativeLinks
	right.OnOpenURL = left.OnOpenURL
	right.OnOpenFileLink = left.OnOpenFileLink
	right.OnLinkHover = left.OnLinkHover
	right.ResolveFileLinks = left.ResolveFileLinks
	right.OnBookmarkChanged = left.OnBookmarkChanged
	right.OnNoteAction = left.OnNoteAction
	a.wireDebuggerGutter(right)
	right.OnActiveTabChange = a.editorTabChanged
	a.wireEditorGroupActivation(right)
	right.NameUntitledPlaceholder()
	return right
}

func (a *App) isEditorPathDirty(path string) bool {
	for _, group := range a.editorGroups() {
		if group.IsDirtyPath(path) {
			return true
		}
	}
	return false
}

func (a *App) openEditorFiles() []ui.OpenDocument {
	var files []ui.OpenDocument
	seen := map[string]bool{}
	for _, group := range a.editorGroups() {
		for _, file := range group.OpenFiles() {
			if !seen[file.Path] {
				seen[file.Path] = true
				files = append(files, file)
			}
		}
	}
	return files
}

func (a *App) openEditorDocuments() []ui.OpenDocument {
	docs := a.openEditorFiles()
	for i := range docs {
		docs[i].Text = strings.Join(a.lspLines(docs[i].Path), "\n")
	}
	return docs
}

func (a *App) wireEditorAutoScroll(group *ui.EditorGroupWidget) {
	group.TabBar.PostDragAutoScrollTick = func(generation uint64) {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&ui.TabDragAutoScrollTick{Target: group.TabBar, Generation: generation}))
	}
	group.Editor.PostDragAutoScrollTick = func(generation uint64) {
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&ui.EditorDragAutoScrollTick{Target: group.Editor, Generation: generation}))
	}
}

func (a *App) editorBufferForPath(path string) *buffer.Buffer {
	if buf := a.EditorGroup.BufferForPath(path); buf != nil {
		return buf
	}
	for _, group := range a.editorGroups() {
		if buf := group.BufferForPath(path); buf != nil {
			return buf
		}
	}
	return nil
}

func (a *App) isInlineDiffPath(path string) bool {
	for _, group := range a.editorGroups() {
		if group.IsInlineDiffPath(path) {
			return true
		}
	}
	return false
}

func (app *App) editorTabChanged() {
	app.trackEditorChange()
	app.detectTextConflict()
	app.updateDebugSource(app.EditorGroup.ActiveFilePath(), app.EditorGroup.ActiveBuffer())
	app.refreshDebugControls()
	app.Root.ClearEditorLinkHover()
	if findBar, ok := app.Root.TopOverlayWidget().(*ui.FindBarWidget); ok && findBar.OnEditorTabChange != nil {
		findBar.OnEditorTabChange()
	} else if bar, ok := app.Root.TopOverlayWidget().(*ui.ReplaceBarWidget); ok {
		bar.Current = 0
		bar.Refresh()
	}
	if bar := app.findBar(); bar != nil && bar.Query() != "" {
		return
	}
	app.applySearchHighlights()
}
