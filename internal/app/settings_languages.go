package app

import (
	"slices"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/widgets"
)

const languagePaneWidth = 72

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
	v.languagePackSelect = widgets.NewSelectWidget(widgets.SelectConfig{
		Items: languageItemsFor(v.app.Settings.Language), Collapsible: true,
		OnSelect: v.app.SetDisplayLanguage,
	})
	label := widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("settings.displayLanguage")})
	label.FixedWidth = textwidth.String(label.Config.Text)
	selector := widgets.NewHStackWidget(label, v.languagePackSelect)
	selector.Gap = 2
	selector.FixedHeight = 1
	v.languageTable = widgets.NewTableWidget(widgets.TableConfig{
		Columns: []widgets.TableColumn{
			{Label: i18n.Text("languageTools.language"), MinWidth: 24},
			{Label: i18n.Text("settings.languageLocale"), Width: 10},
			{Width: 2 + max(textwidth.String(i18n.Text("settings.downloadLanguage")), textwidth.String(i18n.Text("plugins.installed"))), Align: "center", Clickable: true},
		},
		OnActivate: v.activateLanguagePack,
		OnCellClick: func(row, col int) {
			if col == 2 {
				v.activateLanguagePack(row)
			}
		},
		OnSelect: func(int) { v.refreshLanguageMessage() },
	})
	v.languageMessage = widgets.NewParagraphWidget("")
	v.languageMessage.Style = term.StyleMuted
	v.languageRegistry = widgets.NewVStackWidget()
	v.languages = widgets.NewVStackWidget(selector, widgets.NewDividerWidget(widgets.DividerConfig{}), v.languageTable)
	v.languages.Box.PaddingLeft, v.languages.Box.PaddingRight = 1, 1
	pane := widgets.NewBoxWidget(widgets.BoxModel{})
	pane.FixedWidth = languagePaneWidth
	pane.Child = v.languages
	return widgets.NewHStackWidget(pane)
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
	installed := languageItemsFor(settings.Language)
	if !slices.Equal(installed, v.languagePackSelect.Config.Items) {
		v.languagePackSelect.SetItems(installed)
	}
	selected := settings.Language.Locale
	if selected == "" {
		selected = "en"
	}
	v.languagePackSelect.SetSelectedID(selected)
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
	v.languageRegistry.Children = nil
	switch {
	case a.language.registryErr != nil:
		message := widgets.NewParagraphWidget(i18n.Text("plugins.couldNotLoadRegistry") + ": " + a.language.registryErr.Error())
		message.Style = term.StyleWarning
		retry := widgets.NewButtonWidget(widgets.ButtonConfig{Label: i18n.Text("settings.retryLanguage"), Variant: widgets.ButtonBracket, OnClick: a.PluginRefreshRegistry})
		v.languageRegistry.Children = []widgets.Widget{message, retry}
	case a.language.registryLoading:
		v.languageRegistry.Children = []widgets.Widget{widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("general.loading"), Style: term.StyleMuted})}
	case a.PluginsPanel == nil:
		v.languageRegistry.Children = []widgets.Widget{widgets.NewLabelWidget(widgets.LabelConfig{Text: i18n.Text("settings.languageDownloadsDisabled"), Style: term.StyleMuted})}
	}
	selected := ""
	if i := v.languageTable.SelectedIndex(); i < len(v.languageRows) {
		selected = v.languageRows[i].Locale
	}
	v.languageRows = a.languagePackRows()[1:]
	v.languageTable.Config.Rows = nil
	v.languageTable.Config.RowStyles = nil
	for _, pack := range v.languageRows {
		action := "[" + i18n.Text("settings.downloadLanguage") + "]"
		style := term.StyleDefault
		if pack.Installed {
			action = i18n.Text("plugins.installed")
			style = term.StyleMuted
		}
		v.languageTable.Config.Rows = append(v.languageTable.Config.Rows, []string{pack.Name, pack.Locale, action})
		v.languageTable.Config.RowStyles = append(v.languageTable.Config.RowStyles, style)
	}
	v.languageTable.SetSelectedIndex(max(0, slices.IndexFunc(v.languageRows, func(pack languagePackRow) bool { return pack.Locale == selected })))
	v.languages.Children = slices.Clone(v.languages.Children[:2])
	if len(v.languageRegistry.Children) > 0 {
		v.languages.Children = append(v.languages.Children, v.languageRegistry)
	}
	v.languages.Children = append(v.languages.Children, v.languageTable)
	v.refreshLanguageMessage()
	if v.adapter != nil {
		v.adapter.RebuildFocus()
	}
}

func (v *settingsView) refreshLanguageMessage() {
	message := ""
	if row := v.languageTable.SelectedIndex(); row >= 0 && row < len(v.languageRows) {
		pack := v.languageRows[row]
		if pack.Downloading {
			message = i18n.Text("settings.downloadingLanguage")
		} else {
			message = pack.Error
		}
	}
	if last := len(v.languages.Children) - 1; last >= 0 && v.languages.Children[last] == v.languageMessage {
		v.languages.Children = v.languages.Children[:last]
	}
	v.languageMessage = widgets.NewParagraphWidget(message)
	v.languageMessage.Style = term.StyleMuted
	if message != "" {
		v.languages.Children = append(v.languages.Children, v.languageMessage)
	}
}

func (v *settingsView) activateLanguagePack(row int) {
	if row < 0 || row >= len(v.languageRows) {
		return
	}
	pack := v.languageRows[row]
	if pack.Downloading || pack.Installed {
		return
	}
	v.app.downloadLanguagePack(pack.Plugin)
}
