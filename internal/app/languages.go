package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/plugin"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

// Text tables are initialized after the catalog loads and before the UI is built.
func initText() {
	initMenuText()
	initHelpText()
	initStyleText()
	initWelcomeText()
	initWelcomeViewText()
	ui.InitText()
}

func loadDisplayLanguage(settings config.LanguageSettings) (string, error) {
	i18n.SetCatalog(nil)
	locale, err := i18n.NormalizeLocale(settings.Locale)
	if err != nil {
		return "en", err
	}
	if locale == "en" {
		return locale, nil
	}
	for _, pack := range settings.Packs {
		if pack.Locale != locale {
			continue
		}
		data, source, err := readLanguageFiles(pack)
		if err != nil {
			return "en", err
		}
		catalog, err := i18n.ParseCatalog(data, source)
		if err != nil {
			return "en", err
		}
		i18n.SetCatalog(catalog)
		return locale, nil
	}
	return "en", fmt.Errorf("display language %q is not installed", locale)
}

func languageFilePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(config.UserConfigDir(), path)
}

func readLanguageFiles(pack config.LanguagePackSetting) ([]byte, []byte, error) {
	data, err := plugin.ReadLanguageData(languageFilePath(pack.Path))
	if err != nil {
		return nil, nil, err
	}
	var source []byte
	if pack.SourceCommit != "" {
		source, err = plugin.ReadLanguageSource(config.UserConfigDir(), pack.SourceCommit)
	} else if pack.Source != "" {
		source, err = plugin.ReadLanguageData(languageFilePath(pack.Source))
	}
	return data, source, err
}

func languageItemsFor(settings config.LanguageSettings) []widgets.SelectItem {
	items := []widgets.SelectItem{{ID: "en", Label: "English"}}
	seen := map[string]bool{"en": true}
	for _, pack := range settings.Packs {
		if !seen[pack.Locale] {
			items = append(items, widgets.SelectItem{ID: pack.Locale, Label: pack.Name + " (" + pack.Locale + ")"})
			seen[pack.Locale] = true
		}
	}
	slices.SortFunc(items[1:], func(a, b widgets.SelectItem) int {
		if a.Label < b.Label {
			return -1
		}
		if a.Label > b.Label {
			return 1
		}
		return 0
	})
	return items
}

const moreLanguagesID = "download-more-languages"

func languageItems(s *config.Settings) []widgets.SelectItem {
	return append(languageItemsFor(s.Language), widgets.SelectItem{ID: moreLanguagesID, Label: i18n.Text("settings.downloadMoreLanguages")})
}

func (a *App) ShowDisplayLanguagePicker() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.showSelectDialog(i18n.Text("settings.displayLanguage"), languageItems(a.Settings), a.Settings.Language.Locale, func(id string) {
		if id == moreLanguagesID {
			a.ShowLanguagesSettings()
			return
		}
		a.SetDisplayLanguage(id)
	}, nil)
}

func (a *App) SetDisplayLanguage(locale string) {
	normalized, err := i18n.NormalizeLocale(locale)
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	s := *a.Settings
	s.Language.Locale = normalized
	if err := a.saveSettings(s); err != nil {
		a.StatusError(err.Error())
		return
	}
	a.ApplySettings(s)
	if v := a.settingsView; v != nil {
		v.working.Language.Locale = normalized
		v.baseline.Language.Locale = normalized
		v.languageSelect.SetSelectedID(normalized)
		v.languagePackSelect.SetSelectedID(normalized)
	}
}

func languageCachePath(name, locale string) string {
	return filepath.Join("languages", "plugins", name, locale+".json")
}

func (a *App) installPluginLanguages(p *plugin.Plugin) {
	if err := a.checkLanguagePackManifest(p.Name, p); err != nil {
		a.finishLanguagePackDownload(p.Name, err)
		return
	}
	if len(p.Manifest.Languages) == 0 && !slices.ContainsFunc(a.Settings.Language.Packs, func(pack config.LanguagePackSetting) bool { return pack.Plugin == p.Name }) {
		return
	}
	err := a.copyPluginLanguages(p)
	if err != nil {
		a.LogOutput("error", "languages", fmt.Sprintf("install languages from %s: %v", p.Name, err))
		err = errors.New(i18n.Format("settings.languageSetupFailed", i18n.Args{"error": err.Error()}))
	}
	if !a.finishLanguagePackDownload(p.Name, err) && err == nil {
		a.refreshLanguagePacksPane()
	}
}

