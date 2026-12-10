---
title: Default Keybindings
description: Complete list of default keyboard shortcuts.
sidebar:
  order: 2
---

[Download the one-page keyboard shortcuts reference (PDF)](/keyboard-shortcuts.pdf)

All keybindings can be customized in `~/.config/ttt/keybindings.json`. See [`config/keybindings.json`](https://github.com/eugenioenko/ttt/blob/main/config/keybindings.json) for a complete example.

You can open your keybindings file from the command palette (**Ctrl+P**) with **Preferences: Open Keyboard Shortcuts**, or press **Ctrl+K Y**.

The tables show the unchanged `ctrl+…` definitions. Set [`keyboard.modifierKey`](/reference/settings/#keyboard) to `"control+super"` to also accept Super/Cmd, or `"super"` to use Super/Cmd instead of Ctrl. This applies to custom Ctrl bindings too; the terminal must forward the shortcuts. See [Command Key on macOS](/guides/macos-command-key/) for terminal configuration examples.

In-app shortcut labels use `Ctrl` in Control mode, `Mod` (Ctrl or Super) in Both mode, and `Super` in Super mode, consistently on every OS. Super is Command (⌘) on macOS. Keep writing `ctrl+…` in `keybindings.json`; `Mod` and `Super` are display labels, not modifier names accepted by the file.

## General

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+Q | `editor.quit` | Quit the editor |
| Ctrl+P | `command.palette` | Open command palette |
| Ctrl+K P | `file.quickOpen` | Quick open file |
| Escape | *(built-in)* | Dismiss overlay / collapse cursors / focus the editor |
| F6 | `focus.nextGroup` | Focus next merge pane, editor group, sidebar, or panel |
| Shift+F6 | `focus.prevGroup` | Focus previous pane or group |
| Ctrl+K Left | `focus.editorLeft` | Focus editor group left |
| Ctrl+K Right | `focus.editorRight` | Focus editor group right |
| Ctrl+K Up | `focus.editorUp` | Focus editor group up |
| Ctrl+K Down | `focus.editorDown` | Focus editor group down |

## File

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+N | `file.new` | New file |
| Ctrl+O | `workspace.openFolder` | Open folder |
| Ctrl+S | `file.save` | Save |
| Ctrl+K S | `file.saveAs` | Save as |

## Editor

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+Z | `editor.undo` | Undo |
| Ctrl+Y | `editor.redo` | Redo |
| Ctrl+A | `editor.selectAll` | Select all |
| Ctrl+C | `editor.copy` | Copy |
| Ctrl+X | `editor.cut` | Cut |
| Ctrl+V | `editor.paste` | Paste |
| Ctrl+G | `editor.goToLine` | Go to line |
| Alt+Left | `editor.navigateBack` | Go back in navigation history |
| Alt+Right | `editor.navigateForward` | Go forward in navigation history |
| Ctrl+/ | `editor.toggleComment` | Toggle line comment |
| Ctrl+Enter | `editor.insertLineBelow` | Insert line below |
| Alt+Up | `editor.moveLineUp` | Move line up |
| Alt+Down | `editor.moveLineDown` | Move line down |
| Ctrl+K K | `editor.deleteLine` | Delete line |
| Ctrl+K J | `editor.joinLines` | Join lines |
| Ctrl+K O | `editor.sortLinesAsc` | Sort lines ascending |
| Ctrl+K M | `editor.goToMatchingBracket` | Go to matching bracket |

## Word Navigation

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+Home | `editor.goToFileStart` | Move cursor to the start of the file |
| Ctrl+End | `editor.goToFileEnd` | Move cursor to the end of the file |
| Ctrl+Shift+Home | `editor.selectToFileStart` | Select to the start of the file |
| Ctrl+Shift+End | `editor.selectToFileEnd` | Select to the end of the file |
| Home | `editor.goToLineStart` | Move cursor to the first non-space character, then to column 0 |
| End | `editor.goToLineEnd` | Move cursor to the end of the line |
| Shift+Home | `editor.selectToLineStart` | Select to the start of the line |
| Shift+End | `editor.selectToLineEnd` | Select to the end of the line |
| Ctrl+Left | `editor.moveWordLeft` | Move cursor one word left |
| Ctrl+Right | `editor.moveWordRight` | Move cursor one word right |
| Ctrl+Shift+Left | `editor.selectWordLeft` | Select one word left |
| Ctrl+Shift+Right | `editor.selectWordRight` | Select one word right |
| Alt+Backspace | `editor.deleteWordLeft` | Delete word left |
| Alt+Delete | `editor.deleteWordRight` | Delete word right |
| Ctrl+Delete | `editor.deleteWordRight` | Delete word right |

## Multi-Cursor

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+D | `multicursor.selectNext` | Select next occurrence of current word or selection |
| Ctrl+K L | `multicursor.selectAll` | Select all occurrences at once |
| Ctrl+K U | `multicursor.undoCursor` | Undo last cursor addition |
| Alt+Shift+Up | `multicursor.addCursorAbove` | Add a cursor on the screen row above |
| Alt+Shift+Down | `multicursor.addCursorBelow` | Add a cursor on the screen row below |
| Alt+Shift+Left | `editor.selectCharLeft` | Select one character left at each cursor |
| Alt+Shift+Right | `editor.selectCharRight` | Select one character right at each cursor |
| Alt+Shift+I | `editor.splitSelectionToLines` | Place a cursor at the end of the selected text on each line |
| Alt+Click | *(mouse)* | Add cursor at click position |
| Escape | *(built-in)* | Collapse to single cursor (when multiple cursors exist) |

Repeated presses extend the cursor stack in that direction, keeping the original screen column across short rows. With word wrap enabled, cursors follow wrapped screen rows; folded lines are skipped.

## Code Folding

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+K [ | `fold.toggle` | Toggle fold at cursor |
| Ctrl+K 0 | `fold.collapseAll` | Collapse all folds |
| Ctrl+K 9 | `fold.expandAll` | Expand all folds |

## Search

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+F | `search.find` | Find |
| Ctrl+R | `search.replace` | Find and replace |
| F3 | `search.findNext` | Find next |
| Shift+F3 | `search.findPrev` | Find previous |

In find/replace dialogs, use Alt+C to toggle case sensitivity and Alt+R (or Alt+X in replace) for regex.

## View

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+B | `sidebar.toggle` | Toggle sidebar |
| Ctrl+Up | `view.scrollLineUp` | Scroll viewport up one visual row |
| Ctrl+Down | `view.scrollLineDown` | Scroll viewport down one visual row |
| Ctrl+K B | `panel.toggle` | Toggle bottom panel |
| Alt+Shift+M | `menubar.toggle` | Show/hide the menu bar |
| Ctrl+K E | `sidebar.explorer` | Show file explorer |
| Ctrl+K F | `sidebar.search` | Search across files |
| Ctrl+K R | `sidebar.searchReplace` | Search and replace in files |
| Ctrl+K C | `sidebar.changes` | Show changes |
| Ctrl+K G | `sidebar.outline` | Show outline (symbols in the active file) |
| Ctrl+K Y | `view.keybindings` | Open keybindings |
| Ctrl+K , | `settings.openUI` | Open the settings editor |
| Ctrl+0 | `sidebar.focus` | Focus sidebar |

`panel.taller` and `panel.shorter` remain available in the command palette and can be assigned custom shortcuts.

## Tabs

| Shortcut | Command | Description |
|----------|---------|-------------|
| Alt+. | `tab.next` | Next tab |
| Alt+, | `tab.prev` | Previous tab |
| Ctrl+W | `tab.close` | Close tab |
| Ctrl+K Enter | `tab.pin` | Pin or unpin tab |

## LSP

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+Space | `editor.autocomplete` | Trigger autocomplete |
| Ctrl+U | `editor.autocomplete` | Trigger autocomplete (fallback) |
| Ctrl+K I | `editor.hover` | Hover info |
| Ctrl+. | `editor.codeActions` | Code actions |
| F2 | `editor.rename` | Rename symbol |
| F12 | `editor.goToDefinition` | Go to definition |
| Shift+F12 | `editor.goToImplementation` | Go to implementation |
| Ctrl+L I | `editor.goToImplementation` | Go to implementation |
| Ctrl+L E | `editor.formatDocument` | Format document (LSP) |
| Ctrl+L F | `editor.formatExternal` | Format document (external formatter) |
| Ctrl+L S | `editor.formatSelection` | Format selection |
| Ctrl+L O | `editor.organizeImports` | Organize imports |
| Ctrl+L X | `editor.fixAll` | Fix all |
| Ctrl+L R | `editor.findReferences` | Find references |
| Ctrl+L T | `editor.goToTypeDefinition` | Go to type definition |
| Ctrl+K W | `editor.goToWorkspaceSymbol` | Go to workspace symbol (search symbols across the project) |

## Terminal

| Shortcut | Command | Description |
|----------|---------|-------------|
| Ctrl+T | `terminal.toggle` | Toggle terminal (half screen) |
| Alt+T | `terminal.fullscreen` | Toggle terminal fullscreen |
| Ctrl+K | `terminal.sendNextKey` | Forward the next modified key to the focused terminal; plain and Shift-only continuations complete TTT chords |
| Ctrl+F6 | `terminal.toggleShortcutForwarding` | Toggle forwarding for the current TTT session without changing the saved default |
| Ctrl+K T | `terminal.new` | New terminal tab |

For example, **Ctrl+K P** opens Quick Open, while **Ctrl+K Ctrl+P** sends Ctrl+P to the terminal. Rebind **Send next key to terminal** under **Settings → General → Keyboard**. Enable **Forward shortcuts to terminal** there to pass shortcuts directly instead. See [Shortcut forwarding](/guides/terminal/#shortcut-forwarding).

**Ctrl+F6** toggles forwarding for the current TTT session and shows a short status notification. It works in both modes so you can always switch back, and it leaves the saved `terminal.forwardShortcuts` default unchanged. Restarting restores that default. This binding follows the selected Ctrl/Mod/Super preference and can be changed in the keybindings editor.

## Menu Bar

| Shortcut | Command | Description |
|----------|---------|-------------|
| F5 | `debug.startOrContinue` | Start debugging or continue |
| Shift+F5 | `debug.stop` | Stop debugging |
| F10 | `debug.stepOver` | Debug step over |
| F11 | `debug.stepIn` | Debug step into |
| Shift+F11 | `debug.stepOut` | Debug step out |
| Alt+F | `menu.file` | File menu |
| Alt+E | `menu.edit` | Edit menu |
| Alt+S | `menu.selection` | Selection menu |
| Alt+V | `menu.view` | View menu |
| Alt+O | `menu.options` | Options menu |
| Alt+H | `menu.help` | Help menu |
| Alt+Shift+M | `menubar.toggle` | Show/hide the menu bar |

The menu shortcuts above keep working while the menu bar is hidden — the dropdown opens on its own from the top edge.
