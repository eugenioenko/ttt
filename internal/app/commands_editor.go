package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func (a *App) OpenFold() {
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	e := a.EditorGroup.Editor
	if e.Folds == nil || e.WordWrap {
		return
	}
	e.Folds.Resolve()
	e.Folds.Expand(e.Cursor.Line)
}

func (a *App) CloseFold() {
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	e := a.EditorGroup.Editor
	if e.Folds == nil || e.WordWrap {
		return
	}
	e.Folds.Resolve()
	e.Folds.Collapse(e.Cursor.Line)
	if r := e.Folds.ContainingFold(e.Cursor.Line); r != nil {
		e.Cursor.Line = r.StartLine
		e.Cursor.Col = 0
	}
	e.EnsureCursorVisible()
}

func (a *App) editorPathLang() (string, string) {
	return a.EditorGroup.ActiveFilePath(), a.EditorGroup.ActiveLanguage()
}

func (a *App) withEditorLSP(action func(path, lang string, line, col int)) {
	path, lang := a.editorPathLang()
	line, col := a.EditorGroup.ActiveCursor()
	action(path, lang, line, col)
}

func (a *App) TriggerAutocomplete() {
	if !a.Settings.Autocomplete.Enabled {
		return
	}
	if a.IsAutocompleteActive() {
		a.CloseAutocomplete()
		return
	}
	if a.completion.debounce != nil {
		a.completion.debounce.Stop()
	}
	path, lang := a.editorPathLang()
	if a.currentPathCompletionTarget().buf != nil {
		line, col := a.EditorGroup.ActiveCursor()
		a.RequestCompletions(path, lang, line, col, "")
		return
	}
	if lang == "" {
		a.StatusWarn(i18n.Text("status.noLanguageDetectedForThisFile"))
	} else if _, _, ok := a.lspResolve(path, lang); !ok {
		a.StatusWarn(i18n.Format("status.configureLanguageServer", i18n.Args{"lang": lang}))
	} else {
		line, col := a.EditorGroup.ActiveCursor()
		a.RequestCompletions(path, lang, line, col, "")
	}
}

func (a *App) RenameSymbol() {
	if a.EditorGroup.Editor == nil {
		return
	}
	path, lang := a.editorPathLang()
	line, col := a.EditorGroup.ActiveCursor()
	word := a.wordAtCursor()
	a.ShowInputDialog(i18n.Text("general.rename"), i18n.Text("general.newName"), word, func(newName string) {
		if newName != "" && newName != word {
			a.RequestRename(path, lang, line, col, newName)
		}
	})
}

func (a *App) FormatSelection() {
	if a.EditorGroup.Editor == nil {
		return
	}
	path, lang := a.editorPathLang()
	sel := a.EditorGroup.Editor.Selection
	if sel == nil || !sel.Active {
		a.RequestFormatting(path, lang)
		return
	}
	start, end := sel.Range(a.EditorGroup.Editor.Cursor.Line, a.EditorGroup.Editor.Cursor.Col)
	a.RequestRangeFormatting(path, lang, start.Line, start.Col, end.Line, end.Col)
}

func (a *App) CloseTab() {
	if !a.EditorGroup.IsDirty() || a.EditorGroup.HasOtherDocumentView() {
		a.EditorGroup.CloseTab()
		return
	}
	group := a.EditorGroup
	buf := group.ActiveBuffer()
	name := group.ActiveFileName()
	a.ShowConfirmDialog(i18n.Format("dialog.saveChangesTo", i18n.Args{"name": name}),
		[]string{i18n.Text("general.discard"), i18n.Text("general.cancel"), i18n.Text("general.save")},
		[]func(){
			func() {
				a.DismissDialog()
				a.EditorGroup.CloseTab()
			},
			func() {
				a.DismissDialog()
			},
			func() {
				a.DismissDialog()
				if a.EditorGroup != group || group.ActiveBuffer() != buf {
					return
				}
				a.saveInteractiveFile(func() {
					if a.EditorGroup == group && group.ActiveBuffer() == buf && !group.IsDirty() {
						group.CloseTab()
					}
				})
			},
		},
	)
}

func (a *App) ReopenClosedTab() {
	defer a.beginEditorJump()()
	a.EditorGroup.ReopenClosedTab()
}

func (a *App) CloseOtherTabs() {
	if !a.EditorGroup.HasDirtyOtherTabs() {
		a.EditorGroup.CloseOtherTabs()
		return
	}
	a.ShowConfirmDialog(i18n.Text("dialog.otherTabsHaveUnsavedChanges"),
		[]string{i18n.Text("general.abort"), i18n.Text("dialog.closeSaved"), i18n.Text("dialog.discardAll")},
		[]func(){
			func() { a.DismissDialog() },
			func() {
				a.DismissDialog()
				a.EditorGroup.CloseOtherSaved()
			},
			func() {
				a.DismissDialog()
				a.EditorGroup.CloseOtherTabs()
			},
		},
	)
}

func (a *App) CloseAllTabs() {
	if !a.EditorGroup.HasDirtyTabs() {
		a.EditorGroup.CloseAllTabs()
		return
	}
	a.ShowConfirmDialog(i18n.Text("dialog.youHaveUnsavedChanges"),
		[]string{i18n.Text("general.abort"), i18n.Text("dialog.closeSaved"), i18n.Text("dialog.discardAll")},
		[]func(){
			func() { a.DismissDialog() },
			func() {
				a.DismissDialog()
				a.EditorGroup.CloseAllSaved()
			},
			func() {
				a.DismissDialog()
				a.EditorGroup.CloseAllTabs()
			},
		},
	)
}

func (a *App) OpenFile() {
	a.ShowFilePicker(i18n.Text("general.openFile"), i18n.Text("general.open"), "", func(path string) {
		// Not validating the path here: ShowFilePicker already checks that it exists and is a regular file. OpenFile treats a missing path as a new file.
		if err := a.EditorGroup.OpenFile(path); err != nil {
			return
		}
		a.Root.SetFocus(a.EditorGroup)
	})
}

func (a *App) NewFile() {
	a.EditorGroup.NewFile()
	a.Root.SetFocus(a.EditorGroup)
}

func (a *App) NewFileFromText(text string) {
	a.EditorGroup.NewFileFromText(text)
	a.Root.SetFocus(a.EditorGroup)
}

func (a *App) SaveFileAs() {
	a.showSaveFileAs(nil)
}

