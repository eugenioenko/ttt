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
	a.References.SetItems(items)
	a.BottomPanel.SetActivePanel("references")
	if !a.ContentSplit.ShowBottom {
		a.ShowBottomPanel()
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
	defer a.beginEditorJump()()
	if err := a.EditorGroup.OpenFileWithErrorHandler(path, func(msg string) {
		a.StatusError(lsp.SanitizeLSPText(msg, maxWorkspaceSymbolErrorRunes))
	}); err != nil {
		// Every createNew=false error return already went through the handler.
		return false
	}
	pos := lsp.PositionToRunes(a.lspLines(path), loc.Range.Start)
	a.EditorGroup.GoToLineCol(pos.Line+1, pos.Character+1)
	a.Root.SetFocus(a.EditorGroup)
	return true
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
	path := URIToPath(loc.URI)
	// A queued plugin can switch tabs while acceptance finishes.
	buf := a.editorBufferForPath(path)
	var version uint64
	if buf != nil {
		version = buf.Version()
	}
	a.completion.flushAccepted()
	if buf != a.editorBufferForPath(path) || (buf != nil && !buf.Dirty && buf.DiskChanged(path)) {
		return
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
			return
		}
	}
	defer a.beginEditorJump()()
	if err := a.EditorGroup.OpenFileForNavigation(path); err != nil {
		a.StatusWarn(err.Error())
		return
	}
	pos := lsp.PositionToRunes(a.lspLines(path), loc.Range.Start)
	a.EditorGroup.GoToLineCol(pos.Line+1, pos.Character+1)
	a.Root.SetFocus(a.EditorGroup)
}

type navigationRequest struct {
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
	ctx, cancel := context.WithCancel(context.Background())
	r := &navigationRequest{cancel: cancel, method: method, group: a.EditorGroup, buf: buf, version: buf.Version(), line: line, col: col, targets: targets}
	a.navigation = r
	ms := min(int64(max(0, a.Settings.LSP.ProviderGracePeriod)), math.MaxInt64/int64(time.Millisecond))
	grace := time.Duration(ms) * time.Millisecond
	manager := a.LspManager
	uri := FileURI(path)
	col = a.lspColumn(path, line, col)
	go func() {
		defer cancel()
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
		a.showImplementationList(r, result.Locations)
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

func (a *App) showImplementationList(r *navigationRequest, locs []lsp.Location) {
	type target struct {
		path    string
		loc     lsp.Location
		buf     *buffer.Buffer
		version uint64
	}
	items := make([]widgets.SelectItem, 0, min(len(locs), maxWorkspaceSymbolPickerEntries))
	targets := make([]target, 0, cap(items))
	documents := make(map[string][]string)
	for _, loc := range locs {
		if len(items) == cap(items) {
			break
		}
		path, ok := lsp.FilePathFromURI(loc.URI)
		if !ok {
			continue
		}
		lines, seen := documents[path]
		if !seen {
			lines = a.lspLines(path)
			documents[path] = lines
		}
		name := filepath.Base(path)
		start, end := loc.Range.Start, loc.Range.End
		if start.Line >= 0 && start.Line < len(lines) && end.Line == start.Line {
			line := lines[start.Line]
			from, to := lsp.UTF16ToRune(line, start.Character), lsp.UTF16ToRune(line, end.Character)
			if from < to {
				name = string([]rune(line)[from:to])
			}
		}
		label := fmt.Sprintf("%s — %s:%d", name, a.workspaceSymbolPath(path), start.Line+1)
		items = append(items, widgets.SelectItem{ID: strconv.Itoa(len(targets)), Label: lsp.SanitizeLSPText(label, maxWorkspaceSymbolLabelRunes)})
		dst := target{path: path, loc: loc, buf: a.editorBufferForPath(path)}
		if dst.buf != nil {
			dst.version = dst.buf.Version()
		}
		targets = append(targets, dst)
	}
	if len(items) == 0 {
		a.cancelNavigation()
		return
	}
	sel := widgets.NewSelectWidget(widgets.SelectConfig{
		Items: items, ShowDivider: true, OnDismiss: a.cancelNavigation,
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
