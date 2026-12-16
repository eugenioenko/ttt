package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestPluginDiscoveryFilters(t *testing.T) {
	dir := t.TempDir()
	m := plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "registry.json"))
	m.LoadAll()
	m.Registry().AddOrUpdate("installed", "Installed", "", "", "1", plugin.PermissionSet{})
	pp := NewPluginsPanel(m)
	entries := []plugin.RemoteRegistryEntry{
		{Name: "json", DisplayName: "JSON Viewer", Description: "Browse data", Tags: []string{"data"}},
		{Name: "pdf", DisplayName: "PDF Viewer", Description: "Read documents", Featured: true},
		{Name: "ttt-i18n-fr", DisplayName: "Français Language Pack", Tags: []string{"language-pack", "i18n", "fr"}, Featured: true},
		{Name: "lsp-go", DisplayName: "Go Language Server", Tags: []string{"lsp", "go"}},
		{Name: "formatter-gofmt", DisplayName: "gofmt", Tags: []string{"formatter", "go"}},
		{Name: "installed", Featured: true, Tags: []string{"language-pack", "lsp"}},
		{Name: "docker", DisplayName: "Docker Manager", Description: "Manage containers", Featured: true},
	}
	pp.SetAvailable(entries)
	ids := func(tree *widgets.TreeWidget) []string {
		var result []string
		for _, node := range tree.Config.Items {
			result = append(result, node.ID)
		}
		return result
	}
	var filters []string
	for _, item := range pp.FilterSelect.Config.Items {
		filters = append(filters, item.ID)
	}
	if pp.filter != "all" || !slices.Equal(filters, []string{"all", "featured", "plugins", "languages", "lsp", "formatters"}) {
		t.Fatalf("filter default/order = %q / %v", pp.filter, filters)
	}
	for _, tc := range []struct {
		filter, query string
		want          []string
	}{
		{"plugins", "", []string{"available.json", "available.pdf", "available.docker"}},
		{"featured", "", []string{"available.pdf", "available.ttt-i18n-fr", "available.docker"}},
		{"all", "", []string{"available.json", "available.pdf", "available.ttt-i18n-fr", "available.lsp-go", "available.formatter-gofmt", "available.docker"}},
		{"languages", "", []string{"available.ttt-i18n-fr"}},
		{"lsp", "", []string{"available.lsp-go"}},
		{"formatters", "", []string{"available.formatter-gofmt"}},
		{"plugins", "language-pack", nil},
		{"all", "language-pack", []string{"available.ttt-i18n-fr"}},
		{"featured", "containers", []string{"available.docker"}},
		{"languages", "containers", nil},
		{"languages", "", []string{"available.ttt-i18n-fr"}},
	} {
		pp.SearchInput.Config.OnChange(tc.query)
		pp.FilterSelect.Config.OnSelect(tc.filter)
		pp.SetAvailable(entries)
		if got := ids(pp.SearchTree); !slices.Equal(got, tc.want) {
			t.Fatalf("filter=%s query=%q: got %v, want %v", tc.filter, tc.query, got, tc.want)
		}
		if got := ids(pp.InstalledTree); !slices.Equal(got, []string{"installed"}) {
			t.Fatalf("discovery filter changed installed plugins: %v", got)
		}
	}
	var opened string
	pp.OnOpenDetail = func(entry plugin.RemoteRegistryEntry) { opened = entry.Name }
	pp.SearchTree.Config.OnCommand("activate", pp.SearchTree.Config.Items[0])
	if opened != "ttt-i18n-fr" {
		t.Fatalf("opened = %q", opened)
	}
}

