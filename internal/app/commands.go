package app

import (
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/gdamore/tcell/v3"
)

func RegisterCommands(app *App) {
	app.Reg.OnExecuted = func(id string, source command.ExecutionSource) {
		if app.PluginManager != nil {
			app.PluginManager.DispatchEvent("command.execute", app.commandEventPayload(id, source))
		}
	}
	registerViewCommands(app)
	registerEditorGroupCommands(app)
	registerEditorCommands(app)
	registerSearchCommands(app)
	registerPaletteCommands(app)
	registerExplorerCommands(app)
	registerGitCommands(app)
	registerWorkspaceCommands(app)
	registerPRCommands(app)
	registerHelpCommands(app)
	registerOptionsCommands(app)
	registerSettingsCommands(app)
	registerPluginCommands(app)
	registerOutputCommands(app)
	registerDebugCommands(app)
	registerDebuggerCommands(app)
	app.ensureDebugPanel()
	registerWidgetCallbacks(app)
	RegisterEscapeDismissers(app)
	app.syncApps()
	app.restoreEditorSession()
	app.resetNavigationHistory()
	app.restorePanelOnStartup()
}

func (a *App) commandEventPayload(id string, source command.ExecutionSource) map[string]string {
	binding := ""
	eventID := id
	if cmd, ok := a.Reg.Get(id); ok {
		binding = cmd.Shortcut
		if cmd.EventID != "" {
			eventID = cmd.EventID
		}
	}
	return map[string]string{
		"id":      eventID,
		"source":  string(source),
		"binding": binding,
	}
}

func (a *App) RebindKeys() {
	a.Root.ClearKeys()
	a.Reg.ClearAllShortcuts()
	if err := config.ParseKeyBindings(a.Keybindings); err != nil {
		a.StatusWarn(err.Error())
	}
	BindKeys(a.Root, a.Reg, a.Keybindings)
	a.refreshSettingsShortcuts()
}

func BindKeys(root *ui.Root, reg *command.Registry, keybindings []config.KeyBinding) {
	for _, kb := range keybindings {
		if len(kb.Steps) == 0 {
			continue
		}
		cmdID := kb.Command
		reg.SetShortcut(cmdID, FormatKeyBinding(kb.Key, root.ControlModifiers))
		if kb.IsChord() {
			steps := make([]ui.GlobalKeyBinding, len(kb.Steps))
			for i, step := range kb.Steps {
				key, mod, rn := comboToTcell(step)
				steps[i] = ui.GlobalKeyBinding{Key: key, Mod: mod, Rune: rn}
			}
			bindCommandChord(root, reg, steps, cmdID)
		} else {
			key, mod, rn := comboToTcell(kb.Steps[0])
			handler := func() { reg.ExecuteWithSource(cmdID, command.ExecutionSourceKey) }
			root.AddGlobalKey(key, mod, rn, handler)
			if config.ForceKeyCommands[cmdID] {
				if cmdID == "terminal.toggleShortcutForwarding" {
					root.AddTerminalToggleKey(key, mod, rn, handler)
				} else if cmdID == "terminal.sendNextKey" {
					root.AddTerminalForceKey(key, mod, rn, handler)
				} else {
					root.AddForceKey(key, mod, rn, handler)
				}
			}
		}
	}
}

func bindCommandChord(root *ui.Root, reg *command.Registry, steps []ui.GlobalKeyBinding, cmdID string) {
	handler := func() { reg.ExecuteWithSource(cmdID, command.ExecutionSourceKey) }
	if editorChordCommand(cmdID) {
		root.AddEditorChordKey(steps, handler)
	} else {
		root.AddChordKey(steps, handler)
	}
}

func editorChordCommand(id string) bool {
	if id == "editor.focus" || id == "editor.quit" {
		return false
	}
	domain, _, _ := strings.Cut(id, ".")
	switch domain {
	case "editor", "multicursor", "fold", "diff":
		return true
	}
	switch id {
	case "file.save", "file.saveWithoutFormatting", "file.saveAs", "file.reloadFromDisk", "search.find", "search.replace", "search.findNext", "search.findPrev", "search.clearFind":
		return true
	case "view.scrollUp", "view.scrollDown", "view.scrollLineUp", "view.scrollLineDown":
		return true
	}
	return false
}

func FormatKeyBinding(key string, modifiers tcell.ModMask) string {
	parts := strings.Fields(key)
	for i, part := range parts {
		tokens := strings.Split(part, "+")
		for j, t := range tokens {
			if strings.EqualFold(t, "ctrl") && modifiers&tcell.ModMeta != 0 {
				tokens[j] = "Super"
				if modifiers&tcell.ModCtrl != 0 {
					tokens[j] = "Mod"
				}
			} else if t == "backtick" {
				tokens[j] = "`"
			} else if len(t) > 0 {
				tokens[j] = strings.ToUpper(t[:1]) + t[1:]
			}
		}
		parts[i] = strings.Join(tokens, "+")
	}
	return strings.Join(parts, " ")
}

func RegisterEscapeDismissers(app *App) {
	app.Root.EscapeDismissers = []func() bool{
		func() bool {
			// Escape also cancels a suggestion still on its way, so it only
			// consumes the key when a popup was showing.
			active := app.IsAutocompleteActive()
			app.CloseAutocomplete()
			return active
		},
		func() bool {
			active := app.EditorGroup.SignatureHelp != nil
			app.DismissSignatureHelp()
			return active
		},
		func() bool {
			if app.EditorGroup.Hover != nil {
				app.DismissHover()
				return true
			}
			return false
		},
		func() bool {
			return app.EditorGroup.EndSnippet()
		},
		func() bool {
			if app.EditorGroup.IsMultiCursorActive() {
				app.EditorGroup.CollapseMultiCursor()
				return true
			}
			return false
		},
	}
	app.Root.EscapeFallback = func() {
		app.FocusEditor()
	}
}
