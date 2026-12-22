package app

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

func (a *App) RequestRename(path, lang string, line, col int, newName string) {
	source, ok := a.primaryEdit(path, lang, false)
	if !ok {
		return
	}
	col = a.lspColumn(path, line, col)
	open := a.snapshotCodeActionBuffers()
	go func() {
		client := source.editClient(a)
		if client == nil {
			return
		}
		edit, err := client.Rename(FileURI(path), line, col, newName)
		if err != nil {
			slog.Error("lsp rename", "err", err)
			return
		}
		if edit != nil {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&RenameResult{source: source, open: open, Edit: edit}))
		}
	}()
}

func (a *App) ShowReferences(locs []lsp.Location) {
	a.showReferences(locs, false)
}

func (a *App) showReferences(locs []lsp.Location, preserveSelection bool) {
	a.setReferenceItems(locs, preserveSelection)
	a.BottomPanel.SetActivePanel("references")
	if !a.ContentSplit.ShowBottom {
		a.ShowBottomPanel()
	}
}

// setReferenceItems replaces the References panel contents without
// activating the panel, so a late reply can retain its final results
// after the user has hidden the panel.
func (a *App) setReferenceItems(locs []lsp.Location, preserveSelection bool) {
	items := make([]ui.ReferenceItem, 0, len(locs))
	documents := make(map[string][]string)
	for _, loc := range locs {
		path := URIToPath(loc.URI)
		lines, ok := documents[path]
		if !ok {
			lines = a.lspLines(path)
			documents[path] = lines
		}
		var text string
		if line := loc.Range.Start.Line; line >= 0 && line < len(lines) {
			text = lines[line]
		}
		items = append(items, ui.ReferenceItem{
			File: path,
			Line: loc.Range.Start.Line,
			Col:  lsp.UTF16ToRune(text, loc.Range.Start.Character),
			Text: strings.TrimSpace(text),
		})
	}
	if preserveSelection {
		a.References.UpdateItems(items)
	} else {
		a.References.SetItems(items)
	}
}

// The caller passes the path validated by FilePathFromURI. Re-parsing loc.URI
// with URIToPath could select a different destination.
func (a *App) applyLocationResultAt(path string, loc lsp.Location) bool {
	// A closed target deleted since the server answered must not reopen
	// as a new empty document. An already-open buffer (possibly unsaved,
	// with no file on disk) is exempt and still navigates.
	if a.editorBufferForPath(path) == nil {
		if _, err := os.Stat(path); err != nil {
			a.StatusWarn(lsp.SanitizeLSPText(err.Error(), maxWorkspaceSymbolErrorRunes))
			return false
		}
	}
	navigated, openErr := a.openLocationAt(path, loc, func(p string) error {
		if a.editorBufferForPath(p) != nil {
			// An unchanged open buffer switches without reloading it
			// from disk; openLocationAt already rejected a clean
			// buffer with a pending disk change.
			return a.EditorGroup.OpenFileForNavigation(p)
		}
		return a.EditorGroup.OpenFileWithErrorHandler(p, func(msg string) {
			a.StatusError(lsp.SanitizeLSPText(msg, maxWorkspaceSymbolErrorRunes))
		})
	})
	// Every createNew=false error return already went through the handler.
	// A bare false with no error means the destination went stale after
	// the picker closed; say so instead of failing silently.
	if !navigated && openErr == nil {
		a.StatusWarn(i18n.Format("status.destinationChangedSinceSearch", i18n.Args{"filename": filepath.Base(path)}))
	}
	return navigated
}