func (a *App) copyPluginLanguages(p *plugin.Plugin) error {
	if !isPlainName(p.Name) {
		return errInvalidPluginName
	}
	kept := slices.DeleteFunc(slices.Clone(a.Settings.Language.Packs), func(pack config.LanguagePackSetting) bool { return pack.Plugin == p.Name })
	files := make(map[string][]byte)
	var contributed []config.LanguagePackSetting
	seen := make(map[string]bool)
	cacheMissing := false
	for _, language := range p.Manifest.Languages {
		locale, err := i18n.NormalizeLocale(language.Locale)
		if err != nil || locale != language.Locale || locale == "en" || language.Name == "" || seen[locale] {
			return fmt.Errorf("invalid language contribution %q", language.Locale)
		}
		seen[locale] = true
		for _, existing := range kept {
			if existing.Locale == language.Locale {
				return fmt.Errorf("locale %s is already provided by %s", language.Locale, existing.Plugin)
			}
		}
		path, err := p.LanguageFile(language.Path)
		if err != nil {
			return err
		}
		data, err := plugin.ReadLanguageData(path)
		if err != nil {
			return err
		}
		var source []byte
		if language.SourceCommit != "" {
			source, err = plugin.ReadLanguageSource(config.UserConfigDir(), language.SourceCommit)
			if err != nil {
				return err
			}
		}
		if _, err := i18n.ParseCatalog(data, source); err != nil {
			return err
		}
		digest := sha256.New()
		digest.Write(data)
		digest.Write([]byte{0})
		digest.Write(source)
		metadata, err := json.Marshal(language)
		if err != nil {
			return err
		}
		digest.Write(metadata)
		pack := config.LanguagePackSetting{
			Locale: language.Locale, Name: language.Name, Path: languageCachePath(p.Name, language.Locale),
			TTTVersion: language.TTTVersion, SourceCommit: language.SourceCommit, Plugin: p.Name, Repo: p.Repo, RepoPath: p.RepoPath,
			BundleHash: hex.EncodeToString(digest.Sum(nil)),
		}
		cacheReady := false
		for _, installed := range a.Settings.Language.Packs {
			if installed.Plugin == p.Name && installed.Locale == pack.Locale && installed.BundleHash == pack.BundleHash && installed.Repo == pack.Repo && installed.RepoPath == pack.RepoPath {
				if cached, cachedSource, err := readLanguageFiles(installed); err == nil {
					if _, err := i18n.ParseCatalog(cached, cachedSource); err == nil {
						pack, data = installed, cached
						cacheReady = true
					}
				}
			}
		}
		cacheMissing = cacheMissing || !cacheReady
		files[language.Locale+".json"] = data
		contributed = append(contributed, pack)
	}
	next := append(kept, contributed...)
	if !cacheMissing && reflect.DeepEqual(next, a.Settings.Language.Packs) {
		return nil
	}
	return commitPluginContributionFiles("languages", p.Name, files, func() error { return a.saveLanguagePacks(next) })
}

func (a *App) uninstallPluginLanguages(name string) {
	if !isPlainName(name) {
		return
	}
	next := slices.DeleteFunc(slices.Clone(a.Settings.Language.Packs), func(pack config.LanguagePackSetting) bool { return pack.Plugin == name })
	var save func() error
	if len(next) != len(a.Settings.Language.Packs) {
		save = func() error { return a.saveLanguagePacks(next) }
	}
	if err := commitPluginContributionFiles("languages", name, nil, save); err != nil {
		a.StatusError(err.Error())
	}
	a.refreshLanguagePacksPane()
}

func (a *App) saveLanguagePacks(packs []config.LanguagePackSetting) error {
	next := *a.Settings
	selected := func(pack config.LanguagePackSetting) bool { return pack.Locale == next.Language.Locale }
	removed := slices.ContainsFunc(next.Language.Packs, selected) && !slices.ContainsFunc(packs, selected)
	next.Language.Packs = packs
	if removed {
		next.Language.Locale = "en"
	}
	if err := a.saveSettings(next); err != nil {
		return err
	}
	if removed {
		a.ApplySettings(next)
	} else {
		a.Settings.Language = next.Language
	}
	return nil
}
