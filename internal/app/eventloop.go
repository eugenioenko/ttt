package app

import (
	"fmt"
	"github.com/eugenioenko/ttt/internal/highlight"
	"github.com/eugenioenko/ttt/internal/i18n"
	"log/slog"
	"time"

	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/view"

	"github.com/gdamore/tcell/v3"
)

type highlightStep struct{}
type eventLoopShutdown struct{}

const highlightStepBudget = 4 * time.Millisecond

func RunEventLoop(
	screen *term.TcellScreen,
	renderer *render.Renderer,
	app *App,
	running *bool,
	closeTerminal func(panelID string),
	onStartupComplete func(),
) {
	app.eventLoopDoneSignal()
	defer app.closeEventLoopDone()
	defer app.Root.CancelPointerCapture()
	defer app.ShutdownGitReads()
	if app.Watcher != nil {
		defer func() { _ = app.Watcher.Close() }()
	}
	if app.Repository != nil {
		defer app.Repository.Close()
	}
	defer app.CloseTasks()
	defer app.stopBorderTracer()
	defer app.persistEditorSession()

	lastGutterFile := ""
	lastGutterRepo := ""
	lastTabKey := ui.TabEventKey{}
	lastOutlineFile := ""
	lastOutlineLine := -1
	lastCursorLine := -1
	lastCursorCol := -1
	lastCursorKey := ui.TabEventKey{}

	cursorPosition := func() (int, int) {
		if app.EditorGroup.IsEditorActive() {
			cur := app.EditorGroup.SearchPane().Cursor
			return cur.Line, cur.Col
		}
		return app.EditorGroup.ActiveCursor()
	}

	syncStatus := func() {
		app.syncRepositoryObservation()
		line, col := app.EditorGroup.ActiveCursor()
		filePath := app.EditorGroup.ActiveFilePath()
		cursorCount := app.EditorGroup.MultiCursorCount()

		positionLine, positionCol := cursorPosition()
		posText := i18n.Format("status.lnCol", i18n.Args{"line": positionLine + 1, "column": positionCol + 1})
		if cursorCount > 1 {
			posText += i18n.Format("status.cursors", i18n.Args{"cursorCount": cursorCount})
		}
		app.Status.SetSegment(view.StatusSegment{ID: "position", Side: "right", Priority: 100, Text: posText})

		app.Status.SetSegment(view.StatusSegment{ID: "encoding", Side: "right", Priority: 300, Text: "UTF-8"})

		lineEnding := "\n"
		if buf := app.EditorGroup.ActiveBuffer(); buf != nil {
			lineEnding = buf.LineEnding
		}
		eolLabel := "LF"
		if lineEnding == "\r\n" {
			eolLabel = "CRLF"
		}
		app.Status.SetSegment(view.StatusSegment{ID: "eol", Side: "right", Priority: 400, Text: eolLabel})

		app.Explorer.SetActiveFile(filePath)
		app.SyncWatched()

		var tabSize int
		var useTabs bool
		if app.EditorGroup.Editor != nil && app.EditorGroup.Editor.TabSize > 0 {
			tabSize = app.EditorGroup.Editor.TabSize
			useTabs = app.EditorGroup.Editor.UseTabs
		} else {
			tabSize = app.Settings.Editor.TabSize
			useTabs = !app.Settings.Editor.InsertSpaces
		}
		indentLabel := i18n.Text("status.spaces")
		if useTabs {
			indentLabel = i18n.Text("status.tabSize")
		}
		app.Status.SetSegment(view.StatusSegment{ID: "indent", Side: "right", Priority: 200, Text: fmt.Sprintf("%s: %d", indentLabel, tabSize)})

		app.SyncLanguageSegment()

		repoDir := app.SyncRepositoryBranch()

		// Trigger git gutter computation when switching to a new file
		if filePath != lastGutterFile || repoDir != lastGutterRepo {
			lastGutterFile = filePath
			lastGutterRepo = repoDir
			app.RequestGitGutterForActiveFile()
		}

		tabKey := app.EditorGroup.ActiveTabEventKey()
		if tabKey != lastTabKey {
			lastTabKey = tabKey
			app.CloseAutocomplete()
			app.DismissSignatureHelp()
			if app.PluginManager != nil && tabKey.Value != "" {
				app.PluginManager.DispatchEvent("tab.change", tabKey.Value)
			}
			app.autoRevealActiveFile()
		}

		if filePath != lastOutlineFile {
			lastOutlineFile = filePath
			lastOutlineLine = line
			app.EnsureLSPOpen(filePath)
			app.ScheduleDiagnosticPull(true)
			app.inlayHints.Schedule(true)
			app.RefreshSymbols()
		} else if line != lastOutlineLine {
			lastOutlineLine = line
			if app.Sidebar.ActivePanel == "outline" {
				app.Symbols.SelectNearest(line)
			}
		}

		if tabKey != lastCursorKey || line != lastCursorLine || col != lastCursorCol {
			lastCursorKey = tabKey
			lastCursorLine = line
			lastCursorCol = col
			if app.PluginManager != nil {
				app.PluginManager.DispatchEvent("cursor.change", tabKey.Value)
			}
		}
	}

	// Last mouse position, so redraw can refresh the pointer after a key or
	// async event opens an overlay or moves a divider. -1 until the first
	// mouse event: no pointer escape is written before the mouse is seen.
	mouseX, mouseY := -1, -1

	redraw := func() {
		// Every event path ends here, including scripted commands.
		app.SyncFileHandlerTabs()
		app.syncActiveTerminal()
		app.SyncEmptyState()
		app.SyncBlame()
		app.SyncReloadSegment()
		app.ackTerminalUpdates()
		cells := renderer.NextFrame(app.Root.Width, app.Root.Height)
		if app.ImageLayer != nil {
			app.ImageLayer.Begin()
		}
		app.beginAnimationFrame()
		app.Root.Render(cells)
		if app.borderTracer != nil {
			app.borderTracer.paintFrame(cells)
		}
		if cx, cy, visible := app.Root.CursorPosition(); visible {
			screen.ShowCursor(cx, cy)
		} else {
			screen.HideCursor()
		}
		renderer.Render(screen)
		if app.commitImageLayer(screen) {
			screen.Show()
		}
		// Must run after Render/CursorPosition, else content and cursor read different Term states mid-frame.
		resizeTerminals(app)
		app.endAnimationFrame()
		if app.Screen != nil && mouseX >= 0 && app.Screen.PointerShapesEnabled() {
			app.Screen.SetPointerShape(app.Root.PointerShapeAt(mouseX, mouseY))
		}
	}

	app.enableAnimationFrames()

	// Populate the status bar and register file watches for any files opened at
	// launch, before the first user interaction.
	syncStatus()
	redraw()

	// Cursor positions from `path:line[:col]` arguments are applied here rather
	// than at build time: GoToLineCol centres the target against the viewport
	// height, which is only real once the first render has laid the widgets out.
	if len(app.PendingFileTargets) > 0 {
		app.ApplyFileTargets(app.PendingFileTargets)
		app.PendingFileTargets = nil
		syncStatus()
		redraw()
	}

	app.ShowPendingPluginApprovals()

	handleKey := func(tev *tcell.EventKey) {
		app.completion.flushAccepted()
		if app.hover.button != nil || app.hover.mergeHint.W != 0 {
			app.DismissHover()
		}
		app.stopHoverTask()
		switch tev.Key() {
		case tcell.KeyUp, tcell.KeyDown, tcell.KeyLeft, tcell.KeyRight,
			tcell.KeyHome, tcell.KeyEnd, tcell.KeyPgUp, tcell.KeyPgDn:
			// Also cancels a reply still on its way, which could otherwise
			// show after navigating past the end of the call.
			app.DismissSignatureHelp()
		}
		slog.Debug("key", "key", tev.Key(), "rune", string(term.KeyRune(tev)), "mod", tev.Modifiers())
		app.Root.HandleEvent(tev)
		app.FlushEditorOnChange()
		app.RefreshAutocomplete()
		syncStatus()
	}

	handleMouse := func(tev *tcell.EventMouse) {
		mx, my := tev.Position()
		mouseX, mouseY = mx, my
		btn := tev.Buttons()
		if btn != 0 {
			app.completion.flushAccepted()
			app.stopHoverTask()
			app.DismissSignatureHelp()
		}
		slog.Debug("mouse", "x", mx, "y", my, "btn", btn)
		app.EditorGroup.SignatureHelp = nil
		app.TrackMouseHover(tev)
		app.Root.HandleEvent(tev)
		app.FlushEditorOnChange()
		syncStatus()
	}

	if onStartupComplete != nil {
		onStartupComplete()
	}

	var pending tcell.Event
	for *running {
		ev := pending
		pending = nil
		if ev == nil {
			ev = screen.PollEvent()
		}
		switch tev := ev.(type) {
		case *tcell.EventPaste:
			if tev.Start() {
				app.completion.flushAccepted()
				var pasteKeys []*tcell.EventKey
				for {
					pev := screen.PollEvent()
					if pev == nil || !*running {
						break
					}
					if interrupt, ok := pev.(*tcell.EventInterrupt); ok {
						switch interrupt.Data().(type) {
						case eventLoopShutdown:
							*running = false
							return
						case *animFrame:
							// Else the frame timer counts as pending forever and no
							// animation gets another frame.
							app.handleAnimFrame()
						}
						if tick, ok := interrupt.Data().(*borderTracerTick); ok && tick.tracer == app.borderTracer {
							tick.tracer.schedule(screen)
						}
					}
					if pe, ok := pev.(*tcell.EventPaste); ok && !pe.Start() {
						break
					}
					if ke, ok := pev.(*tcell.EventKey); ok {
						pasteKeys = append(pasteKeys, ke)
					}
				}
				text := term.CollectPasteText(pasteKeys)
				if text != "" {
					app.PasteText(text)
					app.FlushEditorOnChange()
					syncStatus()
				}
				// Even an empty paste redraws: a frame it swallowed must be replaced.
				redraw()
			}

		case *tcell.EventKey:
			handleKey(tev)
			redraw()

		case *tcell.EventMouse:
			handleMouse(tev)
			if isWheelOnly(tev) {
				pending = drainWheelEvents(screen.TryPollEvent, handleMouse)
			}
			redraw()
		case *tcell.EventFocus:
			app.Root.HandleEvent(tev)
			redraw()

		case *tcell.EventResize:
			w, h := screen.Size()
			app.Root.SetSize(w, h)
			resizeTerminals(app)
			renderer.Clear()
			app.invalidateImageLayer()
			app.RefreshImageCellSize()
			redraw()

		case *tcell.EventInterrupt:
			var execRequest *execRequestLifecycle
			var execErr error
			skipRedraw := false
			switch v := tev.Data().(type) {
			case eventLoopShutdown:
				*running = false
				return
			case *animFrame:
				app.handleAnimFrame()
			case *taskDelivery:
				line, col := cursorPosition()
				v.run()
				if l, c := cursorPosition(); l != line || c != col {
					syncStatus()
				}
			case *borderTracerTick:
				if v.tracer == app.borderTracer {
					v.tracer.tick(renderer, screen)
					v.tracer.schedule(screen)
				}
				skipRedraw = true
			case *highlightStep:
				// Short steps keep input responsive while a large file catches up;
				// the frame is redrawn once the deferred lines are ready.
				if highlight.Step(highlightStepBudget) {
					_ = screen.PostEvent(tcell.NewEventInterrupt(v))
					skipRedraw = true
				}
			case string:
				if v != "" {
					closeTerminal(v)
				}
			case *ui.TabDragAutoScrollTick:
				target := v.Target
				if target == nil {
					target = app.EditorGroup.TabBar
				}
				target.HandleDragAutoScrollTick(v.Generation)
			case *ui.EditorDragAutoScrollTick:
				target := v.Target
				if target == nil {
					target = app.EditorGroup.Editor
				}
				target.HandleDragAutoScrollTick(v.Generation)
			case *execInputRequest:
				if v.Lifecycle.claim() {
					switch event := v.Event.(type) {
					case *tcell.EventKey:
						handleKey(event)
					case *tcell.EventMouse:
						handleMouse(event)
					default:
						execErr = failedExec(i18n.Text("status.unsupportedInputEventT"), v.Event)
					}
					execRequest = v.Lifecycle
				}
			case *pluginInput:
				if v.Lifecycle != nil && !v.Lifecycle.claim() {
					break
				}
				execRequest = v.Lifecycle
				for _, ev := range v.Events {
					if !app.acceptsPluginInput() || (v.Allowed != nil && !v.Allowed()) {
						execErr = failedExec("plugin input unavailable while permissions are pending or plugin is unloaded")
						break
					}
					switch event := ev.(type) {
					case *tcell.EventKey:
						handleKey(event)
					case *tcell.EventMouse:
						handleMouse(event)
					}
				}
			case *execMainRequest:
				if v.Lifecycle.claim() {
					execErr = v.Run()
					syncStatus()
					execRequest = v.Lifecycle
				}
			case *LocationResult:
				if len(v.Locations) > 0 {
					loc := v.Locations[0]
					path := URIToPath(loc.URI)
					// A queued plugin can switch tabs while acceptance finishes.
					buf := app.editorBufferForPath(path)
					var version uint64
					if buf != nil {
						version = buf.Version()
					}
					app.completion.flushAccepted()
					if buf != nil && buf == app.editorBufferForPath(path) && buf.Version() != version {
						// Follow edits above the destination. An edit to the destination
						// itself invalidates the server's UTF-16 column.
						pos := &loc.Range.Start
						if !buf.ChangesSince(version, func(c buffer.Change) {
							if pos.Line >= c.Start+c.Removed {
								pos.Line += c.Added - c.Removed
							} else if pos.Line >= c.Start {
								pos.Line = -1
							}
						}) || pos.Line < 0 {
							break
						}
					}
					if err := app.EditorGroup.OpenFile(path); err != nil {
						app.StatusWarn(err.Error())
						break
					}
					pos := lsp.PositionToRunes(app.lspLines(path), loc.Range.Start)
					app.EditorGroup.GoToLineCol(pos.Line+1, pos.Character+1)
					app.Root.SetFocus(app.EditorGroup)
					syncStatus()
				}
			case *RenameResult:
				app.ApplyWorkspaceEdit(v.Edit)
			case *CodeActionResult:
				app.applyCodeActionEdit(v.Path, v.Edit)
			case *CodeActionsResult:
				app.HandleCodeActionsResult(v)
			case *CodeActionCommandResult:
				if v.Err != nil {
					app.StatusWarn(v.Err.Error())
				} else if v.Notify {
					app.StatusNotify(i18n.Text("status.codeActionCompleted"))
				}
			case *LSPApplyEditRequest:
				if !v.Lifecycle.claim() {
					break
				}
				batches, ok := app.workspaceTextEdits(&v.Edit)
				applied := false
				if ok && len(batches) > 0 {
					_, applied = app.applyWorkspaceEditBatches(batches, false)
				}
				result := lsp.ApplyWorkspaceEditResult{Applied: applied}
				if !applied {
					result.FailureReason = i18n.Text("status.workspaceEditNotApplied")
				}
				v.Result <- result
			case *ReferencesResult:
				if len(v.Locations) > 0 {
					app.ShowReferences(v.Locations)
				} else {
					app.StatusNotify(i18n.Text("status.noReferencesFound"))
				}
			case *FormattingResult:
				app.applyFormattingResult(v)
			case *DiagnosticsResult:
				app.applyLSPDiagnostics(v)
			case *LSPRootStopped:
				app.handleLSPRootStopped(v)
			case *LSPDiagnosticRefresh:
				app.handleDiagnosticRefresh(v.Server)
			case *LSPInlayHintRefresh:
				app.inlayHints.Refresh(v.Server)
			case *LSPServerStopped:
				app.handleLSPServerStopped(v)
			case *LSPServerRestarted:
				app.handleLSPServerRestarted(v)
			case *OutputLineResult:
				app.LogOutput(v.Level, v.Source, v.Message)
			case *LSPStateChanged:
				app.SyncLanguageSegment()
			case *RepoOpResult:
				app.HandleRepoOpResult(v)
			case *RepositoryStatusResult:
				app.Repository.HandleStatus(v)
				syncStatus()
			case *RepositoryIdentityResult:
				app.Repository.HandleIdentity(v)
				syncStatus()
			case *CurrentChangesResult:
				app.Repository.HandleCurrentChanges(v)
			case *RepositoryInvalidationRequest:
				app.handleRepositoryInvalidation(v)
			case *DebugWriteRequest:
				app.HandleDebugWriteRequest(v)
			case *repositoryDebounceTick:
				app.Repository.HandleDebounce(v)
			case *repositoryIdentityDebounceTick:
				app.Repository.HandleIdentityDebounce(v)
			case *repositoryPollTick:
				app.Repository.HandlePoll(v)
			case *CommitLogResult:
				app.Changes.ApplyCommitLog(v)
			case *CommitFilesResult:
				app.Changes.ApplyCommitFiles(v)
			case *CommitDetailResult:
				app.ApplyCommitDetail(v)
			case *CommitDetailContextResult:
				app.ApplyCommitDetailContext(v)
			case *FileChangedResult:
				app.HandleFileChanged(v.Path)
			case *ExplorerDirChangedResult:
				app.HandleExplorerDirChanged(v.Dir)
			case *ui.SearchBatch:
				app.Search.ApplyBatch(v)
			case *DiffContentResult:
				app.applyDiffContent(v)
			case *plugin.PluginAsyncResult:
				if v.Callback != nil {
					// A timer can read a line and write it back. Run both against
					// the accepted text, without interrupting resolve for a read.
					if app.completion.fallback != nil {
						app.completion.callbacks = append(app.completion.callbacks, v.Callback)
						continue
					}
					v.Callback()
				}
			case *pluginInstallResult:
				app.handlePluginInstallResult(v)
			case *PluginUpdateResult:
				app.HandlePluginUpdateResult(v)
			case *RemoteRegistryResult:
				app.HandleRemoteRegistryResult(v)
			case *PrFetchResult:
				if v.Err != nil {
					app.StatusError(i18n.Format("status.prFetchFailed", i18n.Args{"error": v.Err.Error()}))
				} else {
					var files []git.FileStatus
					for _, f := range v.Info.Files {
						files = append(files, git.FileStatus{
							Status: f.Status,
							Path:   f.Path,
						})
					}
					groupName := i18n.Format("status.pr", i18n.Args{"number": v.Info.Number, "infoTitle": v.Info.Title})
					app.Changes.AddPRGroup(groupName, v.URL, v.Info.Owner, v.Info.Repo, v.Info.BaseSHA, v.Info.HeadSHA, v.Info.Body, files, v.Diffs)
					app.Sidebar.SetActivePanel("changes")
					if !app.Sidebar.Visible {
						app.ShowSidebar()
					}
					app.Root.SetFocus(app.Changes.Adapter)
					app.Sidebar.SetPanelDirty("changes", app.Changes.TotalChanges() > 0)
					app.StatusNotify(i18n.Format("status.openedPRFiles", i18n.Args{"number": v.Info.Number, "infoTitle": v.Info.Title, "infoFilesCount": len(v.Info.Files)}))
				}
			}
			if !skipRedraw {
				redraw()
			}
			if execRequest != nil {
				execRequest.complete(execErr)
			}
		}
		if app.completion.fallback == nil && len(app.completion.callbacks) > 0 {
			app.completion.runDeferredPlugins()
			redraw()
		}
	}
}
