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
	path    string
	version int
	epoch   int
	root    string
}

type inlayHintsReply struct {
	hints []lsp.InlayHint
}

// LSPInlayHintRefresh reports that a server asked for its hints to be
// requested again, usually after its configuration changed.
type LSPInlayHintRefresh struct {
	Server string
}

// inlayHintRefreshes owns one task per document for a server's refresh
// request. The active document's task is debounced and replaced on each
// keystroke, so refreshing every document through it would cancel all but the
// last request; these tasks are per document, so each request finishes on its
// own.
type inlayHintRefreshes struct {
	app   *App
	tasks map[string]*asynctask.Task[inlayHintsReply]
}

func newInlayHintRefreshes(a *App) *inlayHintRefreshes {
	return &inlayHintRefreshes{app: a, tasks: map[string]*asynctask.Task[inlayHintsReply]{}}
}

func (r *inlayHintRefreshes) schedule(path, lang string) {
	if r == nil {
		return
	}
	task := r.tasks[path]
	if task == nil {
		task = NewTask[inlayHintsReply](r.app, asynctask.TaskOptions{})
		r.tasks[path] = task
	}
	r.app.scheduleInlayHints(task, path, lang, false)
}

// forget drops a closed document's task, so nothing still in flight for it can
// apply to a reopened document.
func (r *inlayHintRefreshes) forget(path string) {
	if r == nil {
		return
	}
	if task, ok := r.tasks[path]; ok {
		delete(r.tasks, path)
		r.app.releaseTask(task)
	}
}

func (r *inlayHintRefreshes) stopAll() {
	if r == nil {
		return
	}
	for path := range r.tasks {
		r.forget(path)
	}
}

// ScheduleInlayHints asks the active document's server for its hints, after a
// keystroke settles, and replaces the ones on screen once they arrive.
func (a *App) ScheduleInlayHints(immediate bool) {
	if a.inlayHints == nil || a.EditorGroup == nil || a.LspManager == nil ||
		!a.Settings.LSP.IsEnabled() || !a.Settings.LSP.IsInlayHintsEnabled() || a.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := a.editorPathLang()
	a.scheduleInlayHints(a.inlayHints, path, lang, immediate)
}

// handleInlayHintRefresh re-requests hints for every open document served by
// server, not only the active one: a configuration change affects all of them.
func (a *App) handleInlayHintRefresh(server string) {
	if a.inlayRefreshes == nil || a.EditorGroup == nil || a.LspManager == nil ||
		!a.Settings.LSP.IsEnabled() || !a.Settings.LSP.IsInlayHintsEnabled() {
		return
	}
	activePath, _ := a.editorPathLang()
	activeEditor := a.EditorGroup.IsEditorActive() && !a.EditorGroup.IsActiveVirtual()
	for _, d := range a.openEditorFiles() {
		if key, _, ok := a.lspResolve(d.Path, d.Language); !ok || key != server {
			continue
		}
		if activeEditor && d.Path == activePath {
			a.ScheduleInlayHints(true)
			continue
		}
		a.inlayRefreshes.schedule(d.Path, d.Language)
	}
}

func (a *App) scheduleInlayHints(task *asynctask.Task[inlayHintsReply], path, lang string, immediate bool) {
	if task == nil || path == "" {
		return
	}
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok {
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
	key := inlayKey{path: path, version: version, epoch: epoch, root: workDir}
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
	if !open || version != key.version || !a.lspEpochIsCurrent(serverKey, key.epoch) ||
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

// ClearInlayHints removes the hints of a file, e.g. when its tab closes.
func (a *App) ClearInlayHints(path string) {
	a.inlayRefreshes.forget(path)
	for _, group := range a.editorGroups() {
		group.SetDecorations(inlayHintsSource, path, nil)
	}
}

func (a *App) ClearAllInlayHints() {
	for _, group := range a.editorGroups() {
		group.ClearDecorationsSource(inlayHintsSource)
	}
}
