package app

import (
	"context"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type referenceSearch struct {
	task       *asynctask.Task[[]lsp.Location]
	current    func() bool
	generation uint64
}

func (s *referenceSearch) cancelStale() {
	if s.current != nil && !s.current() {
		s.task.Stop()
		s.current = nil
	}
}

func (a *App) RequestReferences(path, lang string, line, col int) {
	s := &a.referenceSearch
	s.generation++
	generation := s.generation
	if s.task == nil {
		s.task = NewTask[[]lsp.Location](a, asynctask.TaskOptions{})
	}
	source := a.documentRead(path, lang)
	if len(source.targets) == 0 || source.buf == nil || path == "" {
		s.task.Stop()
		s.current = nil
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	uri, character := FileURI(path), a.lspColumn(path, line, col)
	group := a.EditorGroup
	current := func() bool {
		l, c := a.EditorGroup.ActiveCursor()
		return generation == s.generation && group == a.EditorGroup && l == line && c == col && source.current(a)
	}
	s.current = current
	post := a.tasks.post
	var shown []lsp.Location
	started := false
	show := func(locations []lsp.Location) {
		if len(locations) == 0 || !current() {
			return
		}
		preserveSelection := started
		started = true
		if len(shown) > 0 && (!a.ContentSplit.ShowBottom || a.BottomPanel.ActivePanel != "references") {
			// The user hid the panel after a partial reply: retain the
			// final items without reopening the panel they dismissed.
			if !slices.Equal(shown, locations) {
				a.setReferenceItems(locations, preserveSelection)
			}
			shown = locations
			return
		}
		if !slices.Equal(shown, locations) {
			a.showReferences(locations, preserveSelection)
		}
		shown = locations
	}
	s.task.Schedule(func(ctx context.Context) ([]lsp.Location, error) {
		progress := func(partial [][]lsp.Location) {
			if post != nil {
				locations := mergeLocations(partial)
				_ = post(func() {
					if ctx.Err() == nil {
						show(locations)
					}
				})
			}
		}
		replies, err := readProviders(ctx, a, source, progress, func(ctx context.Context, _ lspDocumentTarget, c *lsp.Client) ([]lsp.Location, error) {
			if !c.SupportsReferences() {
				return nil, errProviderUnavailable
			}
			return c.References(ctx, uri, line, character, true)
		})
		return mergeLocations(replies), err
	}, func(locations []lsp.Location, err error) {
		s.current = nil
		if !current() {
			return
		}
		switch {
		case err != nil:
			a.StatusWarn(providerStatus(err))
		case len(locations) == 0:
			a.StatusNotify(i18n.Text("status.noReferencesFound"))
		default:
			show(locations)
		}
	})
}