// openLocationAt opens path with open and moves to loc. It applies
// the stale-destination protections shared by every location opener: a
// clean buffer with a pending disk change rejects the jump, and edits
// since the snapshot adjust the target line (an edit at the destination
// line itself invalidates it). The opener error is returned separately
// so callers can report it their own way; a bare false with a nil error
// means the destination went stale.
func (a *App) openLocationAt(path string, loc lsp.Location, open func(path string) error) (bool, error) {
	// A queued plugin can switch tabs while acceptance finishes.
	buf := a.editorBufferForPath(path)
	var version uint64
	if buf != nil {
		version = buf.Version()
	}
	a.completion.flushAccepted()
	if buf != a.editorBufferForPath(path) || (buf != nil && !buf.Dirty && buf.DiskChanged(path)) {
		return false, nil
	}
	if buf != nil && buf.Version() != version {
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
			return false, nil
		}
	}
	defer a.beginEditorJump()()
	if err := open(path); err != nil {
		return false, err
	}
	pos := lsp.PositionToRunes(a.lspLines(path), loc.Range.Start)
	a.EditorGroup.GoToLineCol(pos.Line+1, pos.Character+1)
	a.Root.SetFocus(a.EditorGroup)
	return true, nil
}

func (a *App) RequestDefinition(path, lang string, line, col int) {
	a.requestLocation("textDocument/definition", path, lang, line, col)
}

func (a *App) RequestImplementation(path, lang string, line, col int) {
	a.requestLocation("textDocument/implementation", path, lang, line, col)
}

func (a *App) RequestTypeDefinition(path, lang string, line, col int) {
	a.requestLocation("textDocument/typeDefinition", path, lang, line, col)
}

func (a *App) jumpToLocation(loc lsp.Location) {
	if _, err := a.openLocationAt(URIToPath(loc.URI), loc, a.EditorGroup.OpenFileForNavigation); err != nil {
		a.StatusWarn(err.Error())
	}
}

type navigationRequest struct {
	ctx       context.Context
	cancel    context.CancelFunc
	method    string
	group     *ui.EditorGroupWidget
	buf       *buffer.Buffer
	version   uint64
	line, col int
	targets   []lspDocumentTarget
	menu      ui.Widget
}

func (r *navigationRequest) current(a *App) bool {
	line, col := a.EditorGroup.ActiveCursor()
	if a.navigation != r || a.EditorGroup != r.group || a.editorBuffer() != r.buf || r.buf.Version() != r.version ||
		line != r.line || col != r.col || !a.Settings.LSP.IsEnabled() || !a.EditorGroup.IsEditorActive() ||
		a.EditorGroup.ActiveFilePath() != r.targets[0].path {
		return false
	}
	return a.lspDocs.targetsCurrent(r.targets)
}

func (a *App) cancelNavigation() {
	if a.navigation != nil {
		a.navigation.cancel()
		if menu := a.navigation.menu; menu != nil {
			prev := a.Root.RemoveOverlay(menu)
			if a.Root.Focused == menu {
				a.Root.SetFocus(prev)
			}
		}
		a.navigation = nil
	}
}

func (a *App) requestLocation(method, path, lang string, line, col int) {
	a.cancelNavigation()
	targets := a.lspDocumentTargets(path, lang)
	if len(targets) == 0 {
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	buf := a.editorBuffer()
	if buf == nil || path == "" || a.Root.HasModalOverlay() {
		return
	}
	// The navigation context outlives this request goroutine: cancelNavigation
	// cancels it on resolve/supersede/cursor-move. The implementation label
	// worker shares it after the result is posted, so cancelling here would
	// silently drop the picker.
	ctx, cancel := context.WithCancel(context.Background())
	r := &navigationRequest{ctx: ctx, cancel: cancel, method: method, group: a.EditorGroup, buf: buf, version: buf.Version(), line: line, col: col, targets: targets}
	a.navigation = r
	ms := min(int64(max(0, a.Settings.LSP.ProviderGracePeriod)), math.MaxInt64/int64(time.Millisecond))
	grace := time.Duration(ms) * time.Millisecond
	manager := a.LspManager
	uri := FileURI(path)
	col = a.lspColumn(path, line, col)
	go func() {
		query, stop := context.WithCancel(ctx)
		replies := make(chan locationReply, len(targets))
		for i, target := range targets {
			go func() {
				client, err := a.lspDocumentClient(query, manager, target)
				var locations []lsp.Location
				if err == nil && client != nil {
					locations, err = client.Locations(query, method, uri, line, col)
				}
				if err != nil && query.Err() == nil {
					slog.Error("lsp "+method, "server", target.Server, "err", err)
				}
				replies <- locationReply{i, locations}
			}()
		}
		result := &LocationResult{request: r, Locations: collectLocations(query, replies, len(targets), grace)}
		stop()
		if len(result.Locations) > 1 && method != "textDocument/implementation" {
			result.columns = locationColumns(ctx, result.Locations)
		}
		if ctx.Err() == nil {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(result))
		}
	}()
}

