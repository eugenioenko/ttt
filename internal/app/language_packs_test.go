package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/plugin"
	"github.com/eugenioenko/ttt/internal/render"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/view"
	"github.com/eugenioenko/ttt/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

func TestLanguagePackDownloadRetryAndOfflineUse(t *testing.T) {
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
	a.ShowLanguagesSettings()
	rows := a.languagePackRows()
	if calls != 0 || len(rows) != 2 || rows[1] != (languagePackRow{Name: "Español", Locale: "es", Plugin: entry.Name}) {
		t.Fatalf("discovery rows = %+v, downloads = %d", rows, calls)
	}
	button := a.settingsView.packButtons["es"]
	if button == nil || button.Disabled {
		t.Fatal("available language has no Download button")
	}
	button.Config.OnClick()
	a.downloadLanguagePack(entry.Name)
	if calls != 1 || !a.languagePackRows()[1].Downloading || !button.Disabled {
		t.Fatalf("duplicate download or missing progress: calls=%d row=%+v", calls, a.languagePackRows()[1])
	}
	const sourceURL = "https://raw.githubusercontent.com/example/translation-packs/main/languages/community/registry.json"
	downloadErr := errors.New("Get " + sourceURL + ": ECONNREFUSED")
	a.handlePluginInstallResult(&pluginInstallResult{name: entry.Name, err: downloadErr})
	assertLanguageErrorVisible(t, a, "Download failed", "ECONNREFUSED")
	if row := a.languagePackRows()[1]; row.Error != downloadErr.Error() || row.Downloading || a.Settings.Language.Locale != "" {
		t.Fatalf("after failure: row=%+v language=%+v", row, a.Settings.Language)
	}
	if a.settingsView.packButtons["es"] != button || button.Disabled {
		t.Fatal("failed download did not restore the row action for retry")
	}
	button.Config.OnClick()
	if row := a.languagePackRows()[1]; calls != 2 || !row.Downloading || row.Error != "" {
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
	a.downloadLanguagePack(entry.Name)
	if len(a.language.downloads) != 0 || calls != 2 {
		t.Fatal("started another download for an installed language")
	}
	a.PluginsPanel.SetAvailable(nil)
	a.HandleRemoteRegistryResult(&RemoteRegistryResult{Err: errors.New("fetch registry: Get " + sourceURL + ": ENETUNREACH")})
	assertLanguageErrorVisible(t, a, "Could not load registry", "ENETUNREACH")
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

func TestLanguagePackRetryValidatesBeforeUpdatingAndReenabling(t *testing.T) {
	for _, subdir := range []string{"", "packs/es"} {
		t.Run("repo/"+subdir, func(t *testing.T) {
			dir, repo := t.TempDir(), t.TempDir()
			prev := config.OverrideConfigDir
			config.OverrideConfigDir = dir
			t.Cleanup(func() { config.OverrideConfigDir = prev; i18n.SetCatalog(nil); initText() })
			runTreeGit(t, repo, "init", "-q")
			commit := func(name string, editorRead bool, locales ...string) {
				folder := filepath.Join(repo, subdir)
				requireNoError(t, os.MkdirAll(folder, 0755))
				m := plugin.Manifest{Name: name, Version: "1", Permissions: plugin.PermissionSet{EditorRead: editorRead}}
				for _, locale := range locales {
					m.Languages = append(m.Languages, plugin.Language{Locale: locale, Name: locale, Path: "messages.json"})
				}
				data, err := json.Marshal(m)
				requireNoError(t, err)
				requireNoError(t, os.WriteFile(filepath.Join(folder, "plugin.ttt.json"), data, 0644))
				requireNoError(t, os.WriteFile(filepath.Join(folder, "messages.json"), []byte(`{"general.save":"Guardar"}`), 0644))
				runTreeGit(t, repo, "add", ".")
				runTreeGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "update")
			}
			commit("pack", false, "es")
			plugins := filepath.Join(dir, "plugins")
			installed := filepath.Join(plugins, "pack")
			requireNoError(t, os.MkdirAll(plugins, 0755))
			if subdir == "" {
				runTreeGit(t, plugins, "clone", repo, "pack")
			} else {
				requireNoError(t, os.CopyFS(installed, os.DirFS(filepath.Join(repo, subdir))))
			}
			a := buildTestApp(t, config.DefaultSettings())
			sim := term.NewSimScreen()
			a.Screen = term.NewTcellScreenFrom(sim)
			a.PluginManager = plugin.NewManager(plugins, filepath.Join(dir, "plugins.ttt.json"))
			old := a.PluginManager.LoadAll()[0]
			old.Repo, old.RepoPath = repo, subdir
			requireNoError(t, a.PluginManager.ApproveAndLoad(old))
			t.Cleanup(a.PluginManager.Shutdown)
			a.installPluginLanguages(old)
			a.SetDisplayLanguage("es")
			a.WirePluginsPanel(NewPluginsPanel(a.PluginManager))
			a.PluginsPanel.SetAvailable([]plugin.RemoteRegistryEntry{{Name: "pack", Repo: repo, Path: subdir, Tags: []string{"language-pack", "fr"}}})
			download := func() {
				a.downloadLanguagePack("pack")
				if running := a.PluginManager.FindPlugin("pack"); running != nil {
					for _, action := range []func(){
						a.pluginReload, a.pluginReloadAll,
						func() { a.PluginToggleByName("pack", false) },
						func() { a.doPluginUninstall("pack") },
					} {
						a.Status.Notification = ""
						action()
						if !running.Loaded() || a.PluginManager.FindPlugin("pack") != running {
							t.Fatal("plugin action interrupted an in-flight update")
						}
						if a.Status.Notification != i18n.Format("plugins.operationInProgress", i18n.Args{"name": "pack"}) {
							t.Fatalf("missing update notification: %q", a.Status.Notification)
						}
					}
				}
				a.HandlePluginUpdateResult(nextPluginUpdateResult(t, sim))
			}
			for _, tt := range []struct {
				name, reason string
				locales      []string
			}{
				{"different", "different", []string{"es", "fr"}},
				{"pack", "fr", []string{"de", "es"}},
				{"pack", "es", []string{"fr"}},
			} {
				commit(tt.name, true, tt.locales...)
				download()
				err := a.language.downloads["pack"].err
				m, readErr := plugin.LoadManifest(installed)
				if err == nil || !strings.Contains(err.Error(), tt.reason) || readErr != nil || m.Name != "pack" || len(m.Languages) != 1 || m.Languages[0].Locale != "es" || a.Root.HasModalOverlay() || a.PluginManager.FindPlugin("pack") != old {
					t.Fatalf("invalid update: download=%v manifest=%+v read=%v", err, m, readErr)
				}
			}
			commit("pack", true, "es", "fr")
			download()
			dialog := func() *widgets.DialogWidget {
				t.Helper()
				if !a.Root.HasModalOverlay() {
					t.Fatalf("missing approval dialog; download error: %v", a.language.downloads["pack"].err)
				}
				return a.Root.TopOverlayWidget().(*ui.WidgetAdapter).W.(*widgets.DialogWidget)
			}
			dialog().Buttons[0].Handler() // Deny the new permission.
			if a.PluginManager.Registry().Find("pack").Enabled {
				t.Fatal("denied update was enabled")
			}
			download()
			if dialog().Buttons[1].Label != "&"+i18n.Text("general.enable") {
				t.Fatal("missing explicit enable action")
			}
			dialog().Buttons[1].Handler()
			if a.PluginManager.Registry().Find("pack").Permissions.EditorRead || dialog().Buttons[1].Label != i18n.Text("general.allowButton") {
				t.Fatal("enabling a denied update skipped permission approval")
			}
			dialog().Buttons[1].Handler()
			if a.Settings.Language.Locale != "es" || len(a.Settings.Language.Packs) != 2 || len(a.language.downloads) != 0 {
				t.Fatalf("retry did not install the new locale and preserve the old selection: %+v", a.Settings.Language)
			}
			running := a.PluginManager.FindPlugin("pack")
			a.pluginReload()
			if reloaded := a.PluginManager.FindPlugin("pack"); reloaded == nil || reloaded == running || !reloaded.Loaded() {
				t.Fatal("reload stayed blocked after the update finished")
			}
		})
	}
}

func nextPluginUpdateResult(t *testing.T, sim *term.SimScreen) *PluginUpdateResult {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case event := <-sim.EventQ():
			if result, ok := event.(*tcell.EventInterrupt).Data().(*PluginUpdateResult); ok {
				return result
			}
		case <-timeout:
			t.Fatal("update did not complete")
		}
	}
}

