package app

import (
	"cmp"
	"errors"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
)

type languagePackRow struct {
	Name, Locale, Plugin   string
	Installed, Downloading bool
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
			_, row.Downloading = a.language.downloads[entry.Name]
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
	if !a.registryRequested && a.PluginsPanel != nil {
		a.PluginRefreshRegistry()
	}
}

func (a *App) downloadLanguagePack(name string) {
	if _, active := a.language.downloads[name]; active {
		return
	}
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
		if a.isPluginInstalled(name) {
			a.StatusError(i18n.Text("settings.languageAlreadyInstalled"))
			return
		}
		if a.language.downloads == nil {
			a.language.downloads = make(map[string]string)
		}
		a.language.downloads[name] = locale
		a.refreshLanguagePacksPane()
		a.PluginsPanel.OnInstall(entry.Repo, entry.Path, name)
		return
	}
}

func (a *App) finishLanguagePackDownload(name string, err error) bool {
	if _, active := a.language.downloads[name]; !active {
		return false
	}
	delete(a.language.downloads, name)
	if err != nil {
		a.StatusError(err.Error())
	}
	a.refreshLanguagePacksPane()
	return true
}

func (a *App) checkLanguagePackManifest(name string, p *plugin.Plugin) error {
	locale, ok := a.language.downloads[name]
	if !ok {
		return nil
	}
	if p == nil || p.Name != name || !slices.ContainsFunc(p.Manifest.Languages, func(lang plugin.Language) bool { return lang.Locale == locale }) {
		return errors.New(i18n.Format("settings.languageManifestMismatch", i18n.Args{"name": name, "locale": locale}))
	}
	return nil
}