func (a *App) handleLocations(result *LocationResult) {
	r := result.request
	if r == nil || a.navigation != r {
		return
	}
	if len(result.Locations) == 0 || a.Root.HasModalOverlay() || !r.current(a) {
		a.cancelNavigation()
		return
	}
	if len(result.Locations) == 1 {
		a.cancelNavigation()
		a.jumpToLocation(result.Locations[0])
		return
	}
	a.CloseAutocomplete()
	a.DismissSignatureHelp()
	if r.method == "textDocument/implementation" {
		a.prepareImplementationList(r, result.Locations)
		return
	}
	x, y, _ := a.EditorGroup.CursorPosition()
	type destination struct {
		buf     *buffer.Buffer
		version uint64
	}
	destinations := make([]destination, len(result.Locations))
	labels := make([]string, len(result.Locations))
	for i, loc := range result.Locations {
		path := URIToPath(loc.URI)
		name := a.relativePath(path)
		if len(a.Workspace.Folders) > 1 {
			name = path
			if rel, err := filepath.Rel(filepath.Dir(a.Workspace.Primary()), path); err == nil {
				name = rel
			}
		}
		pos := loc.Range.Start
		if buf := a.editorBufferForPath(path); buf != nil {
			destinations[i] = destination{buf, buf.Version()}
			pos = lsp.PositionToRunes(buf.Lines, pos)
		} else if col, ok := result.columns[i]; ok {
			pos.Character = col
		} else if pos.Character != 0 {
			labels[i] = fmt.Sprintf("%s:%d", name, pos.Line+1)
			continue
		}
		labels[i] = fmt.Sprintf("%s:%d:%d", name, pos.Line+1, pos.Character+1)
	}
	menu := ui.NewLocationMenu(labels, x, y, a.Borders)
	r.menu = menu
	menu.OnDismiss = a.cancelNavigation
	menu.OnSelect = func(index int) {
		loc, d := result.Locations[index], destinations[index]
		buf := a.editorBufferForPath(URIToPath(loc.URI))
		ok := r.current(a) && buf == d.buf && (buf == nil || buf.Version() == d.version)
		a.cancelNavigation()
		if ok {
			a.jumpToLocation(loc)
		}
	}
	a.Root.PushOverlay(ui.Overlay{Widget: menu, Modal: true})
	a.Root.SetFocus(menu)
}

type implementationTarget struct {
	path    string
	loc     lsp.Location
	buf     *buffer.Buffer
	version uint64
}

type implementationListResult struct {
	request *navigationRequest
	items   []widgets.SelectItem
	targets []implementationTarget
}