func (a *App) showSaveFileAs(onSaved func()) {
	current := a.EditorGroup.ActiveFilePath()
	initial := ""
	if !a.EditorGroup.IsActiveVirtual() {
		initial = current
	}
	title := i18n.Text("dialog.saveAs")
	if onSaved != nil {
		title += ": " + a.EditorGroup.ActiveFileName()
	}
	a.ShowInputDialog(title, i18n.Text("general.filename"), initial, func(path string) {
		if path == "" {
			return
		}
		path = a.saveAsPath(path)
		if _, err := a.EditorGroup.SaveAsTargets(path); err != nil {
			a.StatusError(err.Error())
			return
		}
		if saveAsReplaces(initial, path) {
			a.ShowConfirmDialog(
				i18n.Format("dialog.alreadyExistsReplaceIt", i18n.Args{"filename": filepath.Base(path)}),
				[]string{i18n.Text("general.cancel"), i18n.Text("general.replace")},
				[]func(){
					func() { a.DismissDialog() },
					func() { a.DismissDialog(); a.saveFileAs(path, onSaved) },
				},
			)
			return
		}
		if initial != "" && samePath(initial, path) {
			a.checkSaveFile(func() { a.saveFileAs(path, onSaved) })
			return
		}
		a.saveFileAs(path, onSaved)
	})
}

func (a *App) confirmCreateSaveDirectory(path string, retry func()) bool {
	dir, missing := missingSaveDirectory(path)
	if !missing {
		return false
	}
	a.ShowConfirmDialog(
		i18n.Format("dialog.createMissingFolders", i18n.Args{"directory": dir}),
		[]string{i18n.Text("general.cancel"), i18n.Text("general.create")},
		[]func(){
			func() { a.DismissDialog() },
			func() {
				a.DismissDialog()
				if err := os.MkdirAll(dir, 0o755); err != nil {
					a.StatusError(err.Error())
					return
				}
				retry()
			},
		},
	)
	return true
}

func missingSaveDirectory(path string) (string, bool) {
	dir := filepath.Dir(path)
	_, err := os.Stat(dir)
	if err == nil {
		return dir, false
	}
	return dir, errors.Is(err, os.ErrNotExist)
}

func (a *App) saveFileAs(path string, onSaved func()) {
	if a.confirmCreateSaveDirectory(path, func() { a.saveFileAs(path, onSaved) }) {
		return
	}
	targets, err := a.EditorGroup.SaveAsTargets(path)
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	if len(targets) > 0 {
		// Keep the open document's URI when the requested path is an alias.
		path, _ = a.EditorGroup.TabInfo(targets[0])
	}
	oldPath := a.EditorGroup.ActiveFilePath()
	// A snapshot may share its path with a different working buffer.
	if a.EditorGroup.IsActiveVirtual() || a.EditorGroup.ActiveBuffer() != a.EditorGroup.BufferForPath(oldPath) {
		oldPath = ""
	}
	if oldPath != "" && lsp.FileURI(oldPath) == lsp.FileURI(path) {
		path = oldPath
	}
	if a.EditorGroup.SaveAs(path) {
		if oldPath == "" {
			a.trackEditorChange()
		} else {
			a.renameHistoryPath(oldPath, path)
		}
		path, lang := a.editorPathLang()
		if oldPath != path {
			a.codeLenses.Clear(path)
		}
		if oldPath != "" && oldPath != path && a.editorBufferForPath(oldPath) == nil {
			a.closeLSPDocument(oldPath, lang)
		}
		server, _, ok := a.lspResolve(path, lang)
		if len(targets) > 0 || (ok && a.lspDocs.target(path, server).doc != nil) {
			a.NotifyLSPChange(path, lang, a.EditorGroup.ActiveBuffer().Lines)
			if a.codeLenses.enabled() {
				a.codeLenses.schedule(path, lang, "", true)
			}
		}
		a.afterFileSave(path, lang)
		if onSaved != nil {
			onSaved()
		}
	}
}

// saveAsPath resolves a relative name against the primary workspace folder:
// Open Folder does not change the process working directory.
func (a *App) saveAsPath(input string) string {
	path := workspace.ExpandPath(input)
	if filepath.IsAbs(path) || a.Workspace == nil {
		return path
	}
	if base := a.Workspace.Primary(); base != "" {
		return filepath.Join(base, path)
	}
	return path
}

// saveAsReplaces reports whether saving to path would replace an existing
// entry other than the tab's own path. A dangling symlink counts, and so does
// another name for the current file: saving renames over a hard link and
// splits it from the original.
func saveAsReplaces(current, path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if target, err := os.Stat(path); err == nil && target.IsDir() {
			return false
		}
	}
	return current == "" || !samePath(current, path)
}

func samePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return absA == absB
}

func (a *App) SaveFile() {
	a.saveInteractiveFile(nil)
}

func (a *App) SaveFileWithoutFormatting() {
	a.checkSaveFile(func() { a.writeActiveFile(nil, true) })
}

func (a *App) saveInteractiveFile(onSaved func()) {
	a.checkSaveFile(func() { a.doSaveFile(onSaved, true) })
}

func (a *App) saveFile(onSaved func()) {
	a.checkSaveFile(func() { a.doSaveFile(onSaved, false) })
}

func (a *App) checkSaveFile(save func()) {
	path := a.EditorGroup.ActiveFilePath()
	buf := a.EditorGroup.ActiveBuffer()
	if buf != nil && !a.EditorGroup.IsActiveVirtual() && buf.ReadOnlyOnDisk {
		a.ShowConfirmDialog(
			i18n.Format("dialog.isReadOnlyOverwriteAnyway", i18n.Args{"filename": filepath.Base(path)}),
			[]string{i18n.Text("general.cancel"), i18n.Text("general.overwrite")},
			[]func(){
				func() { a.DismissDialog() },
				func() { a.DismissDialog(); a.saveFileCheckingDisk(save) },
			},
		)
		return
	}
	a.saveFileCheckingDisk(save)
}

func (a *App) saveFileCheckingDisk(save func()) {
	path := a.EditorGroup.ActiveFilePath()
	buf := a.EditorGroup.ActiveBuffer()
	saveInDirectory := func() {
		if buf != nil && !a.confirmCreateSaveDirectory(path, save) {
			save()
		}
	}
	if buf != nil && !a.EditorGroup.IsActiveVirtual() && buf.DiskChanged(path) {
		a.confirmDiskOverwrite(path, saveInDirectory)
		return
	}
	saveInDirectory()
}

