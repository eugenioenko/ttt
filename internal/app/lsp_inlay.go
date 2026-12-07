package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
)

const inlayHintsDelay = 350 * time.Millisecond

// inlayHintsSource keeps hints apart from plugin decorations on the same
// lines, so either can be cleared without touching the other.
const inlayHintsSource = "lsp:inlayHints"

// inlayKey identifies the document state a hint request answers for; see
// pullKey for why the version alone is not enough.
type inlayKey struct {
	path       string
	version    int
	epoch      int
	root       string
	languageID string
}

type inlayHintsReply struct {
	hints []lsp.InlayHint
}

// LSPInlayHintRefresh reports that a server asked for its hints to be
// requested again, usually after its configuration changed.
type LSPInlayHintRefresh struct {
	Server string
}

// inlayHintOwner owns every inlay-hint task: the debounced task for the active
// document and one task per document for server refresh requests. Task
// construction, cancellation, and timer shutdown stay here so disabling hints
// or closing a document can stop exactly the work that belongs to them.
type inlayHintOwner struct {
	app       *App
	active    *asynctask.Task[inlayHintsReply]
	refreshes map[string]*asynctask.Task[inlayHintsReply]
}

func newInlayHintOwner(a *App) *inlayHintOwner {
	return &inlayHintOwner{
		app:       a,
		active:    NewTask[inlayHintsReply](a, asynctask.TaskOptions{Delay: inlayHintsDelay}),
		refreshes: map[string]*asynctask.Task[inlayHintsReply]{},
	}
}

// Schedule asks the active document's server for its hints, after a keystroke
// settles, and replaces the ones on screen once they arrive.
func (h *inlayHintOwner) Schedule(immediate bool) {
	if h == nil || h.app.EditorGroup == nil || h.app.LspManager == nil ||
		!h.app.Settings.LSP.IsEnabled() || h.app.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := h.app.editorPathLang()
	h.app.scheduleInlayHints(h.active, path, lang, immediate)
}

// Refresh re-requests hints for every open document served by server, not only
// the active one: a configuration change affects all of them.
func (h *inlayHintOwner) Refresh(server string) {
	if h == nil || h.app.EditorGroup == nil || h.app.LspManager == nil ||
		!h.app.Settings.LSP.IsEnabled() {
		return
	}
	activePath, _ := h.app.editorPathLang()
	activeEditor := h.app.EditorGroup.IsEditorActive() && !h.app.EditorGroup.IsActiveVirtual()
	for _, d := range h.app.openEditorFiles() {
		if key, _, ok := h.app.lspResolve(d.Path, d.Language); !ok || key != server {
			continue
		}
		if activeEditor && d.Path == activePath {
			h.Schedule(true)
			continue
		}
		h.scheduleRefresh(d.Path, d.Language)
	}
}

// The active task is debounced and replaced on each keystroke, so refreshing
// every document through it would cancel all but the last request; these tasks
// are per document, so each request finishes on its own.
func (h *inlayHintOwner) scheduleRefresh(path, lang string) {
	task := h.refreshes[path]
	if task == nil {
		task = NewTask[inlayHintsReply](h.app, asynctask.TaskOptions{})
		h.refreshes[path] = task
	}
	h.app.scheduleInlayHints(task, path, lang, false)
}

// Clear drops a document's hints and its in-flight task, so nothing still in
// flight for it can apply to a reopened document.
func (h *inlayHintOwner) Clear(path string) {
	if h == nil {
		return
	}
	if task, ok := h.refreshes[path]; ok {
		delete(h.refreshes, path)
		h.app.releaseTask(task)
	}
	for _, group := range h.app.editorGroups() {
		group.SetDecorations(inlayHintsSource, path, nil)
	}
}

// ClearAll removes hints from every document without stopping the tasks.
func (h *inlayHintOwner) ClearAll() {
	if h == nil {
		return
	}
	for _, group := range h.app.editorGroups() {
		group.ClearDecorationsSource(inlayHintsSource)
	}
}

// Shutdown stops the active and per-document tasks, cancelling their work and
// timers, so nothing in flight can apply after hints are disabled.
func (h *inlayHintOwner) Shutdown() {
	if h == nil {
		return
	}
	h.active.Stop()
	for path, task := range h.refreshes {
		delete(h.refreshes, path)
		h.app.releaseTask(task)
	}
}

func (a *App) activeInlayHintsEnabled() bool {
	if a.Settings.LSP.InlayHints != nil {
		return *a.Settings.LSP.InlayHints
	}
	if a.EditorGroup == nil || a.EditorGroup.IsActiveVirtual() {
		return false
	}
	path, lang := a.editorPathLang()
	server, languageID, ok := a.lspResolve(path, lang)
	return ok && a.Settings.LSP.IsInlayHintsEnabled(server, languageID)
}

