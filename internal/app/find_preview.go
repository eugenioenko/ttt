package app

import (
	"context"
	"slices"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

const findCancelDelay = 350 * time.Millisecond

type findPreviewState struct {
	scan      *asynctask.Task[ui.FindResults]
	indicator *asynctask.Task[struct{}]
	current   *findRequest
}

type findRequest struct {
	group        *ui.EditorGroupWidget
	pane         *ui.EditorPaneWidget
	buf          *buffer.Buffer
	version      uint64
	query        string
	visibleQuery string
	opts         ui.SearchOptions
	apply        func(ui.FindResults, bool)
	result       ui.FindResults
}

func (a *App) stopFindPreview() {
	f := &a.findPreview
	f.current = nil
	if f.scan != nil {
		f.scan.Stop()
	}
	if f.indicator != nil {
		f.indicator.Stop()
	}
}

func (a *App) cancelFindPreview() {
	a.clearFindRefresh()
	if req := a.findPreview.current; req != nil {
		req.group.CancelFindPreview()
	}
	a.stopFindPreview()
}

func (a *App) wireFindPreview(bar *ui.FindBarSearch) {
	group := a.EditorGroup
	group.OnRescanFind = func(query string, opts ui.SearchOptions, apply func(ui.FindResults, bool)) {
		if group != a.EditorGroup {
			return
		}
		if visible := a.findBar(); visible != nil && visible.Query() == query {
			visible.Refresh()
			return
		}
		a.startFindPreview(query, opts, nil, apply)
	}
	var lastPreview editorLocation
	var previewRevision uint64
	bar.OnNavigate = func(match ui.FindMatch) {
		lastPreview = editorLocation{}
		group.NavigateSearchMatch(match, bar.Current)
	}
	bar.OnPreview = func(match ui.FindMatch) {
		from := a.navigationView().location()
		group.PreviewSearchMatch(match, bar.Current)
		to := a.navigationView().location()
		if from != to {
			if !a.navigating && (from != lastPreview || previewRevision != a.history.revision) {
				a.history.record(from, to)
			}
			lastPreview = to
			previewRevision = a.history.revision
		}
	}
	bar.OnActive = group.SetSearchActive
	bar.OnCancel = a.cancelFindPreview
	bar.SearchTargetChanged = a.EditorGroup.FindTargetChanged
	bar.OnSearch = func(query string, opts ui.SearchOptions, apply func(ui.FindResults, bool)) {
		group.SetFindSearch(query, nil, opts)
		a.startFindPreview(query, opts, bar.ShowCancel, func(result ui.FindResults, done bool) {
			group.SetFindSearch(query, result.Matches, opts)
			apply(result, done)
		})
	}
}

func (a *App) startFindPreview(query string, opts ui.SearchOptions, slow func(), apply func(ui.FindResults, bool)) {
	a.stopFindPreview()
	a.clearFindRefresh()
	group := a.EditorGroup
	if md := group.ActiveMarkdownPreview(); md != nil {
		result, err := ui.ScanFindBatch(context.Background(), md.SearchLines(), 0, 0, query, opts)
		if err != nil {
			a.StatusWarn(i18n.Format("status.invalidRegex", i18n.Args{"error": err.Error()}))
		}
		apply(result, true)
		return
	}
	if query == "" || !group.IsEditorActive() {
		apply(ui.FindResults{}, true)
		return
	}
	pane := group.SearchPane()
	req := &findRequest{group: group, pane: pane, buf: pane.Buf, version: pane.Buf.Version(), visibleQuery: pane.SearchQuery, query: query, opts: opts, apply: apply}
	f := &a.findPreview
	f.current = req
	if f.scan == nil {
		f.scan = NewTask[ui.FindResults](a, asynctask.TaskOptions{})
	}
	if f.indicator == nil {
		f.indicator = NewTask[struct{}](a, asynctask.TaskOptions{Delay: findCancelDelay})
	}
	if slow != nil {
		f.indicator.Schedule(func(context.Context) (struct{}, error) { return struct{}{}, nil }, func(struct{}, error) { slow() })
	}
	a.scanFindBatch(req, 0, 256)
}

func (a *App) scanFindBatch(req *findRequest, start, size int) {
	end := min(start+size, len(req.buf.Lines))
	last := end == len(req.buf.Lines)
	// Copy only this batch's line headers on the UI thread. Edits can replace
	// entries in the live slice while the worker reads the immutable strings.
	lines := slices.Clone(req.buf.Lines[start:end])
	found := len(req.result.Matches)
	a.findPreview.scan.Schedule(func(ctx context.Context) (ui.FindResults, error) {
		return ui.ScanFindBatch(ctx, lines, start, found, req.query, req.opts)
	}, func(batch ui.FindResults, err error) {
		if a.EditorGroup != req.group || !req.group.IsEditorActive() || req.group.SearchPane() != req.pane ||
			req.pane.Buf != req.buf || req.buf.Version() != req.version || req.pane.SearchQuery != req.visibleQuery {
			req.group.CancelFindPreview()
			a.stopFindPreview()
			return
		}
		done := last || batch.Truncated || err != nil
		if done {
			a.stopFindPreview()
		}
		if err != nil {
			a.StatusWarn(i18n.Format("status.invalidRegex", i18n.Args{"error": err.Error()}))
			req.apply(ui.FindResults{}, true)
			req.group.ClearSearch()
			return
		}
		req.result.Matches = append(req.result.Matches, batch.Matches...)
		req.result.Truncated = batch.Truncated
		if done || len(batch.Matches) > 0 {
			req.apply(req.result, done)
		}
		if !done && a.findPreview.current == req {
			a.scanFindBatch(req, end, min(size*4, 32768))
		}
	})
}

func (a *App) clearFindRefresh() {
	a.findStale = false
	if a.findRefresh != nil {
		a.findRefresh.Stop()
	}
}