func (a *App) confirmDiskOverwrite(path string, save func()) {
	buf := a.EditorGroup.ActiveBuffer()
	a.ShowConfirmDialog(
		i18n.Format("dialog.wasModifiedOnDiskOverwriteWithYourVersion", i18n.Args{"filename": filepath.Base(path)}),
		[]string{i18n.Text("general.overwrite"), i18n.Text("general.cancel")},
		[]func(){
			func() {
				a.DismissDialog()
				if a.EditorGroup.ActiveBuffer() == buf && a.EditorGroup.ActiveFilePath() == path {
					save()
				}
			},
			func() { a.DismissDialog() },
		},
	)
}

func (a *App) doSaveFile(onSaved func(), offerSaveAs bool) {
	// Content tabs (image/binary viewers, diffs) hold no buffer: the format/code-action pipeline below must never run against their paths with a stale language.
	if a.EditorGroup.ActiveBuffer() == nil {
		return
	}
	path, lang := a.editorPathLang()
	hasActions := a.Settings.Editor.FormatOnSave || len(a.Settings.LSP.CodeActionsOnSave) > 0
	if hasActions && lang != "" && a.EditorGroup.MergeEditor() == nil {
		// The user may already have approved an overwrite. Only prompt again
		// for a new change during the synchronous save actions.
		before, _ := os.Stat(path)
		a.RunCodeActionsOnSave(path, lang)
		if a.Settings.Editor.FormatOnSave {
			if !a.FormatExternalOnSave(path) {
				a.FormatOnSave(path, lang)
			}
		}
		if !a.EditorGroup.IsActiveVirtual() && changedDuringSave(path, before) {
			a.confirmDiskOverwrite(path, func() { a.writeActiveFile(onSaved, offerSaveAs) })
			return
		}
	}
	a.writeActiveFile(onSaved, offerSaveAs)
}

func changedDuringSave(path string, before os.FileInfo) bool {
	now, err := os.Stat(path)
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	return before == nil || !os.SameFile(before, now) || before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime())
}

func (a *App) writeActiveFile(onSaved func(), offerSaveAs bool) {
	if !a.EditorGroup.Save() {
		if offerSaveAs || a.EditorGroup.IsActiveVirtual() {
			a.showSaveFileAs(onSaved)
		}
		return
	}
	path, lang := a.editorPathLang()
	a.afterFileSave(path, lang)
	if onSaved != nil {
		onSaved()
	}
}

func (a *App) afterFileSave(path, lang string) {
	a.saveDebugSource(path, a.editorBufferForPath(path))
	if filepath.Base(path) == "launch.json" {
		a.refreshDebugConfiguration()
	}
	if lang != "" {
		a.NotifyLSPSave(path, lang, a.EditorGroup.Editor.Buf.Lines)
		a.ScheduleDiagnosticPull(true)
	}
	a.RequestGitGutterForActiveFile()
	a.RefreshSymbols()
	if a.PluginManager != nil && path != "" {
		a.PluginManager.DispatchEvent("file.save", path)
	}
	a.invalidateRepositoryPath(path, RepositoryWorktree)
}

func (a *App) forceQuit() {
	a.persistEditorSession()
	for _, tt := range a.allTerminals() {
		tt.Term.Close()
	}
	*a.Running = false
}

func (a *App) Quit() {
	if a.updateDialog != nil && a.updateDialog.updating {
		return
	}
	if a.quitPending {
		a.quitAction()
		return
	}
	a.quitWithAction(a.forceQuit)
}

func (a *App) quitWithAction(onQuit func()) {
	dirty := false
	for _, group := range a.editorGroups() {
		dirty = dirty || group.AnyDirty()
	}
	if !dirty {
		onQuit()
		return
	}
	a.quitPending = true
	a.quitAction = onQuit
	cancel := func() { a.quitPending = false; a.quitAction = nil; a.DismissDialog() }
	buttons := []string{i18n.Text("general.cancel"), i18n.Text("general.quit")}
	callbacks := []func(){cancel, onQuit}
	showSaveAll := a.Settings.Editor.SaveAllOnQuit
	if a.Settings.Editor.SaveAllOnQuitExceptUnnamed {
		for _, group := range a.editorGroups() {
			for i := 0; i < group.TabCount(); i++ {
				if group.IsTabUnnamed(i) {
					showSaveAll = false
					break
				}
			}
		}
	}
	if showSaveAll {
		buttons = append(buttons, i18n.Text("dialog.saveAllQuit"))
		callbacks = append(callbacks, func() {
			cancel()
			a.saveAll(onQuit, a.Root.TopOverlayWidget())
		})
	}
	hint := ""
	if a.Reg != nil {
		if cmd, ok := a.Reg.Get("editor.quit"); ok && cmd.Shortcut != "" {
			hint = i18n.Format("dialog.pressCtrlQToForceQuit", i18n.Args{"shortcut": cmd.Shortcut})
		}
	}
	dialog := a.ShowConfirmDialogEx(i18n.Text("dialog.unsavedChanges"), hint, buttons, callbacks)
	dialog.OnDismiss = cancel
}

func (a *App) SaveAll() {
	if a.Root.HasModalOverlay() {
		return
	}
	group := a.EditorGroup
	tabID, path := group.ActiveTabID(), group.ActiveFilePath()
	a.saveAll(func() {
		a.activateEditorGroup(group)
		if !group.SwitchToTabByID(tabID) {
			// Save As can replace the starting tab; follow its saved replacement.
			group.SwitchToTabByPath(path)
		}
		a.FocusEditor()
	}, a.Root.TopOverlayWidget())
}

func (a *App) saveAll(onDone func(), previousOverlay ui.Widget) {
	if a.Root.TopOverlayWidget() != previousOverlay {
		return
	}
	next := -1
	for i := 0; i < a.EditorGroup.TabCount(); i++ {
		if _, dirty := a.EditorGroup.TabInfo(i); !dirty {
			continue
		}
		if !a.EditorGroup.IsTabUnnamed(i) {
			next = i
			break
		}
		if next < 0 {
			next = i
		}
	}
	if next < 0 {
		for _, group := range a.editorGroups() {
			if group != a.EditorGroup && group.AnyDirty() {
				// Switching groups closes the search bar, so take the overlay baseline after that.
				a.closeFindBarOnGroupChange()
				previousOverlay = a.Root.TopOverlayWidget()
				a.activateEditorGroup(group)
				a.FocusEditor()
				a.saveAll(onDone, previousOverlay)
				return
			}
		}
		if onDone != nil {
			onDone()
		}
		return
	}
	a.EditorGroup.SwitchTab(next)
	a.saveFile(func() { a.saveAll(onDone, previousOverlay) })
}

