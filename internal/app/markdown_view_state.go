package app

import (
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
)

func (a *App) wireMarkdownViewState(group *ui.EditorGroupWidget) {
	group.MarkdownPreviewDefault = func() bool {
		return a.Settings.Markdown.RememberViewState && a.State.MarkdownPreview
	}
	group.OnMarkdownPreviewChange = a.saveMarkdownViewState
}

func (a *App) saveMarkdownViewState(preview bool) {
	if !a.Settings.Markdown.RememberViewState {
		return
	}
	state := config.LoadState()
	state.MarkdownPreview = preview
	a.State.MarkdownPreview = preview
	if err := config.SaveState(state); err != nil {
		a.StatusError(i18n.Format("markdown.saveViewStateFailed", i18n.Args{"error": err.Error()}))
	}
}
