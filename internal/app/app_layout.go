package app

import (
	"math"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

// uiConfigSidebarWidth converts ui_config_v1.json pane_ratio into columns.
// A zero ratio or zero width leaves the saved width alone.
func uiConfigSidebarWidth(totalWidth int, ratio float64) int {
	if ratio <= 0 || totalWidth <= 0 {
		return 0
	}
	width := int(math.Round(float64(totalWidth) * ratio))
	if width < ui.MinSidebarWidth {
		width = ui.MinSidebarWidth
	}
	maxWidth := totalWidth - ui.MinSidebarWidth - 10
	if maxWidth >= ui.MinSidebarWidth && width > maxWidth {
		width = maxWidth
	}
	return width
}

func (a *App) applyUIConfigPaneRatio() {
	if a.Screen == nil || a.SplitPanel == nil {
		return
	}
	width, _ := a.Screen.Size()
	if cols := uiConfigSidebarWidth(width, a.UIConfig.Layout.PaneRatio); cols > 0 {
		a.SplitPanel.DividerPos = cols
	}
}

func (a *App) ShowSidebar() {
	a.SplitPanel.AnimateLeft(true, a.animationDuration())
	a.showSidebar()
	a.persistSidebarLayout()
}

func (a *App) showSidebar() {
	a.Sidebar.Visible = true
	a.SplitPanel.ShowLeft = true
	if a.SplitPanel.DividerPos < ui.MinSidebarWidth {
		a.SplitPanel.DividerPos = ui.DefaultSidebarWidth
	}
	a.applySearchHighlights()
	a.syncRepositoryObservation()
}

func (a *App) HideSidebar() {
	a.SplitPanel.AnimateLeft(false, a.animationDuration())
	a.hideSidebar()
	a.persistSidebarLayout()
}

func (a *App) hideSidebar() {
	// Else keys keep going to the hidden panel. Checked before Visible flips.
	if a.focusedRegion() == "sidebar" {
		a.FocusEditor()
	}
	a.Sidebar.InvalidatePointerInteraction()
	a.Sidebar.Visible = false
	a.SplitPanel.ShowLeft = false
	a.EditorGroup.ClearSearch()
	a.syncRepositoryObservation()
}

func (a *App) applySearchHighlights() {
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	if a.Sidebar.ActivePanel == "search" && a.Search.Input.Text() != "" {
		matches, _ := ui.FindInLines(a.EditorGroup.Editor.Buf.Lines, a.Search.Input.Text(), a.Search.Options)
		a.EditorGroup.SetSearch(a.Search.Input.Text(), a.Search.Options, matches)
	} else {
		a.EditorGroup.RefreshSearch()
	}
}

func (a *App) ShowPanel(id string, widget ui.Widget) {
	a.Sidebar.SetActivePanel(id)
	if !a.Sidebar.Visible {
		a.ShowSidebar()
	}
	a.Root.SetFocus(widget)
}

func (a *App) ToggleSidebar() {
	if a.Sidebar.Visible {
		a.HideSidebar()
	} else {
		a.ShowSidebar()
	}
}

func (a *App) SetSidebarWidth(w int) {
	a.resizeSidebar(w)
	a.persistSidebarLayout()
}

func (a *App) resizeSidebar(w int) {
	a.SplitPanel.StopAnimation()
	if w <= 0 {
		a.hideSidebar()
		return
	}
	if !a.Sidebar.Visible {
		a.showSidebar()
	}
	a.SplitPanel.DividerPos = w
}

func sidebarWidth(saved, configured int) int {
	if saved >= ui.MinSidebarWidth {
		return saved
	}
	if configured >= ui.MinSidebarWidth {
		return configured
	}
	return ui.DefaultSidebarWidth
}

// Widths below MinSidebarWidth are not saved: dragging the sidebar closed
// passes through them, and restoring one would reopen it as a sliver.
func (a *App) persistSidebarLayout() {
	hidden := !a.Sidebar.Visible
	width := a.SplitPanel.DividerPos
	resized := width >= ui.MinSidebarWidth && width != sidebarWidth(a.State.SidebarWidth, a.Settings.Sidebar.Width)
	visibilityChanged := hidden != a.State.SidebarHidden
	if !visibilityChanged && !resized {
		return
	}
	err := a.updateState(func(s *config.State) {
		if visibilityChanged {
			s.SidebarHidden = hidden
		}
		if resized {
			s.SidebarWidth = width
		}
	})
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSaveSidebarLayout", i18n.Args{"error": err.Error()}))
	}
}

func (a *App) FocusSidebar() {
	if !a.Sidebar.Visible {
		a.ShowSidebar()
	}
	if w := a.Sidebar.ActiveWidget(); w != nil {
		a.Root.SetFocus(w)
	}
}

