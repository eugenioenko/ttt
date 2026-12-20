package app

import (
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
)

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
	if hidden == a.State.SidebarHidden && !resized {
		return
	}
	disk := config.LoadState()
	if hidden != a.State.SidebarHidden {
		a.State.SidebarHidden = hidden
		disk.SidebarHidden = hidden
	}
	if resized {
		a.State.SidebarWidth = width
		disk.SidebarWidth = width
	}
	if err := config.SaveState(disk); err != nil {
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
	a.State.SidebarPosition = pos
	disk := config.LoadState()
	disk.SidebarPosition = a.State.SidebarPosition
	if err := config.SaveState(disk); err != nil {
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
	a.State.PanelPosition = name
	disk := config.LoadState()
	disk.PanelPosition = a.State.PanelPosition
	if err := config.SaveState(disk); err != nil {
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
	if visible == a.State.PanelVisible && !heightChanged && !widthChanged {
		return
	}
	disk := config.LoadState()
	if visible != a.State.PanelVisible {
		a.State.PanelVisible = visible
		disk.PanelVisible = visible
	}
	if heightChanged {
		a.State.PanelHeight = height
		disk.PanelHeight = height
	}
	if widthChanged {
		a.State.PanelWidth = width
		disk.PanelWidth = width
	}
	if err := config.SaveState(disk); err != nil {
		a.StatusError(i18n.Format("status.failedToSavePanelSize", i18n.Args{"error": err.Error()}))
	}
}

func (a *App) setBottomPanelVisible(visible bool) {
	a.ContentSplit.AnimateBottom(visible, a.animationDuration())
	if a.State.PanelVisible == visible {
		return
	}
	a.State.PanelVisible = visible
	disk := config.LoadState()
	disk.PanelVisible = a.State.PanelVisible
	if err := config.SaveState(disk); err != nil {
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