// prepareImplementationList captures destination state on the event loop,
// then reads the label lines of closed files in a cancellable worker so a
// slow or large file cannot stall input while the picker is prepared. The
// prepared list is posted back as an interrupt and revalidated there.
func (a *App) prepareImplementationList(r *navigationRequest, locs []lsp.Location) {
	type entry struct {
		target      implementationTarget
		displayPath string
		lineText    string
		haveLine    bool
	}
	entries := make([]entry, 0, min(len(locs), maxWorkspaceSymbolPickerEntries))
	wanted := make(map[string]map[int]bool)
	for _, loc := range locs {
		if len(entries) == maxWorkspaceSymbolPickerEntries {
			break
		}
		path, ok := lsp.FilePathFromURI(loc.URI)
		if !ok {
			continue
		}
		e := entry{
			target:      implementationTarget{path: path, loc: loc, buf: a.editorBufferForPath(path)},
			displayPath: a.workspaceSymbolPath(path),
		}
		if e.target.buf != nil {
			e.target.version = e.target.buf.Version()
			if loc.Range.Start.Line >= 0 && loc.Range.Start.Line < len(e.target.buf.Lines) && loc.Range.End.Line == loc.Range.Start.Line {
				e.lineText = e.target.buf.Lines[loc.Range.Start.Line]
				e.haveLine = true
			}
		} else if loc.Range.Start.Line >= 0 && loc.Range.End.Line == loc.Range.Start.Line {
			if wanted[path] == nil {
				wanted[path] = make(map[int]bool)
			}
			wanted[path][loc.Range.Start.Line] = true
		}
		entries = append(entries, e)
	}
	ctx := r.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		linesByPath := make(map[string]map[int]string, len(wanted))
		for path, lines := range wanted {
			if ctx.Err() != nil {
				return
			}
			linesByPath[path] = readNeededLines(ctx, path, lines)
		}
		items := make([]widgets.SelectItem, 0, len(entries))
		targets := make([]implementationTarget, 0, len(entries))
		for _, e := range entries {
			if ctx.Err() != nil {
				return
			}
			name := filepath.Base(e.target.path)
			start, end := e.target.loc.Range.Start, e.target.loc.Range.End
			lineText, haveLine := e.lineText, e.haveLine
			if !haveLine && e.target.buf == nil {
				if lines, ok := linesByPath[e.target.path]; ok {
					lineText, haveLine = lines[start.Line]
				}
			}
			if haveLine && start.Line >= 0 && end.Line == start.Line {
				from, to := lsp.UTF16ToRune(lineText, start.Character), lsp.UTF16ToRune(lineText, end.Character)
				if from < to {
					name = string([]rune(lineText)[from:to])
				}
			}
			label := fmt.Sprintf("%s — %s:%d", name, e.displayPath, start.Line+1)
			items = append(items, widgets.SelectItem{ID: strconv.Itoa(len(targets)), Label: lsp.SanitizeLSPText(label, maxWorkspaceSymbolLabelRunes)})
			targets = append(targets, e.target)
		}
		if ctx.Err() == nil && a.Screen != nil {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&implementationListResult{request: r, items: items, targets: targets}))
		}
	}()
}

func (a *App) showImplementationList(result *implementationListResult) {
	r := result.request
	if r == nil || a.navigation != r {
		return
	}
	if len(result.items) == 0 || a.Root.HasModalOverlay() || !r.current(a) {
		a.cancelNavigation()
		return
	}
	targets := result.targets
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items: result.items, ShowDivider: true, OnDismiss: a.cancelNavigation,
		OnSelect: func(id string) {
			idx, err := strconv.Atoi(id)
			if err != nil || idx < 0 || idx >= len(targets) {
				a.cancelNavigation()
				return
			}
			dst := targets[idx]
			buf := a.editorBufferForPath(dst.path)
			current := r.current(a) && buf == dst.buf && (buf == nil || buf.Version() == dst.version)
			a.cancelNavigation()
			if current {
				a.applyLocationResultAt(dst.path, dst.loc)
			}
		},
	})
	dialog := widgets.NewDialogWidget(90)
	dialog.Title = i18n.Text("command.goToImplementation")
	dialog.Borders = *a.Borders
	dialog.SetContent(sel)
	dialog.OnDismiss = a.cancelNavigation
	dialog.Build()
	r.menu = ui.NewWidgetAdapter(dialog)
	a.ShowDialog(r.menu)
}
