package app

import (
	"slices"
	"strings"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/icons"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

type PluginsPanel struct {
	SearchInput   *widgets.InputWidget
	SearchTree    *widgets.TreeWidget
	FilterSelect  *widgets.SelectWidget
	Split         *ui.ContentSplitWidget
	InstalledTree *widgets.TreeWidget
	Dropdown      *widgets.DropdownWidget
	Adapter       *ui.WidgetAdapter
	manager       *plugin.Manager

	OnInstall      func(repoURL, repoPath, name string)
	OnUninstall    func(name string)
	OnToggle       func(name string, enabled bool)
	OnUpdate       func(name string)
	OnOpenDetail   func(entry plugin.RemoteRegistryEntry)
	OnRowMenu      func(name string, enabled bool, screenX, screenY int)
	OnDropdownMenu func(entries []widgets.MenuEntry, screenX, screenY int)

	available   []plugin.RemoteRegistryEntry
	searchQuery string
	filter      string
}

const (
	pluginsSearchMinHeight    = 5
	pluginsInstalledMinHeight = 3
)

// pluginsPanelLayout offers keys the focused widget ignored to both sections,
// because ContentSplitWidget only routes mouse events: arrow keys typed in the
// search box must still move the results list.
type pluginsPanelLayout struct {
	*ui.ContentSplitWidget
}

func (l pluginsPanelLayout) HandleEvent(ev tcell.Event) widgets.EventResult {
	if _, ok := ev.(*tcell.EventMouse); ok {
		return l.ContentSplitWidget.HandleEvent(ev)
	}
	if result := l.Top.HandleEvent(ev); result != widgets.EventIgnored {
		return result
	}
	return l.Bottom.HandleEvent(ev)
}

func NewPluginsPanel(mgr *plugin.Manager) *PluginsPanel {
	pp := &PluginsPanel{
		manager: mgr,
		filter:  "all",
	}

	pp.SearchInput = widgets.NewInputWidget(widgets.InputConfig{
		Placeholder: i18n.Text("plugins.searchPlugins"),
		OnChange: func(text string) {
			pp.searchQuery = strings.TrimSpace(text)
			pp.refreshAvailable()
		},
	})

	pp.SearchTree = widgets.NewTreeWidget(widgets.TreeConfig{
		EmptyText: i18n.Text("plugins.loadingPlugins"),
		Indent:    1,
		OnCommand: func(cmd string, node *widgets.TreeNode) {
			if cmd == "activate" {
				for _, entry := range pp.available {
					if node.ID == "available."+entry.Name {
						if pp.OnOpenDetail != nil {
							pp.OnOpenDetail(entry)
						}
						return
					}
				}
			}
		},
	})
	pp.FilterSelect = widgets.NewSelectWidget(widgets.SelectConfig{
		Collapsible: true,
		Prefix:      " " + string(icons.Rune(icons.List)) + " ",
		Items: []widgets.SelectItem{
			{ID: "all", Label: i18n.Text("plugins.allPlugins")},
			{ID: "featured", Label: i18n.Text("plugins.featured")},
			{ID: "plugins", Label: i18n.Text("plugins.plugins")},
			{ID: "languages", Label: i18n.Text("plugins.languagePlugins")},
			{ID: "lsp", Label: i18n.Text("plugins.lspPlugins")},
			{ID: "formatters", Label: i18n.Text("plugins.formatterPlugins")},
		},
		OnSelect: func(id string) {
			pp.filter = id
			pp.FilterSelect.SetSelectedID(id)
			pp.refreshAvailable()
		},
	})
	pp.FilterSelect.SetSelectedID(pp.filter)

	pp.InstalledTree = widgets.NewTreeWidget(widgets.TreeConfig{
		EmptyText: i18n.Text("plugins.emptyInstalledList"),
		Indent:    1,
		NodeMenu:  []widgets.MenuEntry{{Label: i18n.Text("plugins.actions")}},
		MenuIcon:  string(icons.Rune(icons.More)),
		OnCommand: func(cmd string, node *widgets.TreeNode) {
			pp.handleCommand(cmd, node)
		},
		OnMenu: func(_ []widgets.MenuEntry, node *widgets.TreeNode, screenX, screenY int) {
			pp.showRowMenu(node, screenX, screenY)
		},
	})

	pp.Dropdown = widgets.NewDropdownWidget(widgets.DropdownConfig{
		Entries: []widgets.MenuEntry{
			{Label: i18n.Text("plugins.updateAll"), Command: "updateAll"},
			{Label: i18n.Text("general.refresh"), Command: "refresh"},
			{Separator: true},
			{Label: i18n.Text("general.help"), Command: "help"},
		},
		OnMenu: func(entries []widgets.MenuEntry, screenX, screenY int) {
			if pp.OnDropdownMenu != nil {
				pp.OnDropdownMenu(entries, screenX, screenY)
			}
		},
	})

	titleLabel := widgets.NewLabelWidget(widgets.LabelConfig{
		Text:  i18n.Text("plugins.installed"),
		Style: term.StyleHoverBold,
	})

	titleLabel.Box.PaddingLeft = 1

	divider := widgets.NewDividerWidget(widgets.DividerConfig{})

	titleRow := widgets.NewHStackWidget(titleLabel, pp.Dropdown)
	titleRow.FixedHeight = 1

	top := widgets.NewVStackWidget(
		pp.SearchInput,
		widgets.NewDividerWidget(widgets.DividerConfig{}),
		pp.FilterSelect,
		widgets.NewDividerWidget(widgets.DividerConfig{}),
		pp.SearchTree,
	)
	bottom := widgets.NewVStackWidget(titleRow, divider, pp.InstalledTree)

	pp.Split = ui.NewContentSplitWidget()
	pp.Split.Top = top
	pp.Split.Bottom = bottom
	pp.Split.ShowBottom = true
	pp.Split.BottomH = 0
	pp.Split.BottomRatio = 1.0 / 3
	pp.Split.MinTopH = pluginsSearchMinHeight
	pp.Split.MinBottomH = pluginsInstalledMinHeight
	pp.Split.OnResize = func(height int) {
		pp.Split.BottomH = height
	}

	pp.Adapter = ui.NewWidgetAdapter(pluginsPanelLayout{pp.Split})
	pp.Refresh()
	return pp
}

// handleCommand opens the plugin's README on activate (click/Enter/Space), like
// the search list. Per-plugin actions live on the ⋮ button.
func (pp *PluginsPanel) handleCommand(cmd string, node *widgets.TreeNode) {
	if node == nil || cmd != "activate" {
		return
	}
	pp.openInstalledDetail(node.ID)
}

// openInstalledDetail reuses the search detail flow, rebuilding a registry entry
// from the local registry (repo/path) and loaded manifest (description).
func (pp *PluginsPanel) openInstalledDetail(name string) {
	if pp.OnOpenDetail == nil {
		return
	}
	entry := plugin.RemoteRegistryEntry{Name: name}
	for _, remote := range pp.available {
		if remote.Name == name {
			entry.Featured = remote.Featured
			entry.Community = remote.Community
			break
		}
	}
	if reg := pp.manager.Registry(); reg != nil {
		if e := reg.Find(name); e != nil {
			entry.DisplayName = e.DisplayName
			entry.Repo = e.Repo
			entry.Path = e.Path
			entry.Version = e.Version
		}
	}
	if p := pp.manager.FindPlugin(name); p != nil {
		entry.Description = p.Manifest.Description
		entry.Author = p.Manifest.Author
		if entry.DisplayName == "" {
			entry.DisplayName = p.Manifest.DisplayName
		}
		if entry.Version == "" {
			entry.Version = p.Manifest.Version
		}
	}
	pp.OnOpenDetail(entry)
}

// showRowMenu opens the per-plugin actions menu for the given row.
func (pp *PluginsPanel) showRowMenu(node *widgets.TreeNode, x, y int) {
	if node == nil || pp.OnRowMenu == nil {
		return
	}
	enabled := false
	if p := pp.manager.FindPlugin(node.ID); p != nil {
		enabled = p.Enabled
	}
	pp.OnRowMenu(node.ID, enabled, x, y)
}

func (pp *PluginsPanel) Refresh() {
	var installed []*widgets.TreeNode

	reg := pp.manager.Registry()
	names := pp.manager.InstalledPluginNames()

	for _, name := range names {
		var badge string
		var icon string
		var iconStyle term.Style

		label := name
		p := pp.manager.FindPlugin(name)
		if p != nil && p.Enabled {
			badge = "v" + p.Manifest.Version
			icon = "●"
			iconStyle = term.StyleSuccess
			label = p.Manifest.Title()
		} else {
			if reg != nil {
				if entry := reg.Find(name); entry != nil {
					badge = "v" + entry.Version
					label = entry.Title()
				}
			}
			icon = "○"
			iconStyle = term.StyleMuted
		}

		node := &widgets.TreeNode{
			ID:        name,
			Label:     label,
			Badge:     badge,
			Icon:      icon,
			IconStyle: iconStyle,
		}
		installed = append(installed, node)
	}

	pp.InstalledTree.SetItems(installed)
	pp.refreshAvailable()
}

func (pp *PluginsPanel) refreshAvailable() {
	if len(pp.available) == 0 {
		pp.SearchTree.SetItems(nil)
		return
	}

	installedSet := make(map[string]bool)
	for _, name := range pp.manager.InstalledPluginNames() {
		installedSet[name] = true
	}

	var items []*widgets.TreeNode
	for _, entry := range pp.available {
		if installedSet[entry.Name] || !pp.matchesFilter(entry) {
			continue
		}
		if pp.searchQuery != "" && !matchesSearch(entry, pp.searchQuery) {
			continue
		}
		items = append(items, &widgets.TreeNode{
			ID:    "available." + entry.Name,
			Label: entry.Title(),
			Badge: entry.Description,
		})
	}

	pp.SearchTree.SetItems(items)
}

func (pp *PluginsPanel) matchesFilter(entry plugin.RemoteRegistryEntry) bool {
	switch pp.filter {
	case "featured":
		return entry.Featured
	case "all":
		return true
	case "languages":
		return entry.IsLanguagePack()
	case "lsp":
		return slices.Contains(entry.Tags, "lsp")
	case "formatters":
		return slices.Contains(entry.Tags, "formatter")
	default:
		return !entry.IsLanguagePack() && !slices.Contains(entry.Tags, "lsp") && !slices.Contains(entry.Tags, "formatter")
	}
}

func matchesSearch(entry plugin.RemoteRegistryEntry, query string) bool {
	query = strings.ToLower(query)
	terms := strings.Fields(query)
	for _, t := range terms {
		if !termMatches(entry, t) {
			return false
		}
	}
	return true
}

func termMatches(entry plugin.RemoteRegistryEntry, t string) bool {
	if strings.Contains(strings.ToLower(entry.Name), t) {
		return true
	}
	if strings.Contains(strings.ToLower(entry.Description), t) {
		return true
	}
	if strings.Contains(strings.ToLower(entry.Author), t) {
		return true
	}
	for _, tag := range entry.Tags {
		if strings.Contains(strings.ToLower(tag), t) {
			return true
		}
	}
	return false
}

func (pp *PluginsPanel) setRegistryStatus(text string) {
	pp.SearchTree.Config.EmptyText = text
	pp.SearchTree.SetItems(nil)
}

func (pp *PluginsPanel) SetAvailable(entries []plugin.RemoteRegistryEntry) {
	pp.available = entries
	pp.SearchTree.Config.EmptyText = i18n.Text("plugins.typeToSearchPlugins")
	pp.Refresh()
}

func (a *App) WirePluginsPanel(pp *PluginsPanel) {
	pp.SearchInput.ControlModifiers = &a.Root.ControlModifiers
	if h := a.State.PluginsInstalledHeight; h > 0 {
		pp.Split.BottomH = h
		pp.Split.BottomRatio = 0
	}
	pp.Split.OnResizeEnd = a.persistPluginsInstalledHeight
	pp.FilterSelect.Config.OnDismiss = a.FocusEditor
	a.PluginsPanel = pp
	pp.OnInstall = a.PluginInstallFromURL
	pp.OnUninstall = a.PluginUninstallByName
	pp.OnToggle = a.PluginToggleByName
	pp.OnUpdate = a.PluginUpdateByName
	pp.OnOpenDetail = a.OpenPluginDetail
	pp.OnRowMenu = a.ShowPluginRowMenu
	pp.OnDropdownMenu = a.ShowPluginDropdownMenu
}

func (a *App) persistPluginsInstalledHeight() {
	height := a.PluginsPanel.Split.BottomH
	if height == a.State.PluginsInstalledHeight {
		return
	}
	a.State.PluginsInstalledHeight = height
	disk := config.LoadState()
	disk.PluginsInstalledHeight = a.State.PluginsInstalledHeight
	if err := config.SaveState(disk); err != nil {
		a.StatusError(i18n.Format("status.failedToSavePluginsInstalledHeight", i18n.Args{"error": err.Error()}))
	}
}
