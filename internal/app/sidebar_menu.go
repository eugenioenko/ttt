package app

import (
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func (a *App) ShowSidebarMoreMenu(sx, sy int) {
	var items []ui.ContextMenuItem
	switch a.Sidebar.ActivePanel {
	case "explorer":
		items = []ui.ContextMenuItem{
			{Label: i18n.Text("explorer.searchInFolders"), Command: "explorer.find"},
			ui.MenuSep(),
			{Label: i18n.Text("general.newFile"), Command: "file.new"},
			{Label: i18n.Text("general.addFolder"), Command: "workspace.addFolder"},
			{Label: i18n.Text("general.refresh"), Command: "explorer.refresh"},
			ui.MenuSep(),
			{Label: i18n.Text("general.expandAll"), Command: "explorer.expandAll"},
			{Label: i18n.Text("general.collapseAll"), Command: "explorer.collapseAll"},
		}
	case "search":
		replaceLabel := i18n.Text("general.replace")
		if a.Search.IsReplaceMode() {
			replaceLabel = i18n.Text("general.search")
		}
		items = []ui.ContextMenuItem{
			{Label: replaceLabel, Command: "sidebar.searchReplace"},
			ui.MenuSep(),
			{Label: i18n.Text("general.expandAll"), Command: "search.expandAll"},
			{Label: i18n.Text("general.collapseAll"), Command: "search.collapseAll"},
			ui.MenuSep(),
			{Label: i18n.Text("menu.clearResults"), Command: "search.clear"},
		}
	case "debug":
		items = a.debugToolbarMenu()
	case "changes":
		items = a.BuildChangesPanelMenu()
	case "outline":
		items = []ui.ContextMenuItem{
			{Label: i18n.Text("general.refresh"), Command: "sidebar.outline"},
		}
	case appsPanelID:
		items = []ui.ContextMenuItem{{Label: i18n.Text("apps.add"), Command: "apps.add"}}
	case "plugins":
		items = []ui.ContextMenuItem{
			{Label: i18n.Text("menu.installFromURL"), Command: "plugin.install"},
			{Label: i18n.Text("general.refresh"), Command: "plugin.refresh"},
		}
	default:
		if a.PluginManager != nil {
			for _, p := range a.PluginManager.Plugins() {
				if a.Sidebar.ActivePanel == "plugin."+p.Name && len(p.SidebarMenuEntries) > 0 {
					items = contextMenuItemsFromWidgetEntries(p.SidebarMenuEntries)
					break
				}
			}
		}
	}
	if len(items) > 0 && !items[len(items)-1].IsSep {
		items = append(items, ui.MenuSep())
	}
	items = append(items, a.sidebarMoveMenuItems()...)
	if a.SplitPanel.SidebarRight {
		items = append(items, ui.ContextMenuItem{Label: i18n.Text("menu.dockSidebarLeft"), Command: "sidebar.dockLeft"})
	} else {
		items = append(items, ui.ContextMenuItem{Label: i18n.Text("menu.dockSidebarRight"), Command: "sidebar.dockRight"})
	}
	helpCmds := map[string]string{
		"explorer": "explorer.help",
		"search":   "search.help",
		"changes":  "changes.help",
		"plugins":  "plugin.help",
	}
	if cmd, ok := helpCmds[a.Sidebar.ActivePanel]; ok {
		items = append(items, ui.MenuSep(), ui.ContextMenuItem{Label: i18n.Text("general.help"), Command: cmd})
	}
	openContextMenu(a, items, sx, sy)
}
