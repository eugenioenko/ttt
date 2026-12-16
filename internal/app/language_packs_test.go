package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/view"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func TestLanguagePackDownloadFailureAndOfflineUse(t *testing.T) {
	dir := t.TempDir()
	prev := config.OverrideConfigDir
	config.OverrideConfigDir = dir
	t.Cleanup(func() { config.OverrideConfigDir = prev; i18n.SetCatalog(nil); initText() })
	a := buildTestApp(t, config.DefaultSettings())
	a.PluginManager = plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "plugins.ttt.json"))
	a.PluginManager.LoadAll()
	t.Cleanup(a.PluginManager.Shutdown)
	a.WirePluginsPanel(NewPluginsPanel(a.PluginManager))
	entry := plugin.RemoteRegistryEntry{Name: "ttt-i18n-es", DisplayName: "Español Language Pack", Repo: "https://github.com/example/plugins", Path: "es", Tags: []string{"language-pack", "i18n", "es"}}
	var calls int
	a.PluginsPanel.OnInstall = func(repo, path, name string) {
		if repo != entry.Repo || path != entry.Path || name != entry.Name {
			t.Fatalf("install source = %s %s %s", repo, path, name)
		}
		calls++
	}
	a.HandleRemoteRegistryResult(&RemoteRegistryResult{Entries: []plugin.RemoteRegistryEntry{entry, {Name: "unrelated"}}})
	a.registryRequested = true
	a.ShowLanguagesSettings()
	rows := a.languagePackRows()
	if calls != 0 || len(rows) != 2 || rows[1] != (languagePackRow{Name: "Español", Locale: "es", Plugin: entry.Name}) {
		t.Fatalf("discovery rows = %+v, downloads = %d", rows, calls)
	}
	table := a.settingsView.languageTable
	if table.Config.Rows[0][2] != "[Download]" {
		t.Fatal("available language has no Download action")
	}
	table.Config.OnCellClick(0, 2)
	a.downloadLanguagePack(entry.Name)
	if calls != 1 || !a.languagePackRows()[1].Downloading || table.Config.Rows[0][2] != i18n.Text("settings.downloadingLanguage") {
		t.Fatalf("duplicate download or missing progress: calls=%d row=%+v", calls, a.languagePackRows()[1])
	}
	a.handlePluginInstallResult(&pluginInstallResult{name: entry.Name, err: errors.New("connection dropped")})
	if row := a.languagePackRows()[1]; len(a.language.downloads) != 0 || row.Downloading || a.Settings.Language.Locale != "" {
		t.Fatalf("after failure: row=%+v language=%+v", row, a.Settings.Language)
	}
	if a.settingsView.languageTable != table || a.Status.Notification != "connection dropped" || a.Status.NotifyLevel != view.NotifyError {
		t.Fatal("failed download did not preserve the table and show the error")
	}
	table.Config.OnCellClick(0, 2)
	if row := a.languagePackRows()[1]; calls != 2 || !row.Downloading {
		t.Fatalf("retry: row=%+v calls=%d", row, calls)
	}
	p := &plugin.Plugin{Name: entry.Name, Dir: t.TempDir(), Repo: entry.Repo, RepoPath: entry.Path, Manifest: plugin.Manifest{
		Name: entry.Name, Languages: []plugin.Language{{Locale: "es", Name: "Español", Path: "es.json"}},
	}}
	requireNoError(t, os.WriteFile(filepath.Join(p.Dir, "es.json"), []byte(`{"general.save":"Guardar"}`), 0644))
	a.handlePluginInstallResult(&pluginInstallResult{name: entry.Name, plugin: p})
	a.approvalDialog.(*ui.WidgetAdapter).W.(*widgets.DialogWidget).Buttons[1].Handler()
	if row := a.languagePackRows()[1]; !row.Installed || row.Downloading || a.Settings.Language.Locale != "" || a.Root.HasModalOverlay() {
		t.Fatalf("after approval: row=%+v language=%+v", row, a.Settings.Language)
	}
	if table.Config.Rows[0][2] != "Installed" || table.Config.RowStyles[0] != term.StyleMuted {
		t.Fatal("installed language must have a muted status instead of an action")
	}
	table.Config.OnCellClick(0, 2)
	table.Config.OnActivate(0)
	a.downloadLanguagePack(entry.Name)
	if len(a.language.downloads) != 0 || calls != 2 {
		t.Fatal("started another download for an installed language")
	}
	a.PluginsPanel.SetAvailable(nil)
	a.HandleRemoteRegistryResult(&RemoteRegistryResult{Err: errors.New("offline")})
	rows = a.languagePackRows()
	if len(rows) != 2 || !rows[1].Installed || rows[1].Plugin != entry.Name {
		t.Fatalf("offline rows = %+v", rows)
	}
	a.SetDisplayLanguage(rows[1].Locale)
	a.uninstallPluginLanguages(entry.Name)
	a.installPluginLanguages(p)
	a.Status.DismissNotification()
	a.SetDisplayLanguage("es")
	if a.Status.Notification != i18n.Text("status.languageRestartRequired") {
		t.Fatal("using a reinstalled language skipped the restart notice")
	}
	if locale, err := loadDisplayLanguage(config.LoadSettings().Language); err != nil || locale != "es" || i18n.Text("general.save") != "Guardar" {
		t.Fatalf("offline restart: locale=%s err=%v", locale, err)
	}
}