func TestLanguageDownloadWaitsForSamePluginUpdateAndApproval(t *testing.T) {
	dir := t.TempDir()
	a := buildTestApp(t, config.DefaultSettings())
	a.PluginManager = plugin.NewManager(filepath.Join(dir, "plugins"), filepath.Join(dir, "plugins.ttt.json"))
	a.PluginManager.LoadAll()
	t.Cleanup(a.PluginManager.Shutdown)
	a.PluginManager.Registry().AddOrUpdate("pack", "", "", "", "1", plugin.PermissionSet{})
	a.Settings.Language.Packs = []config.LanguagePackSetting{{Locale: "es", Plugin: "pack"}}
	a.WirePluginsPanel(NewPluginsPanel(a.PluginManager))
	a.PluginsPanel.SetAvailable([]plugin.RemoteRegistryEntry{{Name: "pack", Tags: []string{"language-pack", "fr"}}})
	sim := term.NewSimScreen()
	a.Screen = term.NewTcellScreenFrom(sim)

	a.PluginUpdateByName("pack")
	a.downloadLanguagePack("pack")
	if len(a.language.downloads) != 0 {
		t.Fatal("language download started during the ordinary update")
	}
	ordinary := nextPluginUpdateResult(t, sim)
	a.HandlePluginUpdateResult(ordinary)
	if a.Root.TopOverlayWidget().(*ui.WidgetAdapter).W.(*widgets.DialogWidget).Title != i18n.Text("plugins.updateFailed") {
		t.Fatal("ordinary failure did not show its own dialog")
	}
	a.DismissDialog()
	a.PendingPluginApprovals = []*plugin.Plugin{{Name: "pack"}}
	a.downloadLanguagePack("pack")
	if len(a.language.downloads) != 0 {
		t.Fatal("language download started during pending approval")
	}
	a.PendingPluginApprovals = nil
	a.downloadLanguagePack("pack")
	active := nextPluginUpdateResult(t, sim)
	a.PluginUpdateByName("pack")
	a.HandlePluginUpdateResult(ordinary)
	if !a.pluginTransfers.updating("pack") || a.language.downloads["pack"].err != nil || a.Root.HasModalOverlay() {
		t.Fatal("another update or a stale result took over the language download")
	}
	a.HandlePluginUpdateResult(active)
	if a.language.downloads["pack"].err == nil || a.Root.HasModalOverlay() {
		t.Fatal("language download failure did not stay in its row")
	}
}

