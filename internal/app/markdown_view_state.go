package app

import (
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func (a *App) wireMarkdownViewState(group *ui.EditorGroupWidget) {
	group.MarkdownPreviewDefault = func() bool {
		return a.Settings.Markdown.RememberViewState && a.State.MarkdownPreview
	}
	group.OnMarkdownPreviewChange = func(preview bool) {
		a.saveMarkdownViewState(preview)
		if group == a.EditorGroup {
			a.refreshMarkdownFind(preview)
		}
	}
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

func (a *App) refreshMarkdownFind(preview bool) {
	bar := a.findBar()
	if bar == nil || bar.Query() == "" {
		return
	}
	line := 0
	if !preview {
		line = a.EditorGroup.SearchPane().Viewport.TopLine
	}
	bar.RefreshNearLine(line)
}