// hunkStarts returns the buffer-line indices (0-based) at which each diff hunk
// begins. A hunk is a maximal run of consecutive non-Unchanged lines; its start
// is the first line of that run.
func hunkStarts(changes []diff.LineChangeKind) []int {
	var starts []int
	for i := 0; i < len(changes); i++ {
		if changes[i] != diff.LineUnchanged && (i == 0 || changes[i-1] == diff.LineUnchanged) {
			starts = append(starts, i)
		}
	}
	return starts
}

// DiffNextHunk moves the cursor to the start of the next changed hunk after the
// current cursor line. No-op when git-gutter data is unavailable or there is no
// following hunk.
func (a *App) DiffNextHunk() {
	if a.diffHunkStep(1) {
		return
	}
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	changes := a.EditorGroup.Editor.LineChanges
	if len(changes) == 0 {
		a.StatusNotify(i18n.Text("status.noChangesInThisFile"))
		return
	}
	line, _ := a.EditorGroup.ActiveCursor() // 0-based
	target := -1
	for _, s := range hunkStarts(changes) {
		if s > line {
			target = s
			break
		}
	}
	if target < 0 {
		a.StatusNotify(i18n.Text("status.noMoreChangesBelow"))
		return
	}
	a.EditorGroup.GoToLine(target + 1) // GoToLine is 1-based
}

// DiffPrevHunk moves the cursor to the start of the previous changed hunk before
// the current cursor line. No-op when git-gutter data is unavailable or there is
// no preceding hunk.
func (a *App) DiffPrevHunk() {
	if a.diffHunkStep(-1) {
		return
	}
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	changes := a.EditorGroup.Editor.LineChanges
	if len(changes) == 0 {
		a.StatusNotify(i18n.Text("status.noChangesInThisFile"))
		return
	}
	line, _ := a.EditorGroup.ActiveCursor() // 0-based
	target := -1
	for _, s := range hunkStarts(changes) {
		if s < line {
			target = s
		} else {
			break
		}
	}
	if target < 0 {
		a.StatusNotify(i18n.Text("status.noMoreChangesAbove"))
		return
	}
	a.EditorGroup.GoToLine(target + 1) // GoToLine is 1-based
}

func (a *App) DiffToggleWrap() {
	if surface := a.EditorGroup.ActiveDiffModeSurface(); surface != nil {
		surface.SetWrapMode(surface.WrapMode().Toggle())
	}
}

func (a *App) DiffToggleUnified() {
	if surface := a.EditorGroup.ActiveDiffModeSurface(); surface != nil {
		surface.SetMode(surface.Mode().Toggle())
	}
}

func (a *App) DiffUseSplitMode() {
	if surface := a.EditorGroup.ActiveDiffModeSurface(); surface != nil {
		surface.SetMode(ui.DiffModeSplit)
	}
}

func (a *App) DiffUseUnifiedMode() {
	if surface := a.EditorGroup.ActiveDiffModeSurface(); surface != nil {
		surface.SetMode(ui.DiffModeUnified)
	}
}

func (a *App) DiffUseChangesOnlyContext() {
	if surface := a.EditorGroup.ActiveDiffContextSurface(); surface != nil {
		surface.SetContextMode(ui.DiffContextChangesOnly)
	}
}

func (a *App) DiffUseFullFileContext() {
	if surface := a.EditorGroup.ActiveDiffContextSurface(); surface != nil {
		surface.SetContextMode(ui.DiffContextFullFile)
	}
}

func (a *App) ToggleMarkdownPreview() { a.EditorGroup.ToggleMarkdownPreview() }

