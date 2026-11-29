package app

import (
	"context"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func (a *App) selectedSearchText() string {
	if a.EditorGroup == nil {
		return ""
	}
	text := a.EditorGroup.SelectedText()
	if text == "" || strings.Contains(text, "\n") || strings.Contains(text, "\r") {
		return ""
	}
	return text
}

func (a *App) prefillSearchInput(input *widgets.InputWidget) {
	if text := a.selectedSearchText(); text != "" && text != input.Text() {
		input.SetText(text)
	}
}

func (a *App) prefillFindBar(bar *ui.FindBarWidget) {
	navigate := bar.OnNavigate
	// Prefill must preserve the cursor that defines the editor selection.
	bar.OnNavigate = nil
	a.prefillSearchInput(bar.Input)
	bar.OnNavigate = navigate
}

func (a *App) OpenFind() {
	if a.Root.HasOverlay() {
		if fb, ok := a.Root.TopOverlayWidget().(*ui.FindBarWidget); ok {
			a.prefillFindBar(fb)
			fb.Focus()
		} else if bar, ok := a.Root.TopOverlayWidget().(*ui.ReplaceBarWidget); ok && bar.OnToggleFind != nil {
			bar.OnToggleFind()
		}
		return
	}
	dv := a.EditorGroup.ActiveDiffWidget()
	if dv == nil {
		dv = a.EditorGroup.ActiveInlineDiff()
	}
	if dv != nil {
		a.showDiffFindBar(dv)
		return
	}
	findBar := a.newFindBar()
	a.linkFindReplaceBars(findBar, a.newReplaceBar())
	a.prefillFindBar(findBar)
	a.ShowFindBar(findBar)
}

func (a *App) activeEditorContentRect() ui.Rect {
	if a.EditorGroup == nil {
		return ui.Rect{}
	}
	return a.EditorGroup.ContentRect()
}

func (a *App) newFindBar() *ui.FindBarWidget {
	findBar := ui.NewFindBarWidget()
	findBar.Input.ControlModifiers = &a.Root.ControlModifiers
	findBar.Borders = a.Borders
	findBar.AnchorRect = a.activeEditorContentRect
	findBar.SearchTargetChanged = a.EditorGroup.SearchTargetChanged
	findBar.OnSearch = func(query string, opts ui.SearchOptions) []ui.FindMatch {
		if !a.EditorGroup.IsEditorActive() {
			a.EditorGroup.SetFindSearch(query, nil, opts)
			return nil
		}
		matches, err := ui.FindInLines(a.EditorGroup.SearchPane().Buf.Lines, query, opts)
		if err != nil {
			a.EditorGroup.ClearSearch()
			a.StatusWarn(i18n.Format("status.invalidRegex", i18n.Args{"error": err.Error()}))
			return nil
		}
		a.EditorGroup.SetFindSearch(query, matches, opts)
		return matches
	}
	findBar.OnNavigate = func(match ui.FindMatch) {
		a.EditorGroup.SearchPane().ResetCursorGoal()
		a.EditorGroup.SetSearchActive(findBar.Current)
		a.EditorGroup.SearchPane().Selection.Clear()
		a.EditorGroup.SearchPane().ExpandFoldContaining(match.Line)
		a.EditorGroup.SearchPane().Cursor.Line = match.Line
		a.EditorGroup.SearchPane().Cursor.Col = match.Col
		a.EditorGroup.SearchPane().EnsureCursorVisible()
	}
	findBar.OnDismiss = func() {
		findBar.Debounce.Stop()
		a.EditorGroup.ClearFindHighlights()
		a.restoreFocusAfterFindDismiss(findBar)
	}
	findBar.OnEditorTabChange = func() {
		findBar.Current = 0
		findBar.Refresh()
		a.EditorGroup.SetSearchActive(findBar.Current)
	}
	return findBar
}

const findRefreshDelay = 150 * time.Millisecond

// Find Next/Prev refresh first if the debounced update has not run yet.
func (a *App) showDiffFindBar(dv *ui.DiffEditorWidget) {
	findBar := ui.NewFindBarWidget()
	findBar.Input.ControlModifiers = &a.Root.ControlModifiers
	findBar.Borders = a.Borders
	findBar.AnchorRect = a.activeEditorContentRect
	findBar.OnSearch = func(query string, opts ui.SearchOptions) []ui.FindMatch {
		leftMatches, err := ui.FindInLines(dv.LeftLines(), query, opts)
		if err != nil {
			a.StatusWarn(i18n.Format("status.invalidRegex", i18n.Args{"error": err.Error()}))
			return nil
		}
		rightMatches, _ := ui.FindInLines(dv.RightLines(), query, opts)
		return dv.SetSearchMatches(leftMatches, rightMatches)
	}
	findBar.OnNavigate = func(match ui.FindMatch) {
		dv.SetActiveMatch(findBar.Current)
		dv.ScrollToLine(match.Line)
	}
	findBar.OnDismiss = func() {
		findBar.Debounce.Stop()
		dv.OnRecompute = nil
		dv.ClearSearch()
		a.restoreFocusAfterFindDismiss(findBar)
	}
	dv.OnRecompute = func() {
		findBar.Refresh()
		if len(findBar.Matches) > 0 {
			dv.SetActiveMatch(findBar.Current)
		}
	}
	a.prefillFindBar(findBar)
	a.ShowFindBar(findBar)
}

func (a *App) scheduleFindRefresh() {
	if a.findBar() == nil && a.EditorGroup.SearchPane().SearchQuery == "" {
		return
	}
	a.findStale = true
	if a.findRefresh == nil {
		a.findRefresh = NewTask[struct{}](a, asynctask.TaskOptions{Delay: findRefreshDelay})
	}
	a.findRefresh.Schedule(func(context.Context) (struct{}, error) {
		return struct{}{}, nil
	}, func(struct{}, error) { a.refreshFind() })
}

func (a *App) refreshFind() {
	if !a.findStale {
		return
	}
	a.findStale = false
	if bar := a.findBar(); bar != nil && bar.Query() != "" {
		bar.Refresh()
		a.EditorGroup.SetSearchActive(bar.CurrentMatch())
	} else if a.EditorGroup.IsEditorActive() {
		a.EditorGroup.SearchPane().RefreshSearch()
	}
}

type findBar interface {
	Query() string
	Refresh()
	CurrentMatch() int
	NavigateMatch(delta int)
}

func (a *App) findBar() findBar {
	bar, _ := a.Root.TopOverlayWidget().(findBar)
	return bar
}

func (a *App) closeFindBarOnGroupChange() {
	for _, overlay := range a.Root.Overlays {
		var dismiss func()
		switch bar := overlay.Widget.(type) {
		case *ui.FindBarWidget:
			dismiss = bar.OnDismiss
		case *ui.ReplaceBarWidget:
			dismiss = bar.OnDismiss
		default:
			continue
		}
		// Remove the bar before running its cleanup so it cannot restore focus to the old group.
		a.Root.RemoveOverlay(overlay.Widget)
		if dismiss != nil {
			dismiss()
		}
		return
	}
}

func (a *App) restoreFocusAfterFindDismiss(bar ui.Widget) {
	if a.Root.TopOverlayWidget() == bar {
		a.DismissDialog()
	}
}

func (a *App) FindNext() {
	a.refreshFind()
	if bar := a.findBar(); bar != nil {
		bar.NavigateMatch(1)
		return
	}
	a.EditorGroup.FindNext()
}

func (a *App) FindPrev() {
	a.refreshFind()
	if bar := a.findBar(); bar != nil {
		bar.NavigateMatch(-1)
		return
	}
	a.EditorGroup.FindPrev()
}

func (a *App) prefillReplaceInput(input *widgets.InputWidget) {
	if !a.EditorGroup.IsEditorActive() || a.EditorGroup.IsActiveReadOnly() {
		return
	}
	if dv := a.EditorGroup.ActiveInlineDiff(); dv != nil && (dv.KeyPane().ReadOnly || dv.HasReadOnlySelection()) {
		return
	}
	a.prefillSearchInput(input)
}

func (a *App) readOnlyMergeSource() bool {
	return a.EditorGroup.MergeEditor() != nil && a.EditorGroup.SearchPane().ReadOnly
}

func (a *App) OpenFindReplace() {
	if a.readOnlyMergeSource() {
		a.OpenFind()
		return
	}
	if a.Root.HasOverlay() {
		if bar, ok := a.Root.TopOverlayWidget().(*ui.ReplaceBarWidget); ok {
			a.prefillReplaceInput(bar.SearchInput)
			bar.Focus()
		} else if bar, ok := a.Root.TopOverlayWidget().(*ui.FindBarWidget); ok && bar.OnToggleReplace != nil {
			bar.OnToggleReplace()
		}
		return
	}
	bar := a.newReplaceBar()
	a.linkFindReplaceBars(a.newFindBar(), bar)
	a.prefillReplaceInput(bar.SearchInput)
	a.ShowFindBar(bar)
}

func (a *App) newReplaceBar() *ui.ReplaceBarWidget {
	bar := ui.NewReplaceBarWidget()
	bar.CanReplace = func() bool { return !a.readOnlyMergeSource() }
	bar.SearchInput.ControlModifiers = &a.Root.ControlModifiers
	bar.ReplaceInput.ControlModifiers = &a.Root.ControlModifiers
	bar.Borders = a.Borders
	bar.AnchorRect = a.activeEditorContentRect
	bar.SearchTargetChanged = a.EditorGroup.SearchTargetChanged
	bar.OnSearch = func(query string, opts ui.SearchOptions) []ui.FindMatch {
		matches, err := ui.FindInLines(a.EditorGroup.SearchPane().Buf.Lines, query, opts)
		if err != nil {
			a.EditorGroup.ClearSearch()
			a.StatusWarn(i18n.Format("status.invalidRegex", i18n.Args{"error": err.Error()}))
			return nil
		}
		a.EditorGroup.SetSearch(query, opts, matches)
		return matches
	}
	bar.OnNavigate = func(match ui.FindMatch) {
		a.EditorGroup.SearchPane().ResetCursorGoal()
		a.EditorGroup.SetSearchActive(bar.Current)
		a.EditorGroup.SearchPane().Selection.Clear()
		a.EditorGroup.SearchPane().ExpandFoldContaining(match.Line)
		a.EditorGroup.SearchPane().Cursor.Line = match.Line
		a.EditorGroup.SearchPane().Cursor.Col = match.Col
		a.EditorGroup.SearchPane().EnsureCursorVisible()
	}
	bar.OnReplace = func(match ui.FindMatch, replacement string) {
		a.EditorGroup.ReplaceMatch(match, replacement)
	}
	bar.OnReplaceAll = func(query, replacement string, opts ui.SearchOptions) {
		a.EditorGroup.ReplaceAll(query, replacement, opts)
	}
	bar.OnDismiss = func() {
		a.EditorGroup.ClearSearch()
		a.restoreFocusAfterFindDismiss(bar)
	}
	return bar
}

func (a *App) linkFindReplaceBars(find *ui.FindBarWidget, replace *ui.ReplaceBarWidget) {
	find.CanReplace = replace.CanReplace
	find.OnToggleReplace = func() {
		if a.readOnlyMergeSource() {
			return
		}

		find.Debounce.Stop()
		replace.SearchInput.CopyTextState(find.Input)
		replace.Options, replace.Current = find.Options, find.Current
		replace.Matches = find.Matches
		replace.Refresh()
		a.EditorGroup.SetSearchActive(replace.Current)
		replace.Focus()
		a.Root.PopOverlay()
		a.ShowFindBar(replace)
	}
	replace.OnToggleFind = func() {
		find.Input.CopyTextState(replace.SearchInput)
		find.Options, find.Current = replace.Options, replace.Current
		find.Matches = replace.Matches
		find.Refresh()
		a.EditorGroup.SetSearchActive(find.Current)
		find.Focus()
		a.Root.PopOverlay()
		a.ShowFindBar(find)
	}
}

func (a *App) ClearGlobalSearch() {
	a.Search.CancelReplacement()
	a.Search.Input.SetText("")
	a.Search.Groups = nil
	a.Search.FlatList = nil
	a.Search.Selected = 0
	a.Search.ScrollTop = 0
	a.EditorGroup.ClearSearch()
}

func registerSearchCommands(app *App) {
	reg := app.Reg

	reg.Register(command.Command{
		ID: "search.find", Title: i18n.Text("general.find"),
		Keywords: []string{"search", "find", "locate"},
		Handler:  app.OpenFind,
	})

	reg.Register(command.Command{
		ID: "search.findNext", Title: i18n.Text("command.findNext"),
		Keywords: []string{"search", "find"},
		Handler:  app.FindNext,
	})

	reg.Register(command.Command{
		ID: "search.findPrev", Title: i18n.Text("command.findPrevious"),
		Keywords: []string{"search", "find"},
		Handler:  app.FindPrev,
	})

	reg.Register(command.Command{
		ID: "search.clearFind", Title: i18n.Text("command.clearFindHighlights"),
		Keywords: []string{"search", "find"},
		Handler:  func() { app.EditorGroup.ClearSearch() },
	})

	reg.Register(command.Command{
		ID: "search.replace", Title: i18n.Text("command.findAndReplace"),
		Keywords: []string{"search", "find", "replace", "substitute"},
		Handler:  app.OpenFindReplace,
	})

	reg.Register(command.Command{
		ID: "search.expandAll", Title: i18n.Text("command.expandAllSearchResults"),
		Keywords: []string{"search"},
		Handler:  func() { app.Search.ExpandAll() },
	})

	reg.Register(command.Command{
		ID: "search.collapseAll", Title: i18n.Text("command.collapseAllSearchResults"),
		Keywords: []string{"search"},
		Handler:  func() { app.Search.CollapseAll() },
	})

	reg.Register(command.Command{
		ID: "search.clear", Title: i18n.Text("command.clearSearchResults"),
		Keywords: []string{"search"},
		Handler:  app.ClearGlobalSearch,
	})
}