func TestCloseTasksCancelsPluginTransfers(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	sim := term.NewSimScreen()
	a.Screen = term.NewTcellScreenFrom(sim)
	started := make(chan context.Context, 1)
	exited := make(chan struct{})
	a.pluginTransfers.run(a.Screen, func(ctx context.Context) any {
		started <- ctx
		<-ctx.Done()
		close(exited)
		return &pluginInstallResult{err: ctx.Err()}
	})
	ctx := <-started
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Minute {
		t.Fatal("plugin transfer has no bounded work deadline")
	}
	manager := plugin.NewManager(t.TempDir(), filepath.Join(t.TempDir(), "plugins.ttt.json"))
	a.pluginTransfers.startUpdate(a.Screen, manager.PrepareUpdate("pack"))
	a.language.startDownload("pack", "fr")
	a.CloseTasks()
	select {
	case <-exited:
	default:
		t.Fatal("transfer still running after shutdown")
	}
	if ctx.Err() != context.Canceled || a.pluginTransfers.updating("pack") || len(a.language.downloads) != 0 {
		t.Fatal("shutdown retained a plugin transfer")
	}
	a.handlePluginInstallResult(&pluginInstallResult{err: errors.New("late result")})
	a.PluginUpdateByName("pack")
	if a.Root.HasModalOverlay() || a.pluginTransfers.updating("pack") {
		t.Fatal("late result or new request applied after shutdown")
	}
}

func assertLanguageErrorVisible(t *testing.T, a *App, heading, cause string) {
	t.Helper()
	rect := ui.Rect{W: 76, H: 18}
	grid := new(render.Renderer).NextFrame(rect.W, rect.H)
	a.settingsView.adapter.SetRect(rect)
	a.settingsView.adapter.Render(ui.NewRenderSurface(grid, rect))
	var screen strings.Builder
	for _, row := range grid {
		for _, cell := range row {
			screen.WriteRune(cell.Ch)
		}
		screen.WriteByte('\n')
	}
	for _, want := range []string{heading, cause, "[Retry]"} {
		if !strings.Contains(screen.String(), want) {
			t.Fatalf("missing %q from Languages pane:\n%s", want, screen.String())
		}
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
