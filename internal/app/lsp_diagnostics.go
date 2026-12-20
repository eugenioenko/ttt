package app

import (
	"context"
	"log/slog"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/ui"
)

func (v *DiagnosticsResult) key() lspDiagKey {
	source := lspDiagnosticsSource(v.Server)
	if v.pull {
		source = lspPullDiagnosticsSource(v.Server)
	}
	return lspDiagKey{v.Server, source, v.Path}
}

func (a *App) diagnosticsCurrent(v *DiagnosticsResult) bool {
	d := a.lspDocs.target(v.Path, v.Server)
	if !a.Settings.LSP.IsEnabled() || a.lspDocs.isRestarting(v.Server) || d.doc != v.doc ||
		a.lspServerExcluded(v.Server, v.Path) ||
		(d.doc != nil && (d.root != v.Root || (v.Version != nil && *v.Version != d.version))) {
		return false
	}
	if v.client == nil {
		return true
	}
	if v.pull {
		return a.LspManager.ReadyClient(v.Server, v.Root) == v.client
	}
	return a.LspManager.IsCurrentClient(v.Server, v.Root, v.client)
}

func (a *App) applyLSPDiagnostics(v *DiagnosticsResult) bool {
	if !a.diagnosticsCurrent(v) {
		return false
	}
	key := v.key()
	var diags []ui.Diagnostic
	if len(v.Diagnostics) > 0 {
		buf := a.editorBufferForPath(v.Path)
		if buf == nil {
			a.workspaceDiags.enqueue(a, key, v)
			return true
		}
		diags = LspToUIDiagnostics(v.Diagnostics, buf.Lines)
	}
	delete(a.workspaceDiags.pending, key)
	a.recordLSPDiagPublisher(key, v.Root, v.client, len(diags) > 0)
	for _, group := range a.editorGroups() {
		group.SetDiagnosticsSource(key.source, v.Path, diags)
	}
	return true
}

func (a *App) applyPendingDiagnosticsOnOpen(d lspDocumentTarget) {
	key := lspDiagKey{d.Server, lspDiagnosticsSource(d.Server), d.path}
	pending := a.workspaceDiags.pending[key]
	if pending == nil || pending.doc != nil {
		return
	}
	// A push-only server may not repeat the report after didOpen. The
	// worker can still be reading the original report, so rebind a copy.
	report := *pending
	report.doc = d.doc
	a.applyLSPDiagnostics(&report)
}

type workspaceDiagnostics struct {
	// Keep in-flight reports here too, so a replacement or clear invalidates
	// the old result even when the server sends no document version.
	pending map[lspDiagKey]*DiagnosticsResult
	task    *asynctask.Task[[]ui.DiagnosticUpdate]
}

func (w *workspaceDiagnostics) enqueue(a *App, key lspDiagKey, v *DiagnosticsResult) {
	if w.pending == nil {
		w.pending = make(map[lspDiagKey]*DiagnosticsResult)
		w.task = NewTask[[]ui.DiagnosticUpdate](a, asynctask.TaskOptions{})
	}
	w.pending[key] = v
	if !w.task.Pending() {
		w.start(a)
	}
}

func (w *workspaceDiagnostics) start(a *App) {
	const batchSize = 128
	batch := make([]*DiagnosticsResult, 0, min(len(w.pending), batchSize))
	for key, v := range w.pending {
		if !a.diagnosticsCurrent(v) {
			delete(w.pending, key)
			continue
		}
		batch = append(batch, v)
		if len(batch) == batchSize {
			break
		}
	}
	if len(batch) == 0 {
		return
	}
	w.task.Schedule(func(ctx context.Context) ([]ui.DiagnosticUpdate, error) {
		updates := make([]ui.DiagnosticUpdate, 0, len(batch))
		for _, v := range batch {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			updates = append(updates, ui.DiagnosticUpdate{
				Source: v.key().source, Path: v.Path,
				Diagnostics: LspToUIDiagnostics(v.Diagnostics, readLSPLines(v.Path)),
			})
		}
		return updates, nil
	}, func(updates []ui.DiagnosticUpdate, err error) {
		if err != nil {
			slog.Debug("lsp workspace diagnostics failed", "err", err)
		}
		current := updates[:0]
		for i, v := range batch {
			key := v.key()
			if w.pending[key] != v {
				continue
			}
			delete(w.pending, key)
			if err != nil || !a.diagnosticsCurrent(v) {
				continue
			}
			update := updates[i]
			if buf := a.editorBufferForPath(v.Path); buf != nil {
				update.Diagnostics = LspToUIDiagnostics(v.Diagnostics, buf.Lines)
			}
			a.recordLSPDiagPublisher(key, v.Root, v.client, true)
			current = append(current, update)
		}
		for _, group := range a.editorGroups() {
			group.SetDiagnosticsBatch(current)
		}
		w.start(a)
	})
}
