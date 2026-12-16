package e2e

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/app"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/gdamore/tcell/v3"
)

func TestPluginRegistryIsFetchedWhenThePluginsPanelFirstOpens(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	cfg := filepath.Join(h.dir, "config")
	h.app.PluginManager = plugin.NewManager(filepath.Join(cfg, "plugins"), filepath.Join(cfg, "plugins.ttt.json"))
	fetches := make(chan struct{}, 4)
	h.app.FetchRegistry = func() ([]plugin.RemoteRegistryEntry, error) {
		fetches <- struct{}{}
		return nil, nil
	}
	panel := app.NewPluginsPanel(h.app.PluginManager)
	h.app.Sidebar.AddPanel("plugins", "Plugins", panel.Adapter)
	h.app.WirePluginsPanel(panel)

	h.app.Sidebar.SetActivePanel("explorer")
	select {
	case <-fetches:
		t.Fatal("registry fetched before the plugins panel was opened")
	case <-time.After(50 * time.Millisecond):
	}

	h.app.Sidebar.SetActivePanel("plugins")
	select {
	case <-fetches:
	case <-time.After(5 * time.Second):
		t.Fatal("opening the plugins panel did not fetch the registry")
	}

	h.app.Sidebar.SetActivePanel("explorer")
	h.app.Sidebar.SetActivePanel("plugins")
	select {
	case <-fetches:
		t.Fatal("reopening the plugins panel fetched the registry again")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPluginRegistryFailureReplacesLoadingInDiscoveryList(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	cfg := filepath.Join(h.dir, "config")
	h.app.PluginManager = plugin.NewManager(filepath.Join(cfg, "plugins"), filepath.Join(cfg, "plugins.ttt.json"))
	h.app.FetchRegistry = func() ([]plugin.RemoteRegistryEntry, error) {
		return nil, errors.New("offline")
	}
	panel := app.NewPluginsPanel(h.app.PluginManager)
	h.app.Sidebar.AddPanel("plugins", "Plugins", panel.Adapter)
	h.app.WirePluginsPanel(panel)
	h.app.ShowSidebar()

	h.app.Sidebar.SetActivePanel("plugins")
	h.redraw()
	if got := strings.Count(h.screenText(), i18n.Text("plugins.loadingPlugins")); got != 1 {
		t.Fatalf("loading messages while fetching = %d, want 1", got)
	}

	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-h.screen.EventQ():
			if iev, ok := ev.(*tcell.EventInterrupt); ok {
				if result, ok := iev.Data().(*app.RemoteRegistryResult); ok {
					h.app.HandleRemoteRegistryResult(result)
					h.redraw()
					h.assertNotContains(i18n.Text("plugins.loadingPlugins"))
					if got := strings.Count(h.screenText(), i18n.Text("plugins.couldNotLoadRegistry")); got != 1 {
						t.Fatalf("error messages after a failed fetch = %d, want 1", got)
					}
					return
				}
			}
		case <-deadline:
			t.Fatal("timed out waiting for the registry result")
		}
	}
}

func TestPluginFilterKeyboardNavigation(t *testing.T) {
	h := newTestHarness(t, 100, 30)
	defer h.stop()
	cfg := filepath.Join(h.dir, "config")
	h.app.PluginManager = plugin.NewManager(filepath.Join(cfg, "plugins"), filepath.Join(cfg, "plugins.ttt.json"))
	entries := []plugin.RemoteRegistryEntry{{Name: "one"}, {Name: "two"}}
	h.app.FetchRegistry = func() ([]plugin.RemoteRegistryEntry, error) { return entries, nil }
	panel := app.NewPluginsPanel(h.app.PluginManager)
	h.app.Sidebar.AddPanel("plugins", "Plugins", panel.Adapter)
	h.app.WirePluginsPanel(panel)
	h.app.ShowPanel("plugins", panel.Adapter)
	panel.SetAvailable(entries)
	h.redraw()

	h.pressKey(tcell.KeyDown, tcell.ModNone)
	if panel.FilterSelect.HasPopup() {
		t.Fatal("search navigation opened the category dropdown")
	}
	if selected := panel.SearchTree.Selected(); selected == nil || selected.ID != "available.two" {
		t.Fatalf("search navigation did not select the second result: %+v", selected)
	}

	r := panel.FilterSelect.GetRect()
	h.click(r.X+2, r.Y)
	if !panel.FilterSelect.HasPopup() {
		t.Fatal("clicking the category selector did not open it")
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	if panel.FilterSelect.HasPopup() || h.app.Root.Focused == h.app.EditorGroup {
		t.Fatal("first Escape should close the popup and keep sidebar focus")
	}
	h.pressKey(tcell.KeyEscape, tcell.ModNone)
	if h.app.Root.Focused != h.app.EditorGroup {
		t.Fatal("Escape on the closed category selector did not focus the editor")
	}
}