func registerEditorCommands(app *App) {
	reg := app.Reg
	reg.Register(command.Command{
		ID: "editor.toggleMarkdownPreview", Title: i18n.Text("command.toggleMarkdownPreview"),
		Keywords: []string{"markdown", "preview", "source"}, Handler: app.ToggleMarkdownPreview,
	})

	reg.Register(command.Command{
		ID: "editor.toggleDiff", Title: i18n.Text("command.gitToggleInlineDiff"),
		Keywords: []string{"git", "diff", "inline", "changes", "head", "edit"},
		Handler:  app.ToggleInlineDiff,
	})

	reg.Register(command.Command{
		ID: "diff.nextHunk", Title: i18n.Text("command.gitNextChangedHunk"),
		Keywords: []string{"git", "diff", "hunk", "change", "navigate"},
		Handler:  app.DiffNextHunk,
	})

	reg.Register(command.Command{
		ID: "diff.prevHunk", Title: i18n.Text("command.gitPreviousChangedHunk"),
		Keywords: []string{"git", "diff", "hunk", "change", "navigate"},
		Handler:  app.DiffPrevHunk,
	})

	reg.Register(command.Command{
		ID: "diff.toggleWrap", Title: i18n.Text("command.gitToggleDiffWrap"),
		Keywords: []string{"git", "diff", "wrap", "line"},
		Handler:  app.DiffToggleWrap,
	})

	reg.Register(command.Command{
		ID: "diff.toggleUnified", Title: i18n.Text("command.gitToggleUnifiedDiff"),
		Keywords: []string{"git", "diff", "unified", "split", "stack"},
		Handler:  app.DiffToggleUnified,
	})

	reg.Register(command.Command{
		ID: "diff.splitView", Title: i18n.Text("command.gitSplitDiff"),
		Keywords: []string{"git", "diff", "split", "side by side", "mode"},
		Handler:  app.DiffUseSplitMode,
	})

	reg.Register(command.Command{
		ID: "diff.unifiedView", Title: i18n.Text("command.gitUnifiedDiff"),
		Keywords: []string{"git", "diff", "unified", "stack", "mode"},
		Handler:  app.DiffUseUnifiedMode,
	})

	reg.Register(command.Command{
		ID: "diff.changesOnlyView", Title: i18n.Text("command.gitShowChangesOnly"),
		Keywords: []string{"git", "diff", "compact", "collapsed", "context", "hunks"},
		Handler:  app.DiffUseChangesOnlyContext,
	})

	reg.Register(command.Command{
		ID: "diff.fullFileView", Title: i18n.Text("command.gitShowFullFile"),
		Keywords: []string{"git", "diff", "extended", "context", "complete", "file"},
		Handler:  app.DiffUseFullFileContext,
	})

	reg.Register(command.Command{
		ID: "editor.focus", Title: i18n.Text("command.viewFocusEditor"),
		Keywords: []string{"editor"},
		Handler:  app.FocusEditor,
	})

	reg.Register(command.Command{
		ID: "editor.autocomplete", Title: i18n.Text("command.triggerAutocomplete"),
		Keywords: []string{"editor", "completion", "suggest", "intellisense"},
		Handler:  app.TriggerAutocomplete,
	})

	reg.Register(command.Command{
		ID: "editor.hover", Title: i18n.Text("command.showHover"),
		Keywords: []string{"editor", "tooltip", "info"},
		Handler:  app.ShowCursorHover,
	})

	reg.Register(command.Command{
		ID: "editor.navigateBack", Title: i18n.Text("command.navigateBack"),
		Keywords: []string{"editor", "navigate", "history", "previous location"},
		Handler:  app.NavigateBack,
	})

	reg.Register(command.Command{
		ID: "editor.navigateForward", Title: i18n.Text("command.navigateForward"),
		Keywords: []string{"editor", "navigate", "history", "next location"},
		Handler:  app.NavigateForward,
	})

	reg.Register(command.Command{
		ID: "editor.goToDefinition", Title: i18n.Text("command.goToDefinition"),
		Keywords: []string{"editor", "navigate", "jump"},
		Handler:  func() { app.withEditorLSP(app.RequestDefinition) },
	})

	reg.Register(command.Command{
		ID: "editor.goToImplementation", Title: i18n.Text("command.goToImplementation"),
		Keywords: []string{"editor", "navigate", "jump"},
		Handler:  func() { app.withEditorLSP(app.RequestImplementation) },
	})

	reg.Register(command.Command{
		ID: "editor.goToTypeDefinition", Title: i18n.Text("command.goToTypeDefinition"),
		Keywords: []string{"editor", "navigate", "jump"},
		Handler:  func() { app.withEditorLSP(app.RequestTypeDefinition) },
	})

	reg.Register(command.Command{
		ID: "editor.findReferences", Title: i18n.Text("command.findAllReferences"),
		Keywords: []string{"editor", "navigate", "search", "usages"},
		Handler:  func() { app.withEditorLSP(app.RequestReferences) },
	})

	reg.Register(command.Command{
		ID: "editor.rename", Title: i18n.Text("command.renameSymbol"),
		Keywords: []string{"editor", "refactor"},
		Handler:  app.RenameSymbol,
	})

	reg.Register(command.Command{
		ID: "editor.codeActions", Title: i18n.Text("command.codeActions"),
		Keywords: []string{"editor", "lsp", "refactor", "quick fix"},
		Handler:  app.RequestInteractiveCodeActions,
	})

	reg.Register(command.Command{
		ID: "editor.runCodeLens", Title: i18n.Text("command.runCodeLens"),
		Keywords: []string{"editor", "lsp", "code lens", "lens", "action"},
		Handler:  app.ShowCodeLensPicker,
	})

	reg.Register(command.Command{
		ID: "editor.organizeImports", Title: i18n.Text("command.sourceActionOrganizeImports"),
		Keywords: []string{"editor", "source", "cleanup"},
		Handler: func() {
			path, lang := app.editorPathLang()
			app.RequestCodeAction(path, lang, "source.organizeImports")
		},
	})

	reg.Register(command.Command{
		ID: "editor.fixAll", Title: i18n.Text("command.sourceActionFixAll"),
		Keywords: []string{"editor", "source", "lint", "autofix"},
		Handler: func() {
			path, lang := app.editorPathLang()
			app.RequestCodeAction(path, lang, "source.fixAll")
		},
	})

	reg.Register(command.Command{
		ID: "editor.formatDocument", Title: i18n.Text("command.sourceActionFormatDocument"),
		Keywords: []string{"editor", "source", "prettier", "beautify"},
		Handler: func() {
			path, lang := app.editorPathLang()
			app.RequestFormatting(path, lang)
		},
	})

	reg.Register(command.Command{
		ID: "editor.formatSelection", Title: i18n.Text("command.sourceActionFormatSelection"),
		Keywords: []string{"editor", "source", "prettier", "beautify"},
		Handler:  app.FormatSelection,
	})

	reg.Register(command.Command{
		ID: "lsp.restartServer", Title: i18n.Text("command.lSPServerRestart"),
		Keywords: []string{"lsp", "language server", "restart", "reload"},
		Handler:  app.RestartLSPServer,
	})

	reg.Register(command.Command{
		ID: "editor.formatExternal", Title: i18n.Text("command.formatDocumentExternalFormatter"),
		Keywords: []string{"editor", "format", "formatter", "external"},
		Handler:  app.RunExternalFormatter,
	})

	reg.Register(command.Command{
		ID: "tab.next", Title: i18n.Text("command.viewNextTab"),
		Keywords: []string{"tab", "switch"},
		Handler:  func() { app.contextNextTab() },
	})

	reg.Register(command.Command{
		ID: "tab.prev", Title: i18n.Text("command.viewPreviousTab"),
		Keywords: []string{"tab", "switch"},
		Handler:  func() { app.contextPrevTab() },
	})

	reg.Register(command.Command{
		ID: "tab.close", Title: i18n.Text("command.viewCloseTab"),
		Keywords: []string{"tab"},
		Handler:  app.CloseTab,
	})

	reg.Register(command.Command{
		ID: "tab.reopenClosed", Title: i18n.Text("command.viewReopenClosedTab"),
		Keywords: []string{"tab", "reopen", "restore", "undo", "close"},
		Handler:  app.ReopenClosedTab,
	})

	reg.Register(command.Command{
		ID: "tab.closeOthers", Title: i18n.Text("command.viewCloseOtherTabs"),
		Keywords: []string{"tab"},
		Handler:  app.CloseOtherTabs,
	})

	reg.Register(command.Command{
		ID: "tab.closeAll", Title: i18n.Text("command.viewCloseAllTabs"),
		Keywords: []string{"tab"},
		Handler:  app.CloseAllTabs,
	})

	reg.Register(command.Command{
		ID: "tab.closeAllSaved", Title: i18n.Text("command.viewCloseAllSavedTabs"),
		Keywords: []string{"tab", "close", "saved"},
		Handler:  func() { app.EditorGroup.CloseAllSaved() },
	})

	reg.Register(command.Command{
		ID: "tab.pin", Title: i18n.Text("command.viewTogglePinTab"),
		Keywords: []string{"tab", "pin", "unpin"},
		Handler:  func() { app.EditorGroup.TogglePinTab() },
	})

	reg.Register(command.Command{
		ID: "tab.moveLeft", Title: i18n.Text("command.viewMoveTabLeft"),
		Keywords: []string{"tab", "reorder", "move", "left"},
		Handler:  func() { app.EditorGroup.MoveActiveTab(-1) },
	})

	reg.Register(command.Command{
		ID: "tab.moveRight", Title: i18n.Text("command.viewMoveTabRight"),
		Keywords: []string{"tab", "reorder", "move", "right"},
		Handler:  func() { app.EditorGroup.MoveActiveTab(1) },
	})

	reg.Register(command.Command{
		ID: "diff.extendedView", Title: i18n.Text("command.gitExtendedDiff"), Hidden: true,
		Handler: app.DiffUseFullFileContext,
	})

	reg.Register(command.Command{
		ID: "diff.compactView", Title: i18n.Text("command.gitCompactDiff"), Hidden: true,
		Handler: app.DiffUseChangesOnlyContext,
	})

	reg.Register(command.Command{
		ID: "fold.toggle", Title: i18n.Text("command.toggleFold"),
		Keywords: []string{"editor", "collapse", "expand", "hide", "lines"},
		Handler: func() {
			if !app.EditorGroup.IsEditorActive() {
				return
			}
			e := app.EditorGroup.Editor
			if e.Folds != nil && !e.WordWrap {
				e.Folds.Resolve()
				e.Folds.Toggle(e.Cursor.Line)
			}
		},
	})

	reg.Register(command.Command{
		ID: "fold.open", Title: i18n.Text("command.openFold"),
		Keywords: []string{"editor", "expand", "show", "lines"},
		Handler:  app.OpenFold,
	})

	reg.Register(command.Command{
		ID: "fold.close", Title: i18n.Text("command.closeFold"),
		Keywords: []string{"editor", "collapse", "hide", "lines"},
		Handler:  app.CloseFold,
	})

	reg.Register(command.Command{
		ID: "fold.collapseAll", Title: i18n.Text("command.foldAll"),
		Keywords: []string{"editor", "collapse", "expand", "hide", "lines"},
		Handler: func() {
			if !app.EditorGroup.IsEditorActive() {
				return
			}
			e := app.EditorGroup.Editor
			if e.Folds != nil && !e.WordWrap {
				e.Folds.Resolve()
				e.Folds.CollapseAll()
				e.EnsureCursorVisible()
			}
		},
	})

	reg.Register(command.Command{
		ID: "fold.expandAll", Title: i18n.Text("command.unfoldAll"),
		Keywords: []string{"editor", "collapse", "expand", "hide", "lines"},
		Handler: func() {
			if !app.EditorGroup.IsEditorActive() {
				return
			}
			e := app.EditorGroup.Editor
			if e.Folds != nil {
				e.Folds.ExpandAll()
			}
		},
	})

	reg.Register(command.Command{
		ID: "file.open", Title: i18n.Text("general.openFile"),
		Keywords: []string{"file", "open"},
		Handler:  app.OpenFile,
	})

	reg.Register(command.Command{
		ID: "file.new", Title: i18n.Text("general.newFile"),
		Keywords: []string{"file", "create"},
		Handler:  app.NewFile,
	})

	reg.Register(command.Command{
		ID: "file.save", Title: i18n.Text("command.saveFile"),
		Keywords: []string{"file", "write"},
		Handler:  app.SaveFile,
	})

	reg.Register(command.Command{
		ID: "file.saveWithoutFormatting", Title: i18n.Text("command.saveWithoutFormatting"),
		Keywords: []string{"file", "write", "format"},
		Handler:  app.SaveFileWithoutFormatting,
	})

	reg.Register(command.Command{
		ID: "file.saveAs", Title: i18n.Text("command.saveAs"),
		Keywords: []string{"file", "write", "export"},
		Handler:  app.SaveFileAs,
	})

	reg.Register(command.Command{
		ID: "file.saveAll", Title: i18n.Text("general.saveAll"),
		Keywords: []string{"file", "write"},
		Handler:  app.SaveAll,
	})

	reg.Register(command.Command{
		ID: "file.reloadFromDisk", Title: i18n.Text("command.reloadFileFromDisk"),
		Keywords: []string{"file", "reload", "refresh"},
		Handler:  app.ReloadActiveFile,
	})

	reg.Register(command.Command{
		ID: "editor.undo", Title: i18n.Text("general.undo"),
		Keywords: []string{"editor", "revert"},
		Handler:  func() { app.EditorGroup.Undo() },
	})

	reg.Register(command.Command{
		ID: "editor.redo", Title: i18n.Text("general.redo"),
		Keywords: []string{"editor"},
		Handler:  func() { app.EditorGroup.Redo() },
	})

	reg.Register(command.Command{
		ID: "editor.selectAll", Title: i18n.Text("command.selectAll"),
		Keywords: []string{"editor", "selection"},
		Handler:  func() { app.EditorGroup.SelectAll() },
	})

	reg.Register(command.Command{
		ID: "editor.copy", Title: i18n.Text("general.copy"),
		Keywords: []string{"editor", "clipboard"},
		Handler:  app.Copy,
	})

	reg.Register(command.Command{
		ID: "editor.cut", Title: i18n.Text("general.cut"),
		Keywords: []string{"editor", "clipboard"},
		Handler:  app.Cut,
	})

	reg.Register(command.Command{
		ID: "editor.paste", Title: i18n.Text("general.paste"),
		Keywords: []string{"editor", "clipboard"},
		Handler:  app.Paste,
	})

	reg.Register(command.Command{
		ID: "editor.moveLineUp", Title: i18n.Text("command.moveLineUp"),
		Keywords: []string{"editor", "lines"},
		Handler:  func() { app.EditorGroup.MoveLineUp() },
	})
	reg.Register(command.Command{
		ID: "editor.moveLineDown", Title: i18n.Text("command.moveLineDown"),
		Keywords: []string{"editor", "lines"},
		Handler:  func() { app.EditorGroup.MoveLineDown() },
	})
	reg.Register(command.Command{
		ID: "editor.duplicateLine", Title: i18n.Text("command.duplicateLine"),
		Keywords: []string{"editor", "lines", "clone"},
		Handler:  func() { app.EditorGroup.DuplicateLine() },
	})
	reg.Register(command.Command{
		ID: "editor.deleteLine", Title: i18n.Text("command.deleteLine"),
		Keywords: []string{"editor", "lines", "remove"},
		Handler:  func() { app.EditorGroup.DeleteLine() },
	})
	reg.Register(command.Command{
		ID: "editor.joinLines", Title: i18n.Text("command.joinLines"),
		Keywords: []string{"editor", "lines", "merge", "combine"},
		Handler:  func() { app.EditorGroup.JoinLines() },
	})
	reg.Register(command.Command{
		ID: "editor.insertLineBelow", Title: i18n.Text("command.insertLineBelow"),
		Keywords: []string{"editor", "lines"},
		Handler:  func() { app.EditorGroup.InsertLineBelow() },
	})
	reg.Register(command.Command{
		ID: "editor.insertLineAbove", Title: i18n.Text("command.insertLineAbove"),
		Keywords: []string{"editor", "lines"},
		Handler:  func() { app.EditorGroup.InsertLineAbove() },
	})
	reg.Register(command.Command{
		ID: "editor.toggleComment", Title: i18n.Text("command.toggleLineComment"),
		Keywords: []string{"editor", "comment", "uncomment"},
		Handler:  func() { app.EditorGroup.ToggleLineComment() },
	})
	reg.Register(command.Command{
		ID: "editor.goToFileStart", Title: i18n.Text("command.goToStartOfFile"),
		Keywords: []string{"editor", "navigate", "top", "beginning", "document"},
		Handler:  func() { app.EditorGroup.MoveToFileEdge(false, false) },
	})
	reg.Register(command.Command{
		ID: "editor.goToFileEnd", Title: i18n.Text("command.goToEndOfFile"),
		Keywords: []string{"editor", "navigate", "bottom", "document"},
		Handler:  func() { app.EditorGroup.MoveToFileEdge(true, false) },
	})
	reg.Register(command.Command{
		ID: "editor.selectToFileStart", Title: i18n.Text("command.selectToStartOfFile"),
		Keywords: []string{"editor", "selection", "top", "beginning", "document"},
		Handler:  func() { app.EditorGroup.MoveToFileEdge(false, true) },
	})
	reg.Register(command.Command{
		ID: "editor.selectToFileEnd", Title: i18n.Text("command.selectToEndOfFile"),
		Keywords: []string{"editor", "selection", "bottom", "document"},
		Handler:  func() { app.EditorGroup.MoveToFileEdge(true, true) },
	})
	reg.Register(command.Command{
		ID: "editor.goToLineStart", Title: i18n.Text("command.goToStartOfLine"),
		Keywords: []string{"editor", "navigate", "home", "beginning", "indent"},
		Handler:  func() { app.EditorGroup.MoveToLineEdge(false, false) },
	})
	reg.Register(command.Command{
		ID: "editor.goToLineEnd", Title: i18n.Text("command.goToEndOfLine"),
		Keywords: []string{"editor", "navigate", "end"},
		Handler:  func() { app.EditorGroup.MoveToLineEdge(true, false) },
	})
	reg.Register(command.Command{
		ID: "editor.selectToLineStart", Title: i18n.Text("command.selectToStartOfLine"),
		Keywords: []string{"editor", "selection", "home", "beginning", "indent"},
		Handler:  func() { app.EditorGroup.MoveToLineEdge(false, true) },
	})
	reg.Register(command.Command{
		ID: "editor.selectToLineEnd", Title: i18n.Text("command.selectToEndOfLine"),
		Keywords: []string{"editor", "selection", "end"},
		Handler:  func() { app.EditorGroup.MoveToLineEdge(true, true) },
	})
	reg.Register(command.Command{
		ID: "editor.selectLine", Title: i18n.Text("command.selectLine"),
		Keywords: []string{"editor", "selection", "line"},
		Handler:  func() { app.EditorGroup.SelectLine() },
	})
	reg.Register(command.Command{
		ID: "editor.selectCharLeft", Title: i18n.Text("command.selectCharLeft"),
		Keywords: []string{"editor", "selection", "multicursor"},
		Handler:  func() { app.EditorGroup.SelectCharacter(false) },
	})
	reg.Register(command.Command{
		ID: "editor.selectCharRight", Title: i18n.Text("command.selectCharRight"),
		Keywords: []string{"editor", "selection", "multicursor"},
		Handler:  func() { app.EditorGroup.SelectCharacter(true) },
	})
	reg.Register(command.Command{
		ID: "editor.moveWordLeft", Title: i18n.Text("command.moveWordLeft"),
		Keywords: []string{"editor", "navigate"},
		Handler:  func() { app.EditorGroup.MoveWordLeft(false) },
	})
	reg.Register(command.Command{
		ID: "editor.moveWordRight", Title: i18n.Text("command.moveWordRight"),
		Keywords: []string{"editor", "navigate"},
		Handler:  func() { app.EditorGroup.MoveWordRight(false) },
	})
	reg.Register(command.Command{
		ID: "editor.selectWordLeft", Title: i18n.Text("command.selectWordLeft"),
		Keywords: []string{"editor", "selection"},
		Handler:  func() { app.EditorGroup.MoveWordLeft(true) },
	})
	reg.Register(command.Command{
		ID: "editor.selectWordRight", Title: i18n.Text("command.selectWordRight"),
		Keywords: []string{"editor", "selection"},
		Handler:  func() { app.EditorGroup.MoveWordRight(true) },
	})
	reg.Register(command.Command{
		ID: "editor.deleteWordLeft", Title: i18n.Text("command.deleteWordLeft"),
		Keywords: []string{"editor"},
		Handler:  func() { app.EditorGroup.DeleteWordLeft() },
	})
	reg.Register(command.Command{
		ID: "editor.deleteWordRight", Title: i18n.Text("command.deleteWordRight"),
		Keywords: []string{"editor"},
		Handler:  func() { app.EditorGroup.DeleteWordRight() },
	})

	reg.Register(command.Command{
		ID: "multicursor.selectNext", Title: i18n.Text("command.addNextOccurrence"),
		Keywords: []string{"editor", "multicursor", "selection"},
		Handler:  func() { app.EditorGroup.SelectNextOccurrence() },
	})
	reg.Register(command.Command{
		ID: "multicursor.addCursorAbove", Title: i18n.Text("command.addCursorAbove"),
		Keywords: []string{"editor", "multicursor"},
		Handler:  app.AddCursorAbove,
	})
	reg.Register(command.Command{
		ID: "multicursor.addCursorBelow", Title: i18n.Text("command.addCursorBelow"),
		Keywords: []string{"editor", "multicursor"},
		Handler:  app.AddCursorBelow,
	})
	reg.Register(command.Command{
		ID: "multicursor.selectAll", Title: i18n.Text("command.selectAllOccurrences"),
		Keywords: []string{"editor", "multicursor", "selection"},
		Handler:  func() { app.EditorGroup.SelectAllOccurrences() },
	})
	reg.Register(command.Command{
		ID: "multicursor.undoCursor", Title: i18n.Text("command.undoLastCursor"),
		Keywords: []string{"editor", "multicursor"},
		Handler:  func() { app.EditorGroup.UndoLastCursor() },
	})
	reg.Register(command.Command{
		ID: "editor.splitSelectionToLines", Title: i18n.Text("command.splitSelectionIntoLines"),
		Keywords: []string{"editor", "multicursor", "selection"},
		Handler:  func() { app.EditorGroup.SplitSelectionToLines() },
	})

	reg.Register(command.Command{
		ID: "editor.sortLinesAsc", Title: i18n.Text("command.sortLinesAscending"),
		Keywords: []string{"editor", "lines", "order"},
		Handler:  func() { app.EditorGroup.SortLinesAsc() },
	})
	reg.Register(command.Command{
		ID: "editor.sortLinesDesc", Title: i18n.Text("command.sortLinesDescending"),
		Keywords: []string{"editor", "lines", "order"},
		Handler:  func() { app.EditorGroup.SortLinesDesc() },
	})
	reg.Register(command.Command{
		ID: "editor.reverseLines", Title: i18n.Text("command.reverseLines"),
		Keywords: []string{"editor", "lines", "flip"},
		Handler:  func() { app.EditorGroup.ReverseLines() },
	})
	reg.Register(command.Command{
		ID: "editor.uniqueLines", Title: i18n.Text("command.uniqueLines"),
		Keywords: []string{"editor", "lines", "deduplicate", "distinct"},
		Handler:  func() { app.EditorGroup.UniqueLines() },
	})
	reg.Register(command.Command{
		ID: "editor.trimTrailingWhitespace", Title: i18n.Text("command.trimTrailingWhitespace"),
		Keywords: []string{"editor", "lines", "whitespace", "trim", "spaces"},
		Handler:  func() { app.EditorGroup.TrimTrailingWhitespaceLines() },
	})

	reg.Register(command.Command{
		ID: "editor.upperCase", Title: i18n.Text("command.transformToUppercase"),
		Keywords: []string{"editor", "case", "capitalize"},
		Handler:  func() { app.EditorGroup.UpperCase() },
	})
	reg.Register(command.Command{
		ID: "editor.lowerCase", Title: i18n.Text("command.transformToLowercase"),
		Keywords: []string{"editor", "case"},
		Handler:  func() { app.EditorGroup.LowerCase() },
	})
	reg.Register(command.Command{
		ID: "editor.titleCase", Title: i18n.Text("command.transformToTitlecase"),
		Keywords: []string{"editor", "case", "capitalize"},
		Handler:  func() { app.EditorGroup.TitleCase() },
	})

	reg.Register(command.Command{
		ID: "editor.goToMatchingBracket", Title: i18n.Text("command.goToMatchingBracket"),
		Keywords: []string{"editor", "navigate", "parenthesis", "brace"},
		Handler:  func() { app.EditorGroup.GoToMatchingBracket() },
	})

	reg.Register(command.Command{
		ID: "editor.quit", Title: i18n.Text("general.quit"),
		Keywords: []string{"exit", "close"},
		Handler:  app.Quit,
	})
}