func (a *App) SetSidebarPosition(pos string) {
	if pos != config.SidebarPositionRight {
		pos = config.SidebarPositionLeft
	}
	a.SplitPanel.SidebarRight = pos == config.SidebarPositionRight
	err := a.updateState(func(s *config.State) { s.SidebarPosition = pos })
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSaveSidebarPosition", i18n.Args{"error": err.Error()}))
	}
}

// The panel's new rect only exists after the next render, so the terminal
// resize rides along with the caller's redraw.
func (a *App) SetPanelPosition(pos ui.SplitPosition) {
	if a.ContentSplit.Position == pos {
		return
	}
	a.ContentSplit.StopAnimation()
	a.ContentSplit.Position = pos

	name := "bottom"
	if pos == ui.SplitRight {
		name = "right"
	}
	err := a.updateState(func(s *config.State) { s.PanelPosition = name })
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSavePanelPosition", i18n.Args{"error": err.Error()}))
	}
}

func (a *App) ensureUsablePanelSize() {
	r := a.ContentSplit.GetRect()
	maxH := r.H - 4
	if a.ContentSplit.BottomH < ui.MinPanelHeight || a.ContentSplit.BottomH > maxH {
		a.ContentSplit.BottomH = min(r.H/2, maxH)
	}
	if a.ContentSplit.RightW < ui.MinPanelWidth {
		a.ContentSplit.RightW = ui.DefaultPanelWidth
	}
}

func (a *App) resizePanel(size int) {
	a.ContentSplit.StopAnimation()
	if !a.panelResizing {
		a.panelResizing = true
		a.panelResizeFromClosed = !a.ContentSplit.ShowBottom
	}
	if size <= 0 {
		a.ContentSplit.ShowBottom = false
		return
	}
	a.ContentSplit.ShowBottom = true
	if a.ContentSplit.Position == ui.SplitRight {
		a.ContentSplit.RightW = size
	} else {
		a.ContentSplit.BottomH = size
	}
	resizeTerminals(a)
}

// Spawning a terminal moves focus, and a focus change cancels the pointer
// capture, so it must wait until the drag is over.
func (a *App) finishPanelResize() {
	fromClosed := a.panelResizeFromClosed
	a.panelResizing = false
	a.panelResizeFromClosed = false
	if fromClosed && a.ContentSplit.ShowBottom && len(a.Terminals) == 0 {
		a.SpawnTerminal()
	}
	a.persistPanelLayout()
}

func panelSizeChanged(size, saved, minimum, fallback int) bool {
	if saved < minimum {
		saved = fallback
	}
	return size >= minimum && size != saved
}

// Visibility is saved even while panel.restoreVisibility is off, so turning
// the setting on restores the panel at the next launch.
func (a *App) persistPanelLayout() {
	visible := a.ContentSplit.ShowBottom
	height, width := a.ContentSplit.BottomH, a.ContentSplit.RightW
	heightChanged := panelSizeChanged(height, a.State.PanelHeight, ui.MinPanelHeight, ui.DefaultPanelHeight)
	widthChanged := panelSizeChanged(width, a.State.PanelWidth, ui.MinPanelWidth, ui.DefaultPanelWidth)
	visibilityChanged := visible != a.State.PanelVisible
	if !visibilityChanged && !heightChanged && !widthChanged {
		return
	}
	err := a.updateState(func(s *config.State) {
		if visibilityChanged {
			s.PanelVisible = visible
		}
		if heightChanged {
			s.PanelHeight = height
		}
		if widthChanged {
			s.PanelWidth = width
		}
	})
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSavePanelSize", i18n.Args{"error": err.Error()}))
	}
}

func (a *App) setBottomPanelVisible(visible bool) {
	a.ContentSplit.AnimateBottom(visible, a.animationDuration())
	if a.State.PanelVisible == visible {
		return
	}
	err := a.updateState(func(s *config.State) { s.PanelVisible = visible })
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSavePanelVisibility", i18n.Args{"error": err.Error()}))
	}
}

// Runs once commands are registered and the layout exists, because a shell
// cannot start while the widgets are still being built.
func (a *App) restorePanelOnStartup() {
	if !a.ContentSplit.ShowBottom {
		return
	}
	if a.BottomPanel.ActivePanel == "terminal" && len(a.Terminals) == 0 {
		a.SpawnTerminal()
	}
	a.FocusEditor()
}

func (a *App) ShowBottomPanel() {
	a.setBottomPanelVisible(true)
}

func (a *App) showTerminalPanel() {
	a.setBottomPanelVisible(true)
	if len(a.Terminals) == 0 {
		a.SpawnTerminal()
	} else {
		a.BottomPanel.SetActivePanel("terminal")
		a.Root.SetFocus(a.TerminalPanel)
	}
}

func (a *App) HideBottomPanel() {
	a.setBottomPanelVisible(false)
	a.FocusEditor()
}

func (a *App) ToggleBottomPanel() {
	if a.ContentSplit.ShowBottom {
		a.HideBottomPanel()
	} else {
		a.ShowBottomPanel()
	}
}
