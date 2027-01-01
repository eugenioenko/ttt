package app

import (
	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func (a *App) SaveAndApplySettings() bool {
	a.ApplySettings(*a.Settings)
	return a.persistSettings()
}

func (a *App) persistSettings() bool {
	if err := a.saveSettings(*a.Settings); err != nil {
		a.StatusWarn(i18n.Format("settings.saveFailed", i18n.Args{"error": err.Error()}))
		return false
	}
	return true
}

func (a *App) ToggleExplorerShowHiddenFiles() {
	a.Settings.Explorer.ShowHidden = !a.Settings.Explorer.ShowHidden
	a.SaveAndApplySettings()
}

func (a *App) ToggleExplorerShowGitIgnoredFiles() {
	a.Settings.Explorer.ShowGitIgnored = !a.Settings.Explorer.ShowGitIgnored
	a.SaveAndApplySettings()
}

func (a *App) ToggleExplorerCompactFolders() {
	a.Settings.Explorer.CompactFolders = !a.Settings.Explorer.CompactFolders
	a.SaveAndApplySettings()
}

func (a *App) ToggleExplorerAutoReveal() {
	a.Settings.Explorer.AutoReveal = !a.Settings.Explorer.AutoReveal
	a.SaveAndApplySettings()
}

func (a *App) ToggleExplorerGitStatusColors() {
	a.Settings.Explorer.GitStatusColors = !a.Settings.Explorer.GitStatusColors
	a.SaveAndApplySettings()
}

func (a *App) ToggleExplorerDimStagedGitColors() {
	a.Settings.Explorer.DimStagedGitColors = !a.Settings.Explorer.DimStagedGitColors
	a.SaveAndApplySettings()
}

func (a *App) ToggleLineNumbers() {
	a.Settings.Editor.LineNumbers = !a.Settings.Editor.LineNumbers
	a.SaveAndApplySettings()
}

func (a *App) ToggleIndentGuides() {
	a.Settings.Editor.IndentGuides = !a.Settings.Editor.IndentGuides
	a.SaveAndApplySettings()
}

func (a *App) ToggleHighlightFirstIndentGuide() {
	next := !a.Settings.Editor.IsHighlightFirstIndentGuideEnabled()
	a.Settings.Editor.HighlightFirstIndentGuide = &next
	a.SaveAndApplySettings()
}

func (a *App) ToggleWordWrap() {
	a.Settings.Editor.WordWrap = !a.Settings.Editor.WordWrap
	a.SaveAndApplySettings()
}

func (a *App) UseSplitDiffByDefault() {
	a.Settings.Editor.DiffMode = config.DiffModeSplit
	a.SaveAndApplySettings()
}

func (a *App) UseUnifiedDiffByDefault() {
	a.Settings.Editor.DiffMode = config.DiffModeUnified
	a.SaveAndApplySettings()
}

func (a *App) UseChangesOnlyDiffByDefault() {
	a.Settings.Editor.DiffContext = config.DiffContextChanges
	a.SaveAndApplySettings()
}

func (a *App) UseFullFileDiffByDefault() {
	a.Settings.Editor.DiffContext = config.DiffContextFull
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffWordWrapDefault() {
	a.Settings.Editor.DiffWordWrap = !a.Settings.Editor.DiffWordWrap
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffHighContrast() {
	a.Settings.Editor.DiffHighContrast = !a.Settings.Editor.DiffHighContrast
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffSigns() {
	a.Settings.Editor.DiffSigns = !a.Settings.Editor.DiffSigns
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffSignsColor() {
	a.Settings.Editor.DiffSignsColor = !a.Settings.Editor.DiffSignsColor
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffGutterHighlight() {
	a.Settings.Editor.DiffGutterHighlight = !a.Settings.Editor.DiffGutterHighlight
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffColorGutterNumbers() {
	a.Settings.Editor.DiffColorGutterNumbers = !a.Settings.Editor.DiffColorGutterNumbers
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffCollapsedEmphasis() {
	a.Settings.Editor.DiffCollapsedEmphasis = !a.Settings.Editor.DiffCollapsedEmphasis
	a.SaveAndApplySettings()
}

func (a *App) ToggleDiffScrollbarGitMarks() {
	a.Settings.Editor.DiffScrollbarGitMarks = !a.Settings.Editor.DiffScrollbarGitMarks
	a.SaveAndApplySettings()
}

func (a *App) UseTreeGitFileView() {
	a.Settings.Git.FileView = config.GitFileViewTree
	a.SaveAndApplySettings()
}

func (a *App) UseListGitFileView() {
	a.Settings.Git.FileView = config.GitFileViewList
	a.SaveAndApplySettings()
}

func (a *App) ToggleFileIcons() {
	a.Settings.Appearance.Icons = toggledIconMode(a.Settings.Appearance.Icons)
	a.SaveAndApplySettings()
}

func toggledIconMode(mode string) string {
	if mode == config.IconsNone {
		return config.IconsNerdFont
	}
	return config.IconsNone
}

func (a *App) ExpandAllGitFiles() {
	if detail := a.EditorGroup.ActiveCommitDetailWidget(); detail != nil {
		detail.ExpandAllFiles()
		return
	}
	if a.Sidebar.ActivePanel == "changes" {
		a.Changes.ExpandAll()
	}
}

func (a *App) CollapseAllGitFiles() {
	if detail := a.EditorGroup.ActiveCommitDetailWidget(); detail != nil {
		detail.CollapseAllFiles()
		return
	}
	if a.Sidebar.ActivePanel == "changes" {
		a.Changes.CollapseAll()
	}
}

func (a *App) ExpandAllChangesFiles() {
	if a.Changes != nil {
		a.Changes.ExpandAll()
	}
}

func (a *App) CollapseAllChangesFiles() {
	if a.Changes != nil {
		a.Changes.CollapseAll()
	}
}

func (a *App) ExpandAllCommitDetailFiles() {
	if detail := a.EditorGroup.ActiveCommitDetailWidget(); detail != nil {
		detail.ExpandAllFiles()
	}
}

func (a *App) CollapseAllCommitDetailFiles() {
	if detail := a.EditorGroup.ActiveCommitDetailWidget(); detail != nil {
		detail.CollapseAllFiles()
	}
}

func (a *App) ToggleAutoDedent() {
	enabled := !a.Settings.Editor.IsAutoDedentEnabled()
	a.Settings.Editor.AutoDedent = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleAutoIndent() {
	enabled := !a.Settings.Editor.IsAutoIndentEnabled()
	a.Settings.Editor.AutoIndent = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleShowTrailingNewline() {
	enabled := !a.Settings.Editor.IsShowTrailingNewlineEnabled()
	a.Settings.Editor.ShowTrailingNewline = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleSyntaxHighlight() {
	enabled := !a.Settings.Editor.IsSyntaxHighlightEnabled()
	a.Settings.Editor.SyntaxHighlight = &enabled
	if a.SaveAndApplySettings() {
		a.StatusNotify(i18n.Text("status.restartToApplySyntaxHighlightChanges"))
	}
}

func (a *App) ToggleBracketPairColorization() {
	a.Settings.Editor.BracketPairColorization = !a.Settings.Editor.BracketPairColorization
	a.SaveAndApplySettings()
}

func (a *App) ToggleTransparentBackground() {
	a.Settings.Editor.TransparentBackground = !a.Settings.Editor.TransparentBackground
	a.SaveAndApplySettings()
}

func (a *App) ToggleAnimations() {
	a.Settings.Appearance.Animations = boolPtr(!a.Settings.Appearance.IsAnimationsEnabled())
	a.SaveAndApplySettings()
}

func (a *App) ToggleLSP() {
	enabled := !a.Settings.LSP.IsEnabled()
	a.Settings.LSP.Enabled = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleLSPHover() {
	enabled := !a.Settings.LSP.IsHoverEnabled()
	a.Settings.LSP.Hover = &enabled
	if !enabled {
		a.DismissHover()
	}
	a.SaveAndApplySettings()
}

func (a *App) ToggleLSPInlayHints() {
	enabled := !a.activeInlayHintsEnabled()
	a.Settings.LSP.InlayHints = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleLSPCodeLens() {
	enabled := !a.Settings.LSP.IsCodeLensEnabled()
	a.Settings.LSP.CodeLens = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleLSPSemanticTokens() {
	a.Settings.LSP.SemanticTokens = boolPtr(!a.Settings.LSP.IsSemanticTokensEnabled())
	a.SaveAndApplySettings()
}

func (a *App) ToggleInlineBlame() {
	a.Settings.Editor.InlineBlame = !a.Settings.Editor.InlineBlame
	a.SaveAndApplySettings()
}

func (a *App) ToggleGitGutter() {
	enabled := !a.Settings.Editor.IsGitGutterEnabled()
	a.Settings.Editor.GitGutter = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleScrollbarGitMarks() {
	enabled := !a.Settings.Editor.IsScrollbarGitMarksEnabled()
	a.Settings.Editor.ScrollbarGitMarks = &enabled
	a.SaveAndApplySettings()
}

func (a *App) ToggleTerminalForwardShortcuts() {
	enabled := !a.Root.ForwardShortcuts
	a.Settings.Terminal.ForwardShortcuts = enabled
	a.SaveAndApplySettings()
	// Ctrl+F6 can leave a session override that matches neither the old nor the new saved value.
	a.Root.SetForwardShortcuts(enabled)
}

func (a *App) SetGutterStyle(style string) {
	a.Settings.Editor.GutterStyle = style
	a.SaveAndApplySettings()
}

// Display labels for the gutter and border style values in config.
var styleLabels map[string]string

func initStyleText() {
	styleLabels = map[string]string{
		"minimal":    i18n.Text("options.minimal"),
		"compact":    i18n.Text("options.compact"),
		"extended":   i18n.Text("options.extended"),
		"default":    i18n.Text("options.default"),
		"rounded":    i18n.Text("options.rounded"),
		"sharp":      i18n.Text("options.sharp"),
		"double":     i18n.Text("options.double"),
		"bold":       i18n.Text("options.bold"),
		"ascii":      i18n.Text("options.aSCII"),
		"none":       i18n.Text("options.none"),
		"hidden":     i18n.Text("options.hidden"),
		"auto-hide":  i18n.Text("options.autoHide"),
		"background": i18n.Text("options.background"),
		"invert":     i18n.Text("options.invert"),
	}
}

func selectionStyleItems() []widgets.SelectItem {
	items := make([]widgets.SelectItem, 0, len(config.SelectionStyles))
	for _, id := range config.SelectionStyles {
		items = append(items, widgets.SelectItem{ID: id, Label: styleLabels[id]})
	}
	return items
}

func tabBarStyleItems() []widgets.SelectItem {
	items := make([]widgets.SelectItem, 0, len(config.TabBarStyles))
	for _, id := range config.TabBarStyles {
		items = append(items, widgets.SelectItem{ID: id, Label: styleLabels[id]})
	}
	return items
}

func gutterStyleItems() []widgets.SelectItem {
	items := make([]widgets.SelectItem, 0, len(config.GutterStyles))
	for _, id := range config.GutterStyles {
		items = append(items, widgets.SelectItem{ID: id, Label: styleLabels[id]})
	}
	return items
}

func borderStyleItems() []widgets.SelectItem {
	items := make([]widgets.SelectItem, 0, len(config.BorderStyles))
	for _, id := range config.BorderStyles {
		// "theme" is accepted in settings.json but behaves identically to
		// "default", so it is not offered as a separate choice.
		if id == "theme" {
			continue
		}
		items = append(items, widgets.SelectItem{ID: id, Label: styleLabels[id]})
	}
	return items
}

func wordWrapBreakItems() []widgets.SelectItem {
	return []widgets.SelectItem{
		{ID: config.WordWrapBreakWord, Label: i18n.Text("settings.wordWrapBreakWord")},
		{ID: config.WordWrapBreakCharacter, Label: i18n.Text("settings.wordWrapBreakCharacter")},
	}
}

func whitespaceItems() []widgets.SelectItem {
	return []widgets.SelectItem{
		{ID: config.WhitespaceOff, Label: i18n.Text("settings.whitespaceOff")},
		{ID: config.WhitespaceBoundary, Label: i18n.Text("settings.whitespaceBoundary")},
		{ID: config.WhitespaceSelection, Label: i18n.Text("settings.whitespaceSelection")},
		{ID: config.WhitespaceTrailing, Label: i18n.Text("settings.whitespaceTrailing")},
		{ID: config.WhitespaceAll, Label: i18n.Text("settings.whitespaceAll")},
	}
}

func diffModeItems() []widgets.SelectItem {
	return []widgets.SelectItem{
		{ID: config.DiffModeSplit, Label: i18n.Text("menu.split")},
		{ID: config.DiffModeUnified, Label: i18n.Text("menu.unified")},
	}
}

func diffContextItems() []widgets.SelectItem {
	return []widgets.SelectItem{
		{ID: config.DiffContextChanges, Label: i18n.Text("menu.changesOnly")},
		{ID: config.DiffContextFull, Label: i18n.Text("menu.fullFile")},
	}
}

func (a *App) ShowGutterStylePicker() {
	a.ShowSelectDialog(i18n.Text("options.gutterStyle"), gutterStyleItems(), func(id string) {
		a.SetGutterStyle(id)
	}, nil)
}

func (a *App) ShowTabBarStylePicker() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.ShowSelectDialog(i18n.Text("settings.tabBarStyle"), tabBarStyleItems(), a.SetTabBarStyle, nil)
}

func (a *App) SetTabBarStyle(style string) {
	a.Settings.Editor.TabBarStyle = style
	a.SaveAndApplySettings()
}

func (a *App) ShowSidebarTabStylePicker() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.showSelectDialog(i18n.Text("menu.sidebarTabStyle"), sidebarTabStyleItems(), a.Settings.Sidebar.TabStyle, a.SetSidebarTabStyle, nil)
}

func (a *App) SetSidebarTabStyle(style string) {
	a.Settings.Sidebar.TabStyle = style
	a.SaveAndApplySettings()
}

func (a *App) SetBorderStyle(style string) {
	a.Settings.Editor.BorderStyle = style
	a.SaveAndApplySettings()
}

func (a *App) ApplyBorderStyle() { a.applyBorderStyle(nil) }

// themeBorders, when non-nil, is the border set already resolved from the
// current theme, so the theme need not be reloaded from disk.
func (a *App) applyBorderStyle(themeBorders *term.BorderSet) {
	style := a.Settings.Editor.BorderStyle
	switch style {
	case "default", "theme", "":
		// Fall back to the theme's border set. Rebuilding it here (rather than
		// relying on whatever is currently in a.Borders) is what makes switching
		// from an explicit style back to "default" actually take effect.
		if themeBorders != nil {
			*a.Borders = *themeBorders
		} else if a.Settings.Theme != "" {
			if theme, err := config.LoadTheme(a.Settings.Theme); err == nil {
				*a.Borders = BuildBorderSet(theme.Borders)
			}
		}
	case "rounded":
		*a.Borders = term.RoundedBorderSet()
	case "sharp":
		*a.Borders = term.SingleBorderSet()
	case "double":
		*a.Borders = term.DoubleBorderSet()
	case "bold":
		*a.Borders = term.BoldBorderSet()
	case "ascii":
		*a.Borders = term.AsciiBorderSet()
	case "none":
		*a.Borders = term.NoneBorderSet()
	}
}

func (a *App) ShowBorderStylePicker() {
	a.ShowSelectDialog(i18n.Text("options.borderStyle"), borderStyleItems(), func(id string) {
		a.SetBorderStyle(id)
	}, nil)
}

func (a *App) SetEditorSelectionStyle(style string) {
	a.Settings.Editor.SelectionStyle = style
	a.SaveAndApplySettings()
}

func (a *App) SetTerminalSelectionStyle(style string) {
	a.Settings.Terminal.SelectionStyle = style
	a.SaveAndApplySettings()
}

func (a *App) ShowEditorSelectionStylePicker() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.ShowSelectDialog(i18n.Text("options.editorSelectionStyle"), selectionStyleItems(), func(id string) {
		a.SetEditorSelectionStyle(id)
	}, nil)
}

func (a *App) ShowTerminalSelectionStylePicker() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.ShowSelectDialog(i18n.Text("options.terminalSelectionStyle"), selectionStyleItems(), func(id string) {
		a.SetTerminalSelectionStyle(id)
	}, nil)
}

func (a *App) ShowDiffViewModePicker() {
	a.ShowSelectDialog(i18n.Text("options.diffViewMode"), diffModeItems(), func(id string) {
		if id == config.DiffModeUnified {
			a.UseUnifiedDiffByDefault()
			return
		}
		a.UseSplitDiffByDefault()
	}, nil)
}

func (a *App) ShowDiffContextPicker() {
	a.ShowSelectDialog(i18n.Text("options.diffContext"), diffContextItems(), func(id string) {
		if id == config.DiffContextFull {
			a.UseFullFileDiffByDefault()
			return
		}
		a.UseChangesOnlyDiffByDefault()
	}, nil)
}

func (a *App) BuildOptionsMenu() []ui.ContextMenuItem {
	lineNumbersChecked := ui.MenuUnchecked
	if a.Settings.Editor.LineNumbers {
		lineNumbersChecked = ui.MenuChecked
	}

	wordWrapChecked := ui.MenuUnchecked
	if a.Settings.Editor.WordWrap {
		wordWrapChecked = ui.MenuChecked
	}

	indentGuidesChecked := menuChecked(a.Settings.Editor.IndentGuides)

	bracketColorChecked := ui.MenuUnchecked
	if a.Settings.Editor.BracketPairColorization {
		bracketColorChecked = ui.MenuChecked
	}

	autoIndentChecked := ui.MenuUnchecked
	if a.Settings.Editor.IsAutoIndentEnabled() {
		autoIndentChecked = ui.MenuChecked
	}

	autoDedentChecked := ui.MenuUnchecked
	if a.Settings.Editor.IsAutoDedentEnabled() {
		autoDedentChecked = ui.MenuChecked
	}

	lspChecked := ui.MenuUnchecked
	if a.Settings.LSP.IsEnabled() {
		lspChecked = ui.MenuChecked
	}

	gitGutterChecked := ui.MenuUnchecked
	if a.Settings.Editor.IsGitGutterEnabled() {
		gitGutterChecked = ui.MenuChecked
	}

	syntaxChecked := ui.MenuUnchecked
	if a.Settings.Editor.IsSyntaxHighlightEnabled() {
		syntaxChecked = ui.MenuChecked
	}

	menuBarChecked := ui.MenuUnchecked
	if a.Settings.Editor.IsMenuBarVisible() {
		menuBarChecked = ui.MenuChecked
	}

	transparentBgChecked := ui.MenuUnchecked
	if a.Settings.Editor.TransparentBackground {
		transparentBgChecked = ui.MenuChecked
	}

	fontIconsChecked := menuChecked(a.Settings.Appearance.Icons == config.IconsNerdFont)

	items := []ui.ContextMenuItem{
		{Label: i18n.Text("menu.appearance"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("menu.fontIcons"), Command: "options.toggleFontIcons", Checked: fontIconsChecked},
			{Label: i18n.Text("menu.menuBar"), Command: menuBarToggleCommand, Checked: menuBarChecked},
			{Label: i18n.Text("menu.transparentBG"), Command: "options.toggleTransparentBackground", Checked: transparentBgChecked},
			{Label: i18n.Text("menu.animations"), Command: "options.toggleAnimations", Checked: menuChecked(a.Settings.Appearance.IsAnimationsEnabled())},
			ui.MenuSep(),
			{Label: i18n.Text("menu.gutterStyle"), Command: "options.gutterStyle"},
			{Label: i18n.Text("menu.tabBarStyle"), Command: "options.tabBarStyle"},
			{Label: i18n.Text("menu.borderStyle"), Command: "options.borderStyle"},
			{Label: i18n.Text("menu.sidebarTabStyle"), Command: "options.sidebarTabStyle"},
		}},
		{Label: i18n.Text("menu.editor"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("menu.wordWrap"), Command: "options.toggleWordWrap", Checked: wordWrapChecked},
			{Label: i18n.Text("menu.lineNumbers"), Command: "options.toggleLineNumbers", Checked: lineNumbersChecked},
			{Label: i18n.Text("menu.indentGuides"), Command: "options.toggleIndentGuides", Checked: indentGuidesChecked},
			{Label: i18n.Text("menu.highlightFirstIndentGuide"), Command: "options.toggleHighlightFirstIndentGuide", Checked: menuChecked(a.Settings.Editor.IsHighlightFirstIndentGuideEnabled())},
			{Label: i18n.Text("menu.syntaxHighlight"), Command: "options.toggleSyntaxHighlight", Checked: syntaxChecked},
			{Label: i18n.Text("menu.bracketColors"), Command: "options.toggleBracketColors", Checked: bracketColorChecked},
			ui.MenuSep(),
			{Label: i18n.Text("menu.autoIndent"), Command: "options.toggleAutoIndent", Checked: autoIndentChecked},
			{Label: i18n.Text("menu.autoDedent"), Command: "options.toggleAutoDedent", Checked: autoDedentChecked},
			ui.MenuSep(),
			{Label: i18n.Text("menu.indentation"), Command: "options.indentation"},
			ui.MenuSep(),
			{Label: i18n.Text("menu.gitGutter"), Command: "options.toggleGitGutter", Checked: gitGutterChecked},
			{Label: i18n.Text("menu.scrollbarGitMarks"), Command: "options.toggleScrollbarGitMarks", Checked: menuChecked(a.Settings.Editor.IsScrollbarGitMarksEnabled())},
			{Label: i18n.Text("menu.inlineBlame"), Command: "options.toggleInlineBlame", Checked: menuChecked(a.Settings.Editor.InlineBlame)},
		}},
		{Label: i18n.Text("settings.explorer"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("menu.showHiddenFiles"), Command: "options.toggleExplorerShowHiddenFiles", Checked: menuChecked(a.Settings.Explorer.ShowHidden)},
			{Label: i18n.Text("menu.showGitIgnoredFiles"), Command: "options.toggleExplorerShowGitIgnoredFiles", Checked: menuChecked(a.Settings.Explorer.ShowGitIgnored)},
			{Label: i18n.Text("menu.compactFolders"), Command: "options.toggleExplorerCompactFolders", Checked: menuChecked(a.Settings.Explorer.CompactFolders)},
			{Label: i18n.Text("menu.autoRevealActiveFile"), Command: "options.toggleExplorerAutoReveal", Checked: menuChecked(a.Settings.Explorer.AutoReveal)},
			ui.MenuSep(),
			{Label: i18n.Text("menu.gitStatusColors"), Command: "options.toggleExplorerGitStatusColors", Checked: menuChecked(a.Settings.Explorer.GitStatusColors)},
			{Label: i18n.Text("menu.dimStagedGitColors"), Command: "options.toggleExplorerDimStagedGitColors", Checked: menuChecked(a.Settings.Explorer.DimStagedGitColors)},
		}},
		{Label: i18n.Text("menu.codeAssist"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("menu.lSPCodeAssist"), Command: "options.toggleLSP", Checked: lspChecked},
			{Label: i18n.Text("menu.lSPHover"), Command: "options.toggleLSPHover", Checked: menuChecked(a.Settings.LSP.IsHoverEnabled())},
			{Label: i18n.Text("menu.inlayHints"), Command: "options.toggleLSPInlayHints", Checked: menuChecked(a.activeInlayHintsEnabled())},
			{Label: i18n.Text("menu.codeLens"), Command: "options.toggleLSPCodeLens", Checked: menuChecked(a.Settings.LSP.IsCodeLensEnabled())},
			{Label: i18n.Text("general.semanticHighlighting"), Command: "options.toggleLSPSemanticTokens", Checked: menuChecked(a.Settings.LSP.IsSemanticTokensEnabled())},
			ui.MenuSep(),
			{Label: i18n.Text("menu.languageTools"), Command: "languageTools.show"},
		}},
		{Label: i18n.Text("menu.diffViews"), Submenu: a.BuildDiffViewOptions()},
		{Label: i18n.Text("menu.gitFiles"), Submenu: a.BuildGitFileOptions()},
		{Label: i18n.Text("settings.markdown"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("markdown.wordWrapMenu"), Command: "options.markdownWordWrap"},
			{Label: i18n.Text("markdown.wrapWidthMenu"), Command: "options.markdownWrapWidth"},
			{Label: i18n.Text("markdown.previewWrapWidthMenu"), Command: "options.markdownPreviewWrapWidth"},
			{Label: i18n.Text("markdown.rememberViewState"), Command: "options.toggleMarkdownRememberViewState", Checked: menuChecked(a.Settings.Markdown.RememberViewState)},
		}},
		{Label: i18n.Text("settings.terminal"), Submenu: []ui.ContextMenuItem{
			{Label: i18n.Text("menu.forwardShortcuts"), Command: "options.toggleTerminalForwardShortcuts", Checked: menuChecked(a.Root.ForwardShortcuts)},
			ui.MenuSep(),
			{Label: i18n.Text("menu.selectionStyle"), Command: "options.terminalSelectionStyle"},
		}},
		ui.MenuSep(),
		{Label: i18n.Text("menu.theme"), Command: "theme.switch"},
		{Label: i18n.Text("general.settings"), Command: "settings.openUI"},
	}
	return items
}

func menuChecked(checked bool) int {
	if checked {
		return ui.MenuChecked
	}
	return ui.MenuUnchecked
}

func (a *App) BuildDiffViewOptions() []ui.ContextMenuItem {
	return []ui.ContextMenuItem{
		{Label: i18n.Text("menu.split"), Command: "options.useSplitDiff", Checked: menuChecked(a.Settings.Editor.DiffMode != config.DiffModeUnified)},
		{Label: i18n.Text("menu.unified"), Command: "options.useUnifiedDiff", Checked: menuChecked(a.Settings.Editor.DiffMode == config.DiffModeUnified)},
		ui.MenuSep(),
		{Label: i18n.Text("menu.changesOnly"), Command: "options.useChangesOnlyDiff", Checked: menuChecked(a.Settings.Editor.DiffContext != config.DiffContextFull)},
		{Label: i18n.Text("menu.fullFile"), Command: "options.useFullFileDiff", Checked: menuChecked(a.Settings.Editor.DiffContext == config.DiffContextFull)},
		ui.MenuSep(),
		{Label: i18n.Text("menu.wrapLines"), Command: "options.toggleDiffWordWrap", Checked: menuChecked(a.Settings.Editor.DiffWordWrap)},
		{Label: i18n.Text("menu.highContrast"), Command: "options.toggleDiffHighContrast", Checked: menuChecked(a.Settings.Editor.DiffHighContrast)},
		{Label: i18n.Text("menu.gutterSigns"), Command: "options.toggleDiffSigns", Checked: menuChecked(a.Settings.Editor.DiffSigns)},
		{Label: i18n.Text("menu.coloredGutterSigns"), Command: "options.toggleDiffSignsColor", Checked: menuChecked(a.Settings.Editor.DiffSignsColor)},
		{Label: i18n.Text("menu.gutterHighlight"), Command: "options.toggleDiffGutterHighlight", Checked: menuChecked(a.Settings.Editor.DiffGutterHighlight)},
		{Label: i18n.Text("menu.coloredGutterNumbers"), Command: "options.toggleDiffColorGutterNumbers", Checked: menuChecked(a.Settings.Editor.DiffColorGutterNumbers)},
		{Label: i18n.Text("menu.emphasizeCollapsedRows"), Command: "options.toggleDiffCollapsedEmphasis", Checked: menuChecked(a.Settings.Editor.DiffCollapsedEmphasis)},
		{Label: i18n.Text("menu.scrollbarGitMarks"), Command: "options.toggleDiffScrollbarGitMarks", Checked: menuChecked(a.Settings.Editor.DiffScrollbarGitMarks)},
	}
}

func (a *App) BuildGitFileOptions() []ui.ContextMenuItem {
	return []ui.ContextMenuItem{
		{Label: i18n.Text("menu.tree"), Command: "options.useGitFileTree", Checked: menuChecked(a.Settings.Git.FileView == config.GitFileViewTree)},
		{Label: i18n.Text("menu.list"), Command: "options.useGitFileList", Checked: menuChecked(a.Settings.Git.FileView != config.GitFileViewTree)},
		{Label: i18n.Text("menu.fileIcons"), Command: "options.toggleFontIcons", Checked: menuChecked(a.Settings.Appearance.Icons == config.IconsNerdFont)},
		ui.MenuSep(),
		{Label: i18n.Text("general.expandAll"), Command: "changes.expandAll"},
		{Label: i18n.Text("general.collapseAll"), Command: "changes.collapseAll"},
	}
}

func registerOptionsCommands(app *App) {
	app.registerMergeCommands()
	reg := app.Reg
	reg.Register(command.Command{
		ID: "options.toggleExplorerShowHiddenFiles", Title: i18n.Text("command.toggleExplorerShowHiddenFiles"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerShowHiddenFiles,
	})

	reg.Register(command.Command{
		ID: "options.toggleExplorerShowGitIgnoredFiles", Title: i18n.Text("command.toggleExplorerShowGitIgnoredFiles"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerShowGitIgnoredFiles,
	})

	reg.Register(command.Command{
		ID: "options.toggleExplorerCompactFolders", Title: i18n.Text("command.toggleExplorerCompactFolders"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerCompactFolders,
	})

	reg.Register(command.Command{
		ID: "options.toggleExplorerAutoReveal", Title: i18n.Text("command.toggleExplorerAutoReveal"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerAutoReveal,
	})

	reg.Register(command.Command{
		ID: "options.toggleExplorerGitStatusColors", Title: i18n.Text("command.toggleExplorerGitStatusColors"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerGitStatusColors,
	})

	reg.Register(command.Command{
		ID: "options.toggleExplorerDimStagedGitColors", Title: i18n.Text("command.toggleExplorerDimStagedGitColors"),
		Keywords: []string{"preferences", "settings", "explorer", "files"},
		Handler:  app.ToggleExplorerDimStagedGitColors,
	})

	reg.Register(command.Command{
		ID: "options.toggleMarkdownRememberViewState", Title: i18n.Text("markdown.toggleRememberViewState"),
		Keywords: []string{"preferences", "settings", "preview", "source"},
		Handler:  app.ToggleMarkdownRememberViewState,
	})
	reg.Register(command.Command{
		ID: "options.markdownWordWrap", Title: i18n.Text("markdown.wordWrapTitle"),
		Keywords: []string{"preferences", "settings", "editor", "override"},
		Handler:  app.ShowMarkdownWordWrapPicker,
	})
	reg.Register(command.Command{
		ID: "options.markdownWrapWidth", Title: i18n.Text("markdown.wrapWidthTitle"),
		Keywords: []string{"preferences", "settings", "editor", "override", "column"},
		Handler:  app.ShowMarkdownWrapWidthPicker,
	})
	reg.Register(command.Command{
		ID: "options.markdownPreviewWrapWidth", Title: i18n.Text("markdown.previewWrapWidthTitle"),
		Keywords: []string{"preferences", "settings", "preview", "column"},
		Handler:  app.ShowMarkdownPreviewWrapWidth,
	})

	reg.Register(command.Command{
		ID: "options.toggleSyntaxHighlight", Title: i18n.Text("command.toggleSyntaxHighlight"),
		Keywords: []string{"preferences", "settings", "editor", "view", "performance"},
		Handler:  app.ToggleSyntaxHighlight,
	})

	reg.Register(command.Command{
		ID: "options.toggleLineNumbers", Title: i18n.Text("command.toggleLineNumbers"),
		Keywords: []string{"preferences", "settings", "editor", "view"},
		Handler:  app.ToggleLineNumbers,
	})

	reg.Register(command.Command{
		ID: "options.toggleIndentGuides", Title: i18n.Text("options.toggleIndentGuides"),
		Keywords: []string{"preferences", "settings", "editor", "view", "indentation"},
		Handler:  app.ToggleIndentGuides,
	})

	reg.Register(command.Command{
		ID: "options.toggleHighlightFirstIndentGuide", Title: i18n.Text("options.toggleHighlightFirstIndentGuide"),
		Keywords: []string{"preferences", "settings", "editor", "view", "indentation"},
		Handler:  app.ToggleHighlightFirstIndentGuide,
	})

	reg.Register(command.Command{
		ID: "options.toggleWordWrap", Title: i18n.Text("command.toggleWordWrap"),
		Keywords: []string{"preferences", "settings", "editor", "view"},
		Handler:  app.ToggleWordWrap,
	})

	reg.Register(command.Command{
		ID: "options.diffViewMode", Title: i18n.Text("command.changeDiffViewMode"),
		Keywords: []string{"preferences", "settings", "git", "diff", "split", "unified", "mode"},
		Handler:  app.ShowDiffViewModePicker,
	})

	reg.Register(command.Command{
		ID: "options.diffContext", Title: i18n.Text("command.changeDiffContext"),
		Keywords: []string{"preferences", "settings", "git", "diff", "changes", "full", "context"},
		Handler:  app.ShowDiffContextPicker,
	})

	reg.Register(command.Command{
		ID: "options.useSplitDiff", Title: i18n.Text("command.useSplitDiffByDefault"),
		Keywords: []string{"preferences", "settings", "git", "diff", "split", "default"},
		Handler:  app.UseSplitDiffByDefault,
	})

	reg.Register(command.Command{
		ID: "options.useUnifiedDiff", Title: i18n.Text("command.useUnifiedDiffByDefault"),
		Keywords: []string{"preferences", "settings", "git", "diff", "unified", "default"},
		Handler:  app.UseUnifiedDiffByDefault,
	})

	reg.Register(command.Command{
		ID: "options.useChangesOnlyDiff", Title: i18n.Text("command.showChangesOnlyByDefault"),
		Keywords: []string{"preferences", "settings", "git", "diff", "compact", "context", "default"},
		Handler:  app.UseChangesOnlyDiffByDefault,
	})

	reg.Register(command.Command{
		ID: "options.useFullFileDiff", Title: i18n.Text("command.showFullFileDiffByDefault"),
		Keywords: []string{"preferences", "settings", "git", "diff", "extended", "context", "default"},
		Handler:  app.UseFullFileDiffByDefault,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffWordWrap", Title: i18n.Text("command.toggleDiffWordWrapDefault"),
		Keywords: []string{"preferences", "settings", "git", "diff", "wrap", "default"},
		Handler:  app.ToggleDiffWordWrapDefault,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffHighContrast", Title: i18n.Text("command.toggleHighContrastDiffs"),
		Keywords: []string{"preferences", "settings", "git", "diff", "contrast", "color", "accessibility"},
		Handler:  app.ToggleDiffHighContrast,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffSigns", Title: i18n.Text("command.toggleDiffGutterSigns"),
		Keywords: []string{"preferences", "settings", "git", "diff", "gutter", "plus", "minus", "signs"},
		Handler:  app.ToggleDiffSigns,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffSignsColor", Title: i18n.Text("command.toggleColoredDiffGutterSigns"),
		Keywords: []string{"preferences", "settings", "git", "diff", "gutter", "plus", "minus", "signs", "color"},
		Handler:  app.ToggleDiffSignsColor,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffGutterHighlight", Title: i18n.Text("command.toggleDiffGutterHighlight"),
		Keywords: []string{"preferences", "settings", "git", "diff", "gutter", "line numbers", "highlight", "color"},
		Handler:  app.ToggleDiffGutterHighlight,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffColorGutterNumbers", Title: i18n.Text("command.toggleColoredDiffGutterNumbers"),
		Keywords: []string{"preferences", "settings", "git", "diff", "gutter", "line numbers", "color"},
		Handler:  app.ToggleDiffColorGutterNumbers,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffCollapsedEmphasis", Title: i18n.Text("command.toggleCollapsedDiffRowEmphasis"),
		Keywords: []string{"preferences", "settings", "git", "diff", "collapsed", "omitted", "visibility"},
		Handler:  app.ToggleDiffCollapsedEmphasis,
	})

	reg.Register(command.Command{
		ID: "options.toggleDiffScrollbarGitMarks", Title: i18n.Text("command.toggleDiffScrollbarGitMarks"),
		Keywords: []string{"preferences", "settings", "git", "diff", "scrollbar", "marks", "changes"},
		Handler:  app.ToggleDiffScrollbarGitMarks,
	})

	reg.Register(command.Command{
		ID: "options.useGitFileTree", Title: i18n.Text("command.viewGitFilesAsTree"),
		Keywords: []string{"preferences", "settings", "git", "changes", "history", "files", "tree"},
		Handler:  app.UseTreeGitFileView,
	})

	reg.Register(command.Command{
		ID: "options.useGitFileList", Title: i18n.Text("command.viewGitFilesAsList"),
		Keywords: []string{"preferences", "settings", "git", "changes", "history", "files", "flat", "list"},
		Handler:  app.UseListGitFileView,
	})

	reg.Register(command.Command{
		ID: "options.toggleFontIcons", Title: i18n.Text("command.toggleFontIcons"),
		Keywords: []string{"preferences", "settings", "explorer", "git", "files", "icons", "nerd font"},
		Handler:  app.ToggleFileIcons,
	})

	reg.Register(command.Command{
		ID: "options.toggleAutoIndent", Title: i18n.Text("command.toggleAutoIndent"),
		Keywords: []string{"preferences", "settings", "editor", "indentation", "indent"},
		Handler:  app.ToggleAutoIndent,
	})

	reg.Register(command.Command{
		ID: "options.toggleAutoDedent", Title: i18n.Text("command.toggleAutoDedent"),
		Keywords: []string{"preferences", "settings", "editor", "indentation", "dedent", "bracket"},
		Handler:  app.ToggleAutoDedent,
	})

	reg.Register(command.Command{
		ID: "options.toggleShowTrailingNewline", Title: i18n.Text("command.toggleShowTrailingNewline"),
		Keywords: []string{"preferences", "settings", "editor", "newline", "trailing", "phantom"},
		Handler:  app.ToggleShowTrailingNewline,
	})

	reg.Register(command.Command{
		ID: "options.toggleBracketColors", Title: i18n.Text("command.toggleBracketPairColorization"),
		Handler: app.ToggleBracketPairColorization,
	})

	reg.Register(command.Command{
		ID: "options.toggleTransparentBackground", Title: i18n.Text("command.toggleTransparentBackground"),
		Keywords: []string{"preferences", "settings", "editor", "view", "background", "transparent", "terminal"},
		Handler:  app.ToggleTransparentBackground,
	})

	reg.Register(command.Command{
		ID: "options.toggleAnimations", Title: i18n.Text("command.toggleAnimations"),
		Keywords: []string{"preferences", "settings", "appearance", "animation", "motion", "slide"},
		Handler:  app.ToggleAnimations,
	})

	reg.Register(command.Command{
		ID: "options.toggleLSP", Title: i18n.Text("command.toggleLSP"),
		Keywords: []string{"preferences", "settings", "language", "server", "autocomplete"},
		Handler:  app.ToggleLSP,
	})

	reg.Register(command.Command{
		ID: "options.toggleLSPHover", Title: i18n.Text("command.toggleLSPHover"),
		Keywords: []string{"preferences", "settings", "language", "server", "hover", "mouse", "tooltip"},
		Handler:  app.ToggleLSPHover,
	})

	reg.Register(command.Command{
		ID: "options.toggleLSPInlayHints", Title: i18n.Text("command.toggleLSPInlayHints"),
		Keywords: []string{"preferences", "settings", "language", "server", "inlay", "hints", "types", "annotations"},
		Handler:  app.ToggleLSPInlayHints,
	})

	reg.Register(command.Command{
		ID: "options.toggleLSPCodeLens", Title: i18n.Text("command.toggleLSPCodeLens"),
		Keywords: []string{"preferences", "settings", "language", "server", "code", "lens", "references", "tests"},
		Handler:  app.ToggleLSPCodeLens,
	})

	reg.Register(command.Command{
		ID: "options.toggleLSPSemanticTokens", Title: i18n.Text("command.toggleLSPSemanticTokens"),
		Keywords: []string{"preferences", "settings", "language", "server", "lsp", "semantic", "tokens", "colors"},
		Handler:  app.ToggleLSPSemanticTokens,
	})

	reg.Register(command.Command{
		ID: "languageTools.show", Title: i18n.Text("command.languageTools"),
		Keywords: []string{"language", "server", "lsp", "debugger", "dap", "install", "detect", "binary"},
		Handler:  app.ShowLanguageTools,
	})

	reg.Register(command.Command{
		ID: "options.toggleGitGutter", Title: i18n.Text("command.toggleGitGutter"),
		Keywords: []string{"preferences", "settings", "editor", "view", "git"},
		Handler:  app.ToggleGitGutter,
	})

	reg.Register(command.Command{
		ID: "options.toggleInlineBlame", Title: i18n.Text("command.toggleInlineBlame"),
		Keywords: []string{"preferences", "settings", "editor", "git", "author", "commit"},
		Handler:  app.ToggleInlineBlame,
	})

	reg.Register(command.Command{
		ID: "options.toggleScrollbarGitMarks", Title: i18n.Text("command.toggleScrollbarGitMarks"),
		Keywords: []string{"preferences", "settings", "editor", "view", "git", "scrollbar", "marks", "changes"},
		Handler:  app.ToggleScrollbarGitMarks,
	})
	reg.Register(command.Command{
		ID: "options.toggleTerminalForwardShortcuts", Title: i18n.Text("command.toggleTerminalForwardShortcuts"),
		Keywords: []string{"preferences", "settings", "terminal", "shortcuts", "forward", "keys"},
		Handler:  app.ToggleTerminalForwardShortcuts,
	})

	reg.Register(command.Command{
		ID: "options.gutterStyle", Title: i18n.Text("command.changeGutterStyle"),
		Keywords: []string{"preferences", "settings", "editor", "view"},
		Handler:  app.ShowGutterStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.tabBarStyle", Title: i18n.Text("command.changeTabBarStyle"),
		Keywords: []string{"preferences", "settings", "editor", "view", "tabs", "appearance"},
		Handler:  app.ShowTabBarStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.borderStyle", Title: i18n.Text("command.changeBorderStyle"),
		Keywords: []string{"preferences", "settings", "editor", "view", "borders", "rounded", "sharp"},
		Handler:  app.ShowBorderStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.sidebarTabStyle", Title: i18n.Text("command.changeSidebarTabStyle"),
		Keywords: []string{"preferences", "settings", "sidebar", "tabs", "appearance", "icons"},
		Handler:  app.ShowSidebarTabStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.editorSelectionStyle", Title: i18n.Text("command.changeEditorSelectionStyle"),
		Keywords: []string{"preferences", "settings", "editor", "view", "selection", "invert", "highlight"},
		Handler:  app.ShowEditorSelectionStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.terminalSelectionStyle", Title: i18n.Text("command.changeTerminalSelectionStyle"),
		Keywords: []string{"preferences", "settings", "terminal", "view", "selection", "invert", "highlight"},
		Handler:  app.ShowTerminalSelectionStylePicker,
	})

	reg.Register(command.Command{
		ID: "options.indentation", Title: i18n.Text("command.editorIndentation"),
		Keywords: []string{"preferences", "settings", "editor", "indentation", "tabs", "spaces"},
		Handler:  app.ShowIndentSettings,
	})
}