func (a *App) AddCursorAbove() {
	a.EditorGroup.AddCursorAbove()
}

func (a *App) AddCursorBelow() {
	a.EditorGroup.AddCursorBelow()
}

// diffHunkStep navigates change blocks inside a diff view, where the buffer
// API and the git gutter do not apply. It reports whether it handled the key:
// false leaves normal file tabs on their existing gutter behaviour. Stops at
// the ends with a notification and never wraps, matching the palette command
// contract; plugins that want wrap-around build it from editor.diff().
func (a *App) diffHunkStep(delta int) bool {
	hunks, at, goTo := activeDiffHunks(a.EditorGroup)
	if goTo == nil {
		return false
	}
	if len(hunks) == 0 {
		a.StatusNotify(i18n.Text("status.noChangesInThisDiff"))
		return true
	}
	target := at + delta
	if delta > 0 && at == 0 {
		target = 1
	}
	if target < 1 {
		a.StatusNotify(i18n.Text("status.noMoreChangesAbove"))
		return true
	}
	if target > len(hunks) {
		a.StatusNotify(i18n.Text("status.noMoreChangesBelow"))
		return true
	}
	if err := goTo(target); err != nil {
		a.StatusNotify(err.Error())
	}
	return true
}

// activeDiffHunks resolves the diff surface that navigation and the plugin
// API both work on. Commit Details spans files and answers as a whole, so it
// is checked before the single-file diff widget.
func activeDiffHunks(eg *ui.EditorGroupWidget) (hunks []ui.DiffHunk, at int, goTo func(int) error) {
	if detail := eg.ActiveCommitDetailWidget(); detail != nil {
		fileIndex, row := detail.ViewportFileAndRow()
		return detail.Hunks(), detail.HunkAt(fileIndex, row), detail.GoToHunk
	}
	if dv := eg.ActiveDiffWidget(); dv != nil {
		return dv.Hunks(), dv.HunkAt(dv.CursorRow()), dv.GoToHunk
	}
	// An editable inline diff is attached to the file tab, so it is not an
	// ActiveDiffWidget and has to be asked for separately.
	if dv := eg.ActiveInlineDiff(); dv != nil {
		return dv.Hunks(), dv.HunkAt(dv.CursorRow()), dv.GoToHunk
	}
	return nil, 0, nil
}