func TestPluginPanelFilterLayout(t *testing.T) {
	for _, height := range []int{20, 30} {
		m := plugin.NewManager(t.TempDir(), filepath.Join(t.TempDir(), "registry.json"))
		m.LoadAll()
		pp := NewPluginsPanel(m)
		pp.SetAvailable([]plugin.RemoteRegistryEntry{
			{Name: "other", DisplayName: "Other Plugin"},
			{Name: "one", DisplayName: "Featured One", Featured: true},
		})
		grid := make([][]term.Cell, height)
		for y := range grid {
			grid[y] = make([]term.Cell, 40)
		}
		r := ui.Rect{X: 5, Y: 3, W: 40, H: height}
		pp.Adapter.SetRect(r)
		pp.Adapter.SetFocused(true)
		render := func() []string {
			pp.Adapter.Render(ui.NewRenderSurface(grid, ui.Rect{W: 40, H: height}))
			var rows []string
			for _, row := range grid {
				var text strings.Builder
				for _, cell := range row {
					if cell.Ch == 0 {
						text.WriteRune(' ')
					} else {
						text.WriteRune(cell.Ch)
					}
				}
				rows = append(rows, strings.TrimSpace(text.String()))
			}
			return rows
		}
		rows := render()
		installedHeading := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "Installed") })
		if !strings.Contains(rows[0], "Search plugins") || !strings.Contains(rows[2], "All Plugins") || slices.Contains(rows, "Featured") {
			t.Fatalf("height %d: incorrect search/filter layout: %q", height, rows)
		}
		if result := slices.Index(rows, "Other Plugin"); result < 0 || result >= installedHeading {
			t.Fatalf("height %d: discovery results are not above Installed: %q", height, rows)
		}
		if got := pp.Split.BottomRect().H; got < height/3-1 || got > height/3+1 {
			t.Fatalf("height %d: installed section is %d rows, want about a third", height, got)
		}
		for _, tree := range []*widgets.TreeWidget{pp.SearchTree, pp.InstalledTree} {
			if tree.GetRect().H <= 0 {
				t.Fatalf("height %d: one of the lists has no space", height)
			}
		}
		filter := pp.FilterSelect.GetRect()
		pp.Adapter.HandleEvent(tcell.NewEventMouse(filter.X+2, filter.Y, tcell.Button1, tcell.ModNone))
		pp.Adapter.HandleEvent(tcell.NewEventMouse(filter.X+2, filter.Y, tcell.ButtonNone, tcell.ModNone))
		pp.Adapter.HandleEvent(tcell.NewEventKey(tcell.KeyDown, "", tcell.ModNone))
		pp.Adapter.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
		rows = render()
		if pp.filter != "featured" || !strings.Contains(rows[2], "Featured") || slices.Contains(rows, "Other Plugin") {
			t.Fatalf("height %d: selecting Featured did not filter the list: %q", height, rows)
		}
		var opened string
		pp.OnOpenDetail = func(entry plugin.RemoteRegistryEntry) { opened = entry.Name }
		y := slices.Index(rows, "Featured One")
		pp.Adapter.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y+y, tcell.Button1, tcell.ModNone))
		pp.Adapter.HandleEvent(tcell.NewEventMouse(r.X+2, r.Y+y, tcell.ButtonNone, tcell.ModNone))
		if opened != "one" {
			t.Fatalf("height %d: click opened %q", height, opened)
		}
	}
}

func TestPluginsInstalledHeightRestoresAndPersists(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	a := buildTestApp(t, config.DefaultSettings())
	m := plugin.NewManager(t.TempDir(), filepath.Join(t.TempDir(), "registry.json"))
	m.LoadAll()
	pp := NewPluginsPanel(m)
	a.WirePluginsPanel(pp)
	if pp.Split.BottomH != 0 || pp.Split.BottomRatio == 0 {
		t.Fatalf("default installed split = height %d ratio %v, want ratio", pp.Split.BottomH, pp.Split.BottomRatio)
	}

	pp.Split.OnResize(9)
	pp.Split.OnResizeEnd()
	if got := config.LoadState().PluginsInstalledHeight; got != 9 {
		t.Fatalf("persisted pluginsInstalledHeight = %d, want 9", got)
	}

	restored := NewPluginsPanel(m)
	a.WirePluginsPanel(restored)
	if restored.Split.BottomH != 9 || restored.Split.BottomRatio != 0 {
		t.Fatalf("restored installed split = height %d ratio %v, want height 9 ratio 0", restored.Split.BottomH, restored.Split.BottomRatio)
	}
}
