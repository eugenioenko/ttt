package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func TestLanguagesCanFinishRemovingAnUnregisteredPack(t *testing.T) {
	previous := config.OverrideConfigDir
	dir := t.TempDir()
	config.OverrideConfigDir = dir
	t.Cleanup(func() { config.OverrideConfigDir = previous; i18n.SetCatalog(nil); initText() })
	settings := config.DefaultSettings()
	settings.Language.Locale = "es"
	settings.Language.Packs = []config.LanguagePackSetting{
		{Locale: "es", Name: "Español", Plugin: "spanish", Path: languageCachePath("spanish", "es")},
		{Locale: "fr", Name: "Français"},
		{Locale: "de", Name: "Deutsch", Plugin: "system-german"},
	}
	requireNoError(t, replacePluginContributionFiles("languages", "spanish", map[string][]byte{"es.json": []byte("{}")}))
	a := buildTestApp(t, settings)
	a.PluginManager = plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "registry.json"))
	a.PluginManager.LoadAll()
	t.Cleanup(a.PluginManager.Shutdown)
	reg := a.PluginManager.Registry()
	reg.Entries = []plugin.RegistryEntry{{Name: "spanish"}, {Name: "system-german", SystemManaged: true}}
	a.settingsFile = t.TempDir()
	a.removePlugin("spanish")
	if reg.Find("spanish") != nil || a.Settings.Language.Locale != "es" {
		t.Fatal("expected the selected catalog to outlive the failed uninstall")
	}

	a.settingsFile = ""
	a.ShowLanguagesSettings()
	buttons := a.settingsView.packButtons
	remove := buttons["remove:es"]
	if remove == nil || buttons["manage:es"] != nil || buttons["remove:fr"] != nil || buttons["remove:de"] != nil {
		t.Fatal("only the unregistered plugin pack should offer cached removal")
	}
	confirm := func() *widgets.DialogWidget {
		remove.Config.OnClick()
		return a.Root.TopOverlayWidget().(*ui.WidgetAdapter).W.(*widgets.DialogWidget)
	}
	confirm().Buttons[0].Handler()
	if a.Settings.Language.Locale != "es" {
		t.Fatal("canceling removal changed the selection")
	}
	confirm().Buttons[1].Handler()
	if saved := config.LoadSettings().Language; saved.Locale != "en" || len(saved.Packs) != 2 {
		t.Fatalf("cached removal failed: %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(dir, languageCachePath("spanish", "es"))); !os.IsNotExist(err) {
		t.Fatalf("removed catalog still exists: %v", err)
	}
}
