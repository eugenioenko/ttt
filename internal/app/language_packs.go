package app

import (
	"cmp"
	"slices"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/plugin"
)

type languagePackRow struct {
	Name, Locale, Plugin, Error string
	Installed, Downloading      bool
}

type languagePackDownload struct {
	locale string
	err    error
}

func (a *App) languagePackRows() []languagePackRow {
	rows := []languagePackRow{{Name: "English", Locale: "en", Installed: true}}
	seen := map[string]bool{"en": true}
	for _, pack := range a.Settings.Language.Packs {
		if !seen[pack.Locale] {
			rows = append(rows, languagePackRow{Name: pack.Name, Locale: pack.Locale, Plugin: pack.Plugin, Installed: true})
			seen[pack.Locale] = true
		}
	}
	if a.PluginsPanel != nil {
		for _, entry := range a.PluginsPanel.available {
			locale, name, ok := entry.LanguagePack()
			if !ok || seen[locale] {
				continue
			}
			row := languagePackRow{Name: name, Locale: locale, Plugin: entry.Name}
			if download, ok := a.language.downloads[entry.Name]; ok {
				if download.err != nil {
					row.Error = download.err.Error()
				} else {
					row.Downloading = true
				}
			}
			rows = append(rows, row)
			seen[locale] = true
		}
	}
	slices.SortFunc(rows[1:], func(a, b languagePackRow) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Locale, b.Locale))
	})
	return rows
}

func (a *App) requestLanguageRegistry() {
	if !a.language.registryRequested && a.PluginsPanel != nil {
		a.PluginRefreshRegistry()
	}
}

func (a *App) downloadLanguagePack(name string) {
	if a.PluginsPanel == nil || a.PluginsPanel.OnInstall == nil {
		return
	}
	for _, entry := range a.PluginsPanel.available {
		locale, _, ok := entry.LanguagePack()
		if entry.Name != name || !ok {
			continue
		}
		if slices.ContainsFunc(a.Settings.Language.Packs, func(pack config.LanguagePackSetting) bool { return pack.Locale == locale }) {
			return
		}
		if !a.canStartPluginUpdate(name) {
			return
		}
		a.language.startDownload(name, locale)
		a.refreshLanguagePacksPane()
		if a.isPluginInstalled(name) {
			a.startPluginUpdate(name)
		} else {
			a.PluginsPanel.OnInstall(entry.Repo, entry.Path, name)
		}
		return
	}
}

func (a *App) finishLanguagePackDownload(name string, err error) bool {
	active := a.language.finishDownload(name, err)
	if active {
		a.refreshLanguagePacksPane()
	}
	return active
}

func (a *App) requiredLanguagePackLocales(name string) []string {
	download, ok := a.language.downloads[name]
	if !ok || download.err != nil {
		return nil
	}
	locales := []string{download.locale}
	for _, pack := range a.Settings.Language.Packs {
		if pack.Plugin == name {
			locales = append(locales, pack.Locale)
		}
	}
	return locales
}

func (a *App) checkLanguagePackManifest(name string, p *plugin.Plugin) error {
	return p.Manifest.CheckLanguagePack(name, a.requiredLanguagePackLocales(name))
}

func (a *App) confirmEnableLanguagePack(name string) {
	cancel := func() {
		a.DismissDialog()
		a.finishLanguagePackDownload(name, nil)
	}
	dialog := a.ShowConfirmDialogEx(i18n.Text("settings.languagePacks"), i18n.Format("settings.enableLanguagePack", i18n.Args{"name": name}),
		[]string{i18n.Text("general.cancel"), i18n.Text("general.enable")}, []func(){cancel, func() {
			a.DismissDialog()
			a.PluginToggleByName(name, true)
		}})
	dialog.OnDismiss = cancel
}