func (a *App) scheduleInlayHints(task *asynctask.Task[inlayHintsReply], path, lang string, immediate bool) {
	if task == nil || path == "" {
		return
	}
	serverKey, languageID, ok := a.lspResolve(path, lang)
	if !ok || !a.Settings.LSP.IsInlayHintsEnabled(serverKey, languageID) {
		return
	}
	a.DocVersionsMu.Lock()
	version, opened := a.DocVersions[path]
	sent := a.lspSent[path]
	epoch := a.lspEpochs[serverKey]
	a.DocVersionsMu.Unlock()
	if !opened {
		return
	}
	workDir := a.lspWorkDirFor(path, lang)
	docRange := a.documentRange(path)
	key := inlayKey{path: path, version: version, epoch: epoch, root: workDir, languageID: languageID}
	task.Schedule(func(ctx context.Context) (inlayHintsReply, error) {
		// The server must have this version before it is asked about it.
		if sent != nil {
			select {
			case <-sent:
			case <-ctx.Done():
				return inlayHintsReply{}, ctx.Err()
			}
		}
		client, err := a.LspManager.ClientForLanguage(serverKey, workDir)
		if err != nil {
			return inlayHintsReply{}, err
		}
		hints, err := client.InlayHints(ctx, FileURI(path), docRange)
		if ctx.Err() != nil {
			return inlayHintsReply{}, ctx.Err()
		}
		return inlayHintsReply{hints: hints}, err
	}, func(reply inlayHintsReply, err error) {
		a.applyInlayHints(key, serverKey, reply, err)
	})
	if immediate {
		task.Flush()
	}
}

// documentRange covers the whole document from the buffer being edited: the
// editor does not re-request hints while scrolling, so a range limited to the
// viewport would leave the rest of the file bare.
func (a *App) documentRange(path string) lsp.Range {
	lines := a.lspLines(path)
	if len(lines) == 0 {
		return lsp.Range{}
	}
	last := len(lines) - 1
	return lsp.Range{
		Start: lsp.Position{},
		End:   lsp.Position{Line: last, Character: lsp.RuneToUTF16(lines[last], len([]rune(lines[last])))},
	}
}

func (a *App) applyInlayHints(key inlayKey, serverKey string, reply inlayHintsReply, err error) {
	if err != nil {
		slog.Debug("lsp inlay hints failed", "path", key.path, "err", err)
		return
	}
	a.DocVersionsMu.Lock()
	version, open := a.DocVersions[key.path]
	a.DocVersionsMu.Unlock()
	if !a.Settings.LSP.IsEnabled() || !a.Settings.LSP.IsInlayHintsEnabled(serverKey, key.languageID) ||
		!open || version != key.version || !a.lspEpochIsCurrent(serverKey, key.epoch) ||
		!a.lspDiagnosticsStillCurrent(key.path, key.root) {
		return
	}
	decos := inlayHintDecorations(reply.hints, a.lspLines(key.path))
	for _, group := range a.editorGroups() {
		group.SetDecorations(inlayHintsSource, key.path, decos)
	}
	// A preview in front of the caret adds columns without moving it, so the
	// caret can end up past the edge of a viewport that has not scrolled.
	if a.EditorGroup != nil && a.EditorGroup.ActiveFilePath() == key.path {
		a.EditorGroup.RevealCursorIfNeeded()
	}
}

// inlayHintDecorations turns a server's hints into inline previews. A hint
// whose label cannot be drawn on one line, or that would need its text edits
// applied, is dropped rather than drawn where it does not belong. Hints that
// share an anchor become one preview, in response order: the decoration API
// replaces a second ghost text at the same column, which would drop all but
// the last hint.
func inlayHintDecorations(hints []lsp.InlayHint, lines []string) []ui.Decoration {
	var decos []ui.Decoration
	at := map[[2]int]int{}
	for _, hint := range hints {
		text := hint.Label.Value
		if text == "" || len(hint.TextEdits) > 0 ||
			hint.Position.Line < 0 || hint.Position.Line >= len(lines) ||
			strings.ContainsFunc(text, isControlRune) {
			continue
		}
		if hint.PaddingLeft {
			text = " " + text
		}
		if hint.PaddingRight {
			text += " "
		}
		line := hint.Position.Line
		col := lsp.UTF16ToRune(lines[line], hint.Position.Character)
		anchor := [2]int{line, col}
		if i, ok := at[anchor]; ok {
			decos[i].GhostText += text
			continue
		}
		at[anchor] = len(decos)
		decos = append(decos, ui.Decoration{
			StartLine:  line,
			EndLine:    line,
			StartCol:   col,
			GhostAtCol: true,
			GhostText:  text,
		})
	}
	return decos
}

func isControlRune(r rune) bool {
	return r < 0x20 || r == 0x7f
}
