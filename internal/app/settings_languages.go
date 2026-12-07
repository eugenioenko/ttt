package app

import (
	"slices"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func (a *App) ShowLanguagesSettings() {
	a.ShowSettings()
	a.settingsView.showCategory(i18n.Text("settings.languagePacks"))
}

func (v *settingsView) showCategory(title string) {
	for i, category := range v.categories {
		if category.Title == title {
			v.tabbed.SetActive(i)
			return
		}
	}
}

func (v *settingsView) languagePacksPane() widgets.Widget {
	v.languages = widgets.NewVStackWidget()
	v.packButtons = make(map[string]*widgets.ButtonWidget)
	v.languages.MeasureGrow = true
	v.languages.Box.PaddingLeft, v.languages.Box.PaddingRight = 1, 1
	return widgets.NewScrollViewWidget(v.languages)
}

func (v *settingsView) packButton(id, label string, click func()) *widgets.ButtonWidget {
	button := v.packButtons[id]
	if button == nil {
		button = widgets.NewButtonWidget(widgets.ButtonConfig{Variant: widgets.ButtonBracket})
		v.packButtons[id] = button
	}
	button.SetLabel(label)
	button.Config.OnClick = click
	button.Disabled = click == nil
	return button
}

func (v *settingsView) refreshLanguageSelect() {
	settings := v.app.Settings
	items := languageItems(settings)
	draft := v.working.Language.Locale
	missing := draft != "" && !slices.ContainsFunc(items, func(item widgets.SelectItem) bool { return item.ID == draft })
	if !slices.Equal(items, v.languageSelect.Config.Items) {
		v.languageSelect.SetItems(items)
	}
	if settings.Language.Locale != v.baseline.Language.Locale || missing {
		v.working.Language.Locale = settings.Language.Locale
		v.baseline.Language.Locale = settings.Language.Locale
		selected := settings.Language.Locale
		if selected == "" {
			selected = "en"
		}
		v.languageSelect.SetSelectedID(selected)
	}
}

func (a *App) refreshLanguagePacksPane() {
	v := a.settingsView
	if v == nil || v.languages == nil {
		return
	}
	v.refreshLanguageSelect()
	if v.tabbed == nil || v.tabbed.Tabs.ActiveID() != i18n.Text("settings.languagePacks") {
		return
	}
	var rows []widgets.Widget
	addError := func(reason string) {
		detail := widgets.NewParagraphWidget(reason)
		detail.Style = term.StyleWarning
		rows = append(rows, detail)
	}
	switch {
	case a.language.registryErr != nil:
		banner := widgets.NewHStackWidget(widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("plugins.couldNotLoadRegistry"), Style: term.StyleWarning}), v.packButton("registry:retry", i18n.Text("settings.retryLanguage"), a.PluginRefreshRegistry))
		banner.FixedHeight = 1
		rows = append(rows, banner)
		addError(a.language.registryErr.Error())
	case a.language.registryLoading:
		rows = append(rows, widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("general.loading"), Style: term.StyleMuted}))
	case a.PluginsPanel == nil:
		rows = append(rows, widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("settings.languageDownloadsDisabled"), Style: term.StyleMuted}))
	}
	for _, pack := range a.languagePackRows() {
		rows = append(rows, v.languagePackControls(pack))
		if pack.Error != "" {
			addError(pack.Error)
		}
	}
	v.languages.Children = rows
	if v.adapter != nil {
		v.adapter.RebuildFocus()
	}
}

func (v *settingsView) languagePackControls(pack languagePackRow) widgets.Widget {
	a := v.app
	name := pack.Name
	if pack.Locale != "en" {
		name += " (" + pack.Locale + ")"
	}
	label := widgets.NewLabelWidget(widgets.LabelConfig{})
	row := widgets.NewHStackWidget(label)
	row.FixedHeight = 1
	status := i18n.Text("languageTools.available")
	primary := func(text string, action func()) {
		row.Children = append(row.Children, v.packButton(pack.Locale, text, action))
	}
	download := func() { a.downloadLanguagePack(pack.Plugin) }
	switch {
	case pack.Downloading:
		status = i18n.Text("settings.downloadingLanguage")
		primary(i18n.Text("settings.downloadLanguage"), nil)
	case pack.Error != "":
		status = i18n.Text("settings.languageDownloadFailed")
		primary(i18n.Text("settings.retryLanguage"), download)
	case pack.Installed:
		status = i18n.Text("plugins.installed")
		if pack.Locale == a.Settings.Language.Locale || (pack.Locale == "en" && a.Settings.Language.Locale == "") {
			status = i18n.Text("settings.selectedLanguage")
			primary(i18n.Text("settings.useLanguage"), nil)
		} else {
			primary(i18n.Text("settings.useLanguage"), func() { a.SetDisplayLanguage(pack.Locale) })
		}
		if a.canManageLanguagePlugin(pack.Plugin) {
			row.Children = append(row.Children, v.packButton("manage:"+pack.Locale, i18n.Text("settings.manageLanguage"), func() { a.manageLanguagePack(pack) }))
		} else if a.canRemoveCachedLanguages(pack.Plugin) {
			row.Children = append(row.Children, v.packButton("remove:"+pack.Locale, i18n.Text("general.uninstall"), func() { a.confirmRemoveCachedLanguages(pack.Plugin) }))
		}
	default:
		primary(i18n.Text("settings.downloadLanguage"), download)
	}
	label.Config.Text = name + "  ·  " + status
	return row
}

func (a *App) canManageLanguagePlugin(name string) bool {
	m := a.PluginManager
	return isPlainName(name) && m != nil && m.Registry() != nil && m.Registry().Find(name) != nil && !m.IsSystemPlugin(name)
}

func (a *App) canRemoveCachedLanguages(name string) bool {
	m := a.PluginManager
	return isPlainName(name) && m != nil && m.Registry() != nil && m.Registry().Find(name) == nil && m.FindPlugin(name) == nil && !m.IsSystemPlugin(name)
}

func (a *App) confirmRemoveCachedLanguages(name string) {
	a.ShowConfirmDialogEx(i18n.Text("plugins.confirmUninstall"), i18n.Format("settings.removeCachedLanguages", i18n.Args{"name": name}),
		[]string{i18n.Text("general.cancel"), i18n.Text("general.uninstall")}, []func(){a.DismissDialog, func() {
			a.DismissDialog()
			if a.canRemoveCachedLanguages(name) {
				a.uninstallPluginLanguages(name)
			}
		}})
}

func (a *App) manageLanguagePack(pack languagePackRow) {
	options := []widgets.SelectItem{{ID: "update", Label: i18n.Text("general.update")}, {ID: "uninstall", Label: i18n.Text("general.uninstall")}}
	a.ShowSelectDialog(pack.Name, options, func(action string) {
		switch action {
		case "update":
			a.PluginUpdateByName(pack.Plugin)
		case "uninstall":
			a.PluginUninstallByName(pack.Plugin)
		}
	}, nil)
}
