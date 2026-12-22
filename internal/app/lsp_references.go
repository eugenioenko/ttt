package app

import (
	"context"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type referenceReply struct {
	locations   []lsp.Location
	textMatches bool
}

type referenceSearch struct {
	task       *asynctask.Task[referenceReply]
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
		s.task = NewTask[referenceReply](a, asynctask.TaskOptions{})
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
	var shown referenceReply
	show := func(reply referenceReply) {
		if len(reply.locations) == 0 || !current() {
			return
		}
		if len(shown.locations) > 0 && (!a.ContentSplit.ShowBottom || a.BottomPanel.ActivePanel != "references") {
			// The user hid the panel after a partial reply: retain the
			// final items without reopening the panel they dismissed.
			if !slices.Equal(shown.locations, reply.locations) {
				a.setReferenceItems(reply.locations)
			}
			if reply.textMatches && !shown.textMatches {
				a.StatusNotify(i18n.Text("references.includesTextMatches"))
			}
			shown = reply
			return
		}
		if !slices.Equal(shown.locations, reply.locations) {
			a.ShowReferences(reply.locations)
		}
		if reply.textMatches && !shown.textMatches {
			a.StatusNotify(i18n.Text("references.includesTextMatches"))
		}
		shown = reply
	}
	summarize := func(replies [][]lsp.Location) referenceReply {
		reply := referenceReply{locations: mergeLocations(replies)}
		for rank, locations := range replies {
			if source.targets[rank].Server == "fastnav" && len(locations) > 0 {
				reply.textMatches = true
			}
		}
		return reply
	}
	s.task.Schedule(func(ctx context.Context) (referenceReply, error) {
		progress := func(partial [][]lsp.Location) {
			if post != nil {
				reply := summarize(partial)
				_ = post(func() {
					if ctx.Err() == nil {
						show(reply)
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
		return summarize(replies), err
	}, func(reply referenceReply, err error) {
		s.current = nil
		if !current() {
			return
		}
		switch {
		case err != nil:
			a.StatusWarn(providerStatus(err))
		case len(reply.locations) == 0:
			a.StatusNotify(i18n.Text("status.noReferencesFound"))
		default:
			show(reply)
		}
	})
}