func TestLanguagePackFailedSaveKeepsOfflineCatalog(t *testing.T) {
	prev := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = prev; i18n.SetCatalog(nil); initText() })
	settings := config.DefaultSettings()
	settings.Language.Locale = "es"
	pack := config.LanguagePackSetting{Locale: "es", Name: "Español", Plugin: "spanish", Path: languageCachePath("spanish", "es")}
	settings.Language.Packs = []config.LanguagePackSetting{pack}
	requireNoError(t, replacePluginContributionFiles("languages", "spanish", map[string][]byte{"es.json": []byte(`{"general.save":"Guardar"}`)}))
	a := buildTestApp(t, settings)
	a.settingsFile = t.TempDir()
	p := &plugin.Plugin{Name: "spanish", Dir: t.TempDir(), Manifest: plugin.Manifest{Languages: []plugin.Language{{Name: "Español", Locale: "es", Path: "es.json"}}}}
	requireNoError(t, os.WriteFile(filepath.Join(p.Dir, "es.json"), []byte(`{"general.save":"New"}`), 0644))
	if err := a.copyPluginLanguages(p); err == nil {
		t.Fatal("catalog replacement succeeded despite a settings save failure")
	}
	a.uninstallPluginLanguages("spanish")
	if a.Status.NotifyLevel != view.NotifyError || a.Status.Notification == "" {
		t.Fatal("uninstall failed without a visible error")
	}
	if locale, err := loadDisplayLanguage(a.Settings.Language); err != nil || locale != "es" || i18n.Text("general.save") != "Guardar" {
		t.Fatalf("failed uninstall invalidated selected catalog: locale=%s err=%v", locale, err)
	}
}

func TestLanguageDownloadDoesNotUpdateInstalledPlugin(t *testing.T) {
	dir := t.TempDir()
	a := buildTestApp(t, config.DefaultSettings())
	a.PluginManager = plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "registry.json"))
	a.PluginManager.LoadAll()
	t.Cleanup(a.PluginManager.Shutdown)
	a.WirePluginsPanel(NewPluginsPanel(a.PluginManager))
	entry := plugin.RemoteRegistryEntry{Name: "spanish", DisplayName: "Español Language Pack", Tags: []string{"language-pack", "es"}}
	a.PluginsPanel.SetAvailable([]plugin.RemoteRegistryEntry{entry})
	a.PluginManager.Registry().AddOrUpdate(entry.Name, entry.DisplayName, "", "", "1.0", plugin.PermissionSet{})
	a.PluginsPanel.OnInstall = func(string, string, string) {
		t.Fatal("download restarted an already installed plugin")
	}

	a.downloadLanguagePack(entry.Name)

	if len(a.language.downloads) != 0 || a.Settings.Language.Locale != "" {
		t.Fatal("download started work or changed the selected language")
	}
	if a.Status.Notification != i18n.Text("settings.languageAlreadyInstalled") || a.Status.NotifyLevel != view.NotifyError {
		t.Fatal("missing explanation for finishing installation through Plugins")
	}
}

func TestLanguageDownloadWrongManifestPreservesOtherPlugin(t *testing.T) {
	dir := t.TempDir()
	a := buildTestApp(t, config.DefaultSettings())
	a.PluginManager = plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "registry.json"))
	a.PluginManager.LoadAll()
	a.PluginManager.Registry().AddOrUpdate("existing", "Existing", "https://example.com/existing", "", "1.0", plugin.PermissionSet{})
	fresh := filepath.Join(dir, "plugins", "spanish")
	requireNoError(t, os.MkdirAll(fresh, 0755))
	a.language.downloads = map[string]string{"spanish": "es"}
	a.handlePluginInstallResult(&pluginInstallResult{name: "spanish", plugin: &plugin.Plugin{Name: "existing", Dir: fresh}})
	entry := a.PluginManager.Registry().Find("existing")
	if !entry.Enabled || entry.Repo != "https://example.com/existing" || entry.Version != "1.0" {
		t.Fatalf("invalid download changed the existing plugin: %+v", entry)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("invalid download was not removed: %v", err)
	}
	if len(a.language.downloads) != 0 || len(a.PendingPluginApprovals) != 0 {
		t.Fatal("invalid download remained active or requested approval")
	}
}

func TestExplicitLanguageSelectionReplacesPendingDraft(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	settings := config.DefaultSettings()
	settings.Language.Locale = "en"
	settings.Language.Packs = []config.LanguagePackSetting{{Locale: "es", Name: "Español"}}
	a := buildTestApp(t, settings)
	a.ShowSettings()
	v := a.settingsView
	v.working.Language.Locale = "es"
	v.refreshLanguageSelect()
	if v.working.Language.Locale != "es" {
		t.Fatal("registry refresh overwrote a valid pending language selection")
	}
	v.languagePackSelect.Config.OnSelect("en")
	next := *a.Settings
	v.commitTo(&next)
	if next.Language.Locale != "en" || v.baseline.Language.Locale != "en" {
		t.Fatal("Apply would restore the stale language draft")
	}
}

func TestLanguageSetupFailureExplainsManualRecovery(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	a := buildTestApp(t, config.DefaultSettings())
	a.language.downloads = map[string]string{"spanish": "es"}
	p := &plugin.Plugin{Name: "spanish", Dir: t.TempDir(), Manifest: plugin.Manifest{
		Languages: []plugin.Language{{Locale: "es", Name: "Español", Path: "missing.json"}},
	}}
	a.installPluginLanguages(p)
	if !strings.Contains(a.Status.Notification, "Plugins: Reload") || !strings.Contains(a.Status.Notification, "Plugins: Update") {
		t.Fatalf("setup error lacks recovery instructions: %s", a.Status.Notification)
	}
	if len(a.language.downloads) != 0 || a.Settings.Language.Locale != "" {
		t.Fatal("failed setup kept the download active or changed the language")
	}
}
