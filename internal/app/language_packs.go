package app

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/eugenioenko/ttt/internal/config"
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
	if !a.registryRequested && a.PluginsPanel != nil {
		a.PluginRefreshRegistry()
	}
}

func (a *App) downloadLanguagePack(name string) {
	if download, ok := a.language.downloads[name]; ok && download.err == nil {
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
		if a.language.downloads == nil {
			a.language.downloads = make(map[string]languagePackDownload)
		}
		a.language.downloads[name] = languagePackDownload{locale: locale}
		a.refreshLanguagePacksPane()
		if a.isPluginInstalled(name) {
			a.PluginUpdateByName(name)
		} else {
			a.PluginsPanel.OnInstall(entry.Repo, entry.Path, name)
		}
		return
	}
}

func (a *App) finishLanguagePackDownload(name string, err error) bool {
	download, ok := a.language.downloads[name]
	active := ok && download.err == nil
	if err == nil {
		delete(a.language.downloads, name)
	} else if active {
		download.err = err
		a.language.downloads[name] = download
	}
	if active {
		a.refreshLanguagePacksPane()
	}
	return active
}

func (a *App) checkLanguagePackManifest(name string, p *plugin.Plugin) error {
	download, ok := a.language.downloads[name]
	if !ok || download.err != nil {
		return nil
	}
	if p.Name != name || !slices.ContainsFunc(p.Manifest.Languages, func(lang plugin.Language) bool { return lang.Locale == download.locale }) {
		return fmt.Errorf("plugin %q does not provide the advertised language %q", p.Name, download.locale)
	}
	return nil
}
