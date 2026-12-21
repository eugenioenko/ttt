package app

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func (a *App) persistSidebarPanelOrder(ids []string) {
	order := slices.Clone(ids)
	err := a.updateState(func(s *config.State) { s.SidebarPanelOrder = order })
	if err != nil {
		a.StatusError(i18n.Format("status.failedToSaveSidebarOrder", i18n.Args{"error": err.Error()}))
	}
}

func (a *App) MoveActiveSidebarPanel(dir int) {
	a.Sidebar.MoveActivePanel(dir)
}

func (a *App) sidebarMoveMenuItems() []ui.ContextMenuItem {
	var items []ui.ContextMenuItem
	if a.Sidebar.CanMoveActivePanel(-1) {
		items = append(items, ui.ContextMenuItem{Label: i18n.Text("menu.movePanelLeft"), Command: "sidebar.movePanelLeft"})
	}
	if a.Sidebar.CanMoveActivePanel(1) {
		items = append(items, ui.ContextMenuItem{Label: i18n.Text("menu.movePanelRight"), Command: "sidebar.movePanelRight"})
	}
	return items
}
