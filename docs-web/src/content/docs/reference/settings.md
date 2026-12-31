---
title: Settings
description: Complete settings reference for TTT.
sidebar:
  order: 1
---

Settings are stored in `settings.json` in the [config directory](#config-directory), `~/.config/ttt` by default. A complete example is available at [`config/settings.json`](https://github.com/eugenioenko/ttt/blob/main/config/settings.json) in the repository.

If `settings.json` cannot be parsed, ttt reports the error and preserves the file. Startup uses defaults, while a failed **Reload Settings** keeps your current settings. Settings writes are blocked until the file is valid. Fix the file and run **Reload Settings** before making further changes; toggles can still affect the current session when saving fails.

## Config directory

ttt keeps `settings.json`, keybindings, themes, plugins and its other files in one config directory. It is the first of these that applies:

1. The directory named by `TTT_CONFIG_DIR`.
2. `$XDG_CONFIG_HOME/ttt`, when `XDG_CONFIG_HOME` is an absolute path and that directory exists.
3. `~/.config/ttt`.

ttt does not create `$XDG_CONFIG_HOME/ttt` or move existing files: create the directory and copy your config into it to switch. A relative `XDG_CONFIG_HOME` is ignored.

Unless `TTT_CONFIG_DIR` is set, a file that exists in a `config` directory beside the ttt executable is used in place of the same file in the config directory. This applies to `settings.json`, `keybindings.json`, `state.json`, `plugins.ttt.json` and theme files. Plugins are installed in the `plugins` directory next to the `plugins.ttt.json` in use. A file that exists in neither place is created in the config directory.

The guides write `~/.config/ttt` for this directory. Use your own path there when another one is active.

## Editing settings

There are two ways to change settings:

- **Settings editor** — **View → Settings**, **Ctrl+K ,**, or **Settings: Open Editor Settings** from the command palette (**Ctrl+P**). Opens a form in an editor tab, grouped into tabs by area, with headed sections inside each: **General** (plugins, debugging), **Editor** (indentation, auto closing, display, on save, completion), **LSP** (code assist, language servers), **Appearance** (theme, window, code, markdown), **Explorer** (files and appearance), **Sidebar** (shared look, source control, quick open, search), **Terminal** and **Diff**. It opens on General. Edits are held until you press **Apply** (also available as **Settings: Apply Changes**), which writes `settings.json` and live-applies everything that does not require a restart. **Cancel** (also **Settings: Discard Changes**) closes the tab and drops them. Rows marked *(restart)* only take effect on next launch.
- **Raw JSON** — **Settings: Open settings.json** opens the file itself. Use it for custom language server, debug adapter, and formatter commands. The **Tooling** tab configures tools from the built-in catalog.

Apply saves only values changed in the form. Changes made through Options, theme selection, or Reload Settings while the form is open are preserved for untouched fields. If both change the same field, the form edit wins. After a successful Apply, the controls refresh to the merged settings.

Closing the settings tab with unapplied edits discards them.

Saving the JSON only saves the file. Run **Reload Settings** to apply manual edits before making further settings changes through the form or Options. Without reloading, subsequent settings writes use the current in-memory configuration.

When `--config` selects a custom file, **Settings: Open settings.json**, **Reload Settings**, the settings form, Options toggles, favorites, and plugin settings writes all use that file. The default settings file is left untouched. Other configuration files, such as keybindings and themes, keep their usual locations.

## Top-level

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `version` | int | `1` | Settings file format version |
| `theme` | string | `""` | Theme name (e.g. `"default-dark"`) |
| `language.locale` | string | `"en"` | Interface language, selected from installed [language packs](/guides/languages/). Requires restart |
| `language.autoUpdate` | bool | `true` | Check for compatible language JSON when a newer ttt release starts; keep cached translations if offline |
| `debugMode` | bool | `false` | Enable debug logging |
| `reuseWindow` | bool | `false` | Open command-line files and add explicit folder arguments to a running editor using the same config directory, preserving existing tabs and ignoring duplicate folder paths. Bare `ttt` and `--workspace` still start a new editor. Folder forwarding requires a compatible running editor; after upgrading, restart it with the updated binary or use `--new-window`. Requires a restart. The integrated terminal sets `TTT_FORWARD_SOCKET` to prefer its parent editor; otherwise, or if that socket is unavailable, use the newest reachable editor. If none is reachable, start normally. Successful forwarding prints `opened in running editor (pid N)` to stderr (without the PID when unavailable). Once connected, errors exit with status 1 without trying another editor; a busy editor makes the command exit 1 after about 5 seconds with the files unopened, while a stopped (^Z) or silent editor makes it exit 1 after about 30 seconds with `ttt: the running editor did not respond`. Use `--new-window` to start a separate editor; set `EDITOR="ttt --new-window"` for commands that wait for editing, since `EDITOR=ttt` returns immediately. Runtime tested on macOS and Linux; Windows builds but has not been runtime tested. |

## Links

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `links.native` | bool | `false` | Use ttt's Ctrl+click handling by default, opening the browser on the machine running ttt. Set to `true` to let the outer terminal handle web links in editors and integrated terminals using OSC 8. Applies live. |

The same setting is available under **General → Links → Open web links in outer terminal**. Native links use your terminal's hover appearance and opening gesture, including over SSH. File references such as `src/main.go:12:3` continue to open inside ttt in either mode. Explicit OSC 8 file links from terminal programs go to the outer terminal in native mode; in fallback mode, local file targets open in ttt.

## Keyboard

For terminal setup, see [Command Key on macOS](/guides/macos-command-key/).

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `keyboard.modifierKey` | string | `"control"` | Modifier for registered `ctrl+…` shortcuts, including user and plugin bindings: `"control"` uses Ctrl, `"control+super"` accepts either Ctrl or Super/Cmd, and `"super"` uses Super/Cmd instead of Ctrl. Applies live; binding definitions stay unchanged. |

`"control+super"` means either modifier, not both pressed together. On macOS, Super is Command (⌘). Chords retain their unmodified continuation keys: `ctrl+k e` becomes Cmd+K followed by E in `"super"` mode. Change this setting under **General → Keyboard** in the settings editor, or in JSON:

```json
{
  "keyboard": {
    "modifierKey": "control+super"
  }
}
```

Shortcut labels use `Ctrl`, `Mod` (Ctrl or Super), or `Super` for these modes on every OS. The keybindings file continues to use `ctrl+…` for the configured modifier; for example, `ctrl+s` displays as `Mod+S` in `"control+super"` mode or `Super+S` in `"super"` mode.

The same preference applies to text-field editing shortcuts (selection, copy/cut/paste, undo/redo, and word movement/deletion), copying from Markdown and Output views, and the modifier used to follow editor links and dismiss hover popups. The force-quit dialog shows the configured quit shortcut. These controls update live, including open dialogs and plugin widgets.

The terminal must forward the Super/Cmd shortcuts to TTT. Ordinary keys sent to the integrated terminal keep their original modifiers; registered force shortcuts, such as terminal toggle, use the setting even when the terminal has focus. In `"control+super"` and `"super"` modes, terminal clipboard shortcuts also accept Super+C/V, and terminal links accept Super+click. Existing Ctrl behavior and `terminal.ctrlVPastes` remain unchanged; Super+V always pastes when enabled.

Lua plugin key hooks receive enabled Super/Cmd shortcuts as Ctrl shortcuts in `"control+super"` and `"super"` modes, so existing Ctrl handlers work without plugin changes. For example, Super+R is reported as `key = "Ctrl-R", mod = "ctrl"`. Physical Ctrl events still reach Lua hooks in every mode. See the [plugin event modifier rules](/guides/plugin-authoring/#focus-and-keyboard-navigation) for details.

**General → Keyboard** also contains **Forward shortcuts to terminal** (`terminal.forwardShortcuts`, default `false`) and the editable **Send next key to terminal** binding (`terminal.sendNextKey`, default Ctrl+K). With TTT priority, Ctrl+K P runs the TTT chord, while Ctrl+K Ctrl+P sends Ctrl+P directly to the terminal. Enabling direct forwarding passes the first Ctrl+K and other reserved shortcuts to the terminal instead. See [Shortcut forwarding](/guides/terminal/#shortcut-forwarding).

## Appearance

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `appearance.icons` | string | `"none"` | Icons in the explorer, Changes panel, commit history and other UI glyphs such as chevrons and tab markers: `"nerd-font"` or `"none"`. The glyphs need a [Nerd Font](https://www.nerdfonts.com) in your terminal and show as boxes without one, so this defaults off; turn it on here, in Settings > Sidebar, or via **Options > Appearance > Font Icons**. Colors come from the theme's `fileIcons` section |
| `appearance.overrides` | object | `{}` | Replace any UI glyph, keyed by icon name (see [Icon overrides](#icon-overrides)). An override wins over both the plain and Nerd Font glyph. |
| `appearance.scrollbarGlyphs` | string | `"blocks"` | Glyphs that draw git change marks on the editor scrollbar: `"blocks"` uses the half and eighth blocks every font has, which place a mark exactly near the top or bottom of a cell and stretch one in the middle to the nearer edge; `"legacy"` adds the Symbols for Legacy Computing thin bars, which place every mark to the exact eighth of a cell. Kitty, Ghostty, WezTerm and foot draw those themselves; elsewhere the font needs them or the marks show as boxes. |
| `appearance.colorDepth` | string | `"auto"` | Colors the UI is drawn with. `"auto"` uses 24-bit color when `COLORTERM` is `truecolor` or `24bit`, or when `TERM` names a terminal known to support it (Ghostty, Kitty, WezTerm, Alacritty, foot, Contour, Rio), and the 256-color palette otherwise. SSH does not forward `COLORTERM`, so clients that report `TERM=xterm-256color`, such as Termux, fall back to the palette and dark theme backgrounds turn near-black; set `"truecolor"` for them. `"256"` keeps the palette for terminals that claim 24-bit color but draw it wrong. `NO_COLOR` turns color off regardless. Requires a restart. Also in **Settings > Appearance > Theme**. |
| `appearance.pointerShapes` | bool | `true` | Change the mouse pointer shape (I-beam, hand, resize divider, dragging hand) via terminal OSC 22 sequences. Set to `false` for compatibility with terminals or multiplexers that do not support OSC 22 or if you prefer a static pointer. Mouse clicks, selection, scrolling, drag gestures, and mouse reporting remain enabled when false. |
| `appearance.highlightActiveGroupBorder` | bool | `true` | Highlight the active editor group’s border when editors are split. Changes apply immediately. Also in **Settings > Appearance > Window**. |
| `appearance.highlightDividers` | bool | `true` | Highlight a resizable divider (sidebar, bottom or side panel, editor splits) once the pointer has stayed over it for 300 ms, and immediately while it is being dragged. Uses the theme's `borderHover` color. Changes apply immediately. Also in **Settings > Appearance > Window**. |
| `appearance.animations` | bool | `false` | Slide the sidebar and the bottom or side panel open and closed, and unroll menu bar dropdowns and right-click menus as they open, including when moving to another menu bar menu. Dragging a divider always resizes at once. `false` shows and hides them instantly. Headless `--exec` runs never animate, so each scripted step shows its result. Changes apply immediately. Also in **Settings > Appearance > Window**. |
| `appearance.animationDuration` | int | `150` | How long the sidebar and the bottom or side panel take to slide open or closed, and a menu takes to unroll, in milliseconds, from 1 to 2000. Changes apply immediately. Also in **Settings > Appearance > Window**. |

## Icon overrides

`appearance.overrides` replaces any UI glyph by name. Resolution order: your override, then the Nerd Font glyph when `appearance.icons` is `"nerd-font"`, then the plain glyph.

```json
"appearance": {
  "icons": "nerd-font",
  "overrides": {
    "chevron-right": "›",
    "chevron-down": "⌄",
    "close": "✕"
  }
}
```

Every icon must be exactly one character that is one column wide, because trees, tabs and gutters lay out by fixed cell positions. An override that isn't falls back to the default, with a warning in the Output panel. Overrides apply live when settings change.

The old `appearance.chevrons.collapsed` and `appearance.chevrons.expanded` settings are migrated to `chevron-right` and `chevron-down` on load.

Plain defaults avoid East Asian *ambiguous*-width characters, which draw two columns wide in CJK-locale terminals or with `RUNEWIDTH_EASTASIAN` set. The exceptions are `dirty`, `lock`, `commit`, `arrow-up`, `arrow-down` and the symbol kinds, which have no narrow glyph that reads as well; override them if they misalign in your terminal.

| Name | Plain | Nerd Font | Used for |
|---|---|---|---|
| `chevron-right` | `›` | `\ueab6` | Collapsed folder or group in trees, collapsed fold in the editor gutter |
| `chevron-down` | `⌄` | `\ueab4` | Expanded folder or group, expanded fold while hovering the gutter, expanded global search file filters |
| `chevron-up` | `⌃` | `\ueab7` | Open select dropdown |
| `chevron-left` | `‹` | `\ueab5` | Collapsed global search file filters |
| `submenu` | `›` | `\ueab6` | Context menu item with a submenu |
| `arrow-left` | `‹` | `\ueb6f` | Tab strip overflow, left |
| `arrow-right` | `›` | `\ueb70` | Tab strip overflow, right |
| `arrow-up` | `↑` | `↑` | Welcome page navigation hint |
| `arrow-down` | `↓` | `↓` | Welcome page navigation hint |
| `close` | `✕` | `✕` | Tab close button |
| `dirty` | `●` | `●` | Unsaved changes marker in tabs |
| `pinned` | `♦` | `\ueba0` | Pinned tab |
| `lock` | `⚿` | `\uea75` | Read-only tab |
| `more` | `⋮` | `⋮` | More actions menu buttons |
| `add` | `+` | `+` | Stage and new-item actions |
| `remove` | `−` | `−` | Unstage actions |
| `discard` | `✕` | `✕` | Discard changes action |
| `replace` | `⟳` | `\ueb3d` | Replace button in the replace bar |
| `replace-all` | `⟳` | `\ueb3c` | Replace All action in global search and the editor replace bar (the bar uses “All” in plain mode) |
| `reload` | `↻` | `↻` | Reload a file changed on disk |
| `ellipsis` | `⋯` | `⋯` | Collapsed diff row markers |
| `branch` | `⎇` | `\uf418` | Branch in the Changes panel |
| `commit` | `●` | `\uf417` | Commit in commit history |
| `function` | `ƒ` | `\uea8c` | Symbol and completion kinds |
| `class` | `◆` | `\ueb5b` |  |
| `interface` | `◇` | `\ueb61` |  |
| `module` | `▤` | `\uea8b` |  |
| `field` | `▪` | `\ueb5f` |  |
| `constant` | `●` | `\ueb5d` |  |
| `variable` | `●` | `\uea88` |  |
| `string` | `§` | `\ueb8d` |  |
| `keyword` | `■` | `\ueb62` |  |
| `snippet` | `■` | `\ueb66` |  |
| `symbol` | `•` | `\ueb63` |  |
| `panel-explorer` | `⌂` | `\ueaf0` | Explore sidebar tab, when `sidebar.tabStyle` shows icons |
| `panel-search` | `⌕` | `\uea6d` | Find sidebar tab |
| `panel-changes` | `⎇` | `\uea68` | Changes sidebar tab |
| `panel-outline` | `ƒ` | `\ueb86` | Outline sidebar tab |
| `panel-plugins` | `⧉` | `\ueae6` | Plugins sidebar tab |
| `panel-apps` | `⏵` | `\U000f003b` | Apps sidebar tab |

## Editor

All editor settings are nested under the `editor` key.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `editor.tabSize` | int | `4` | Number of spaces per indentation level. Requires restart |
| `editor.insertSpaces` | bool | `true` | Use spaces instead of tabs for indentation. Requires restart |
| `editor.wordWrap` | bool | `false` | Soft-wrap long lines; the global Options toggle changes this default |
| `editor.wordWrapColumn` | int | `0` | Maximum soft-wrap width in terminal display columns; `0` uses the available text width. Positive values cap it after gutters, scrollbars, and wrap margins. Ignored when wrapping is off; negative values normalize to `0` |
| `editor.wordWrapBreak` | string | `"word"` | Where soft-wrapped rows end: `"word"` keeps words and identifiers whole, breaking after spaces and punctuation; `"character"` breaks wherever the row fills. Unknown values use `"word"` |
| `editor.mouseScrollLines` | int | `3` | Screen rows to scroll per vertical mouse wheel or trackpad event (1–20). The cursor stays in place. |
| `editor.scrollLines` | int | `0` | Screen rows the Scroll Up/Down commands move the viewport and cursor; `0` scrolls half the editor height |
| `editor.languageOverrides` | object | `{"markdown":{"wordWrap":true}}` | Per-language `autoSurround`, `wordWrap`, `wordWrapColumn`, and `wordWrapBreak` overrides keyed by language ID, such as `typescript`, `markdown`, or `go`. Each omitted field inherits its global value; explicit `false` and `0` override it. Does not require LSP |
| `editor.largeFiles.wordWrapMaxMB` | int | `32` | Files larger than this many megabytes open without word wrap, even when `editor.wordWrap` is on. `0` removes the limit |
| `editor.largeFiles.autoReloadMaxMB` | int | `64` | Files larger than this many megabytes show a Reload action instead of automatically reloading after disk changes. `0` removes the limit. One megabyte is 1,048,576 bytes; negative values also remove the limit |
| `editor.mergeConflictView` | string | `"two-column"` | Default Git conflict view: `"two-column"` (Result below), `"three-column"` (Result between), or `"text"` (inline markers) |
| `editor.mergeToolbarPosition` | string | `"top-right"` | Corner of the editor for the merge toolbar. Accepts `"top-left"`, `"top-right"`, `"bottom-left"`, or `"bottom-right"` |
| `editor.diffMode` | string | `"split"` | Default diff layout: `"split"` or `"unified"` |
| `editor.diffContext` | string | `"changes"` | Default diff context: `"changes"` or `"full"` |
| `editor.diffWordWrap` | bool | `false` | Wrap long lines in diff views |
| `editor.diffHighContrast` | bool | `false` | Strengthen changed-line visibility with semantic red/green foregrounds |
| `editor.diffEmphasizeCollapsedRows` | bool | `false` | Emphasize collapsed or omitted-line rows in diff views |
| `editor.diffSigns` | bool | `false` | Draw `+`/`−` in the diff gutter. Off by default: the gutter highlight already marks changed lines. Gap rows show their expand chevron regardless of this setting. The `minimal` gutter style has no room for signs or the chevron |
| `editor.diffSignsColor` | bool | `true` | Color diff gutter signs with the added/deleted colors; when off they use the line number color |
| `editor.diffGutterHighlight` | bool | `true` | Tint the gutter background of added and deleted rows; when off the gutter stays plain and only the text is tinted |
| `editor.diffColorGutterNumbers` | bool | `false` | Color the line numbers of added and deleted rows with the added/deleted gutter colors; when off the numbers use the normal line number color |
| `editor.diffScrollbarGitMarks` | bool | `false` | Mark added and deleted rows on the diff view scrollbar |
| `editor.autoIndent` | bool | `true` | Inherit the previous line's indent on Enter, plus one level after `{ ( [ :` (turn off for `noautoindent` behavior) |
| `editor.autoDedent` | bool | `true` | Dedent one level when typing a closing `} ) ]` on a blank line |
| `editor.autoSurround.enabled` | bool | `true` | Wrap selected text when typing an opening bracket, quote, or backtick; keeps the inner text selected |
| `editor.autoSurround.extraPairs` | array | omitted | Additional single-character `[opening, closing]` pairs; language extras add to global extras |
| `editor.autoClosing.brackets` | bool | `false` | Automatically insert matching `()`, `[]`, and `{}` pairs while typing |
| `editor.autoClosing.quotes` | bool | `false` | Automatically pair single and double quotes; escaped quotes and quotes following letters, digits, or underscores stay literal |
| `editor.autoClosing.skipClosing` | bool | `true` | Typing an automatically inserted closing bracket or quote moves past it |
| `editor.autoClosing.deletePairs` | bool | `true` | Backspace between an empty automatically inserted pair deletes both characters |
| `editor.autoClosing.inStrings` | bool | `false` | Allow new pairs inside strings identified by the language grammar |
| `editor.autoClosing.plainText` | bool | `false` | Also enable pairing in plain text, unnamed buffers, and files with no recognized grammar |
| `editor.lineNumbers` | bool | `true` | Show line numbers in the gutter |
| `editor.indentGuides` | bool | `false` | Draw vertical guides at each indentation level |
| `editor.renderWhitespace` | string | `"off"` | Whitespace markers: `"off"`, `"boundary"` (leading and trailing, plus runs that are not a single space between words), `"selection"`, `"trailing"`, or `"all"` (`·` for spaces, `→` for tabs). Theme key: `editor.whitespace` |
| `editor.showTrailingNewline` | bool | `true` | Show an empty last line when the file ends with a newline |
| `editor.cursorStyle` | string | `""` | Cursor style: `"block"`, `"underline"`, or `"bar"` |
| `editor.formatOnSave` | bool | `false` | Auto-format the document via LSP on save |
| `editor.saveAllOnQuit` | bool | `false` | Add **Save All & Quit** to the **Unsaved changes** dialog. Saves modified named buffers first, then prompts **Save As** for each modified unnamed buffer. Cancelling or failing a save stops quitting; files already saved remain saved. Also in **Settings > Editor > On quit**. |
| `editor.saveAllOnQuitExceptUnnamed` | bool | `false` | Hide **Save All & Quit** whenever an unnamed buffer is open, even if it is unmodified. Only applies when `editor.saveAllOnQuit` is enabled. |
| `editor.restoreTabs` | bool | `false` | Save the split layout, divider sizes, focused group, and each group’s file tabs, pins, active tab, cursors, and scroll positions on exit, separately for each folder set or `.ttt` workspace. Restore when opening that workspace without explicit file arguments. Also in **Settings > General > Startup**. |
| `editor.insertFinalNewline` | bool | `true` | Ensure files end with a newline on load and save. Requires restart |
| `editor.trimTrailingWhitespace` | bool | `false` | Remove trailing whitespace from lines on save. Requires restart |
| `editor.focusOnOpen` | bool | `false` | Focus the editor when opening a file |
| `editor.previewTabs` | bool | `true` | Open files in a preview tab that the next opened file replaces, until the tab is kept, for example by pinning it or opening the file again; when off, every opened file gets its own tab |
| `editor.syntaxHighlight` | bool | `true` | Enable syntax highlighting |
| `editor.gitGutter` | bool | `true` | Show git change indicators in the gutter, compared against the staged version of the file (the git index) |
| `editor.inlineBlame` | bool | `false` | Show the Git author and commit age beside the current line. Status-bar blame stays visible either way |
| `editor.scrollbarGitMarks` | bool | `true` | Mark git changes on the editor's vertical scrollbar. Needs `editor.gitGutter` |
| `editor.menuBar` | bool | `true` | Show the menu bar row at the top of the window |
| `editor.transparentBackground` | bool | `false` | Leave the theme's background unset so the terminal's own background shows through. Also toggled from **Options → Transparent BG** |
| `editor.tabBarStyle` | string | `"extended"` | Tab strip: `"extended"` (three rows), `"hidden"` (one-row divider), or `"auto-hide"` (reveals on hover). Tab commands remain available. Also in **Settings > Appearance > Window** and **Options > Appearance > Tab Bar Style**. |
| `editor.gutterStyle` | string | `"compact"` | Gutter layout: `"minimal"`, `"compact"`, or `"extended"` |
| `editor.borderStyle` | string | `"rounded"` | Border style preset: `"default"`, `"rounded"`, `"sharp"`, `"double"`, `"bold"`, `"ascii"`, `"none"`. Use `"default"` or `"theme"` to defer to the active theme. |
| `editor.selectionStyle` | string | `"background"` | Selection highlight style: `"background"` (use theme's selection background) or `"invert"` (invert foreground and background colors) |
| `editor.fullLineSelection` | bool | `false` | Extend the selection highlight to the editor's right edge on every selected line break. When off, only the selected text and one cell per selected line break are highlighted |
| `editor.bracketPairColorization` | bool | `false` | Colorize matching bracket pairs by nesting depth |
| `editor.grammars` | array | `[]` | External TextMate grammars (see [Grammars](#grammars)) |

### Language-specific wrapping

**Options > Markdown** and **Settings > Markdown** expose the Markdown `wordWrap` and `wordWrapColumn` overrides. Word Wrap offers Use Editor Default, On, and Off. Source Wrap Width (called Wrap width in Settings) offers Use Editor Default, Pane Width (`0`), and Custom (a positive column limit). Preview Wrap Width controls rendered Markdown separately through `markdown.wrapWidth`.

Each wrap field resolves independently: language override → global setting → built-in default. The global defaults are `wordWrap: false`, `wordWrapColumn: 0`, and `wordWrapBreak: "word"`. When no Markdown override entry exists, Markdown enables wrapping by default through `languageOverrides.markdown.wordWrap: true`, while inheriting the global width and break mode. Existing Markdown override entries are preserved, including empty entries and width-only overrides. Set that override to `false` to disable Markdown wrapping, or use an empty `"markdown": {}` entry to inherit all global wrap settings.

```json
{
  "editor": {
    "wordWrap": true,
    "wordWrapColumn": 0,
    "languageOverrides": {
      "typescript": { "wordWrapColumn": 80 },
      "markdown": { "wordWrapColumn": 65 },
      "log": { "wordWrapBreak": "character" }
    }
  }
}
```

With a global column of `80`, a Markdown override of `0` instead wraps at the pane width. Explicit `wordWrap: false` disables wrapping for that language. The global Word Wrap toggle leaves language overrides in place. Effective settings update on tab switches, language detection changes, and settings reload, without requiring LSP. Large-file safeguards still apply; diff wrapping and rendered `markdown.wrapWidth` remain separate. See [Soft Wrapping](/guides/editor/#soft-wrapping) for details.

### Auto surround

Selection wrapping is enabled by default, including in plain text and with syntax highlighting disabled. Typing `(`, `[`, `{`, a single or double quote, or a backtick wraps a nonempty selection with its matching pair. The inner text stays selected: pressing `(` twice produces `((word))`. Multiline and multiple selections are supported, and each keypress is one undo step. Other characters replace the selection as usual.

Turn off **Editor → Surround selected text**, or set `editor.autoSurround.enabled` to `false`, to disable wrapping. This is independent of auto-closing while typing without a selection.

Advanced settings can add pairs globally or per language. Characters such as `*` and `%` are opt-in because they have language-specific uses (Markdown emphasis and Batch variable expansion), and otherwise keep their ordinary selection-replacement behavior. Empty `extraPairs` is omitted from saved settings. Each pair must contain exactly two single, non-whitespace characters; multi-character delimiters are rejected. To produce Markdown `**word**`, add `["*", "*"]` and press `*` twice.

```json
{
  "editor": {
    "autoSurround": {
      "enabled": true,
      "extraPairs": [["«", "»"]]
    },
    "languageOverrides": {
      "markdown": {
        "autoSurround": { "extraPairs": [["*", "*"], ["_", "_"]] }
      },
      "bat": {
        "autoSurround": { "extraPairs": [["%", "%"]] }
      },
      "go": {
        "autoSurround": { "enabled": false }
      }
    }
  }
}
```

A language override inherits `enabled` unless explicitly set. Its extra pairs add to global extras; when extra pairs share an opener, the last language entry wins, followed by the last global entry. Built-in pairs cannot be replaced. Overrides use the selected language, or the detected language when selection is automatic, including `bat` for `.bat` and `.cmd` files.

### Auto closing

Bracket and quote insertion are independently opt-in. Enable `editor.autoClosing.brackets` to get bracket pairing, skipping of generated closers, and paired Backspace deletion. These settings also appear under **Editor → Auto closing** in the settings editor and apply immediately.

Pairs are inserted only at the end of a line, before whitespace, or before `)`, `]`, or `}`. Pasted text stays literal. Selection wrapping is controlled separately by `autoSurround`. Backticks are not auto-closed. Existing brackets and quotes are never skipped or deleted as generated pairs. Undo, redo, file reloads, and edits outside the pane clear generated-pair tracking; restored pairs are treated as existing text.

String detection uses the language grammar independently of theme colors and whether syntax coloring is enabled. If multiline context is still being tokenized, new pairs are suppressed until it catches up, unless `inStrings` is enabled. Without a recognized grammar, `inStrings` has no effect. Skipping generated closing quotes works with `inStrings` disabled; escaped quotes stay literal.

## Explorer

All Explorer options below are available in **Settings > Explorer**, grouped under **Files** and **Appearance**.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `explorer.showHidden` | bool | `true` | Show hidden files (dot-prefixed) in the file explorer |
| `explorer.showGitIgnored` | bool | `true` | Show gitignored files in the file explorer |
| `explorer.gitStatusColors` | bool | `true` | Color files and folders in the file explorer by their git status (modified, new, deleted, conflicted). Colors come from the theme's `warning`, `success`, `danger`, and `conflict` colors |
| `explorer.dimStagedGitColors` | bool | `false` | Render staged changes in a dimmed version of their status color, telling them apart from pending ones. Off by default: the Changes panel already separates staged from unstaged, and the extra shades make the explorer busier. Needs `explorer.gitStatusColors` |
| `explorer.autoReveal` | bool | `false` | Expand the file explorer to the active file and select it whenever the active file changes. **Explorer: Reveal Active File** does the same on demand |
| `explorer.compactFolders` | bool | `true` | Show a folder whose only entry is another folder as one row, such as `src/main/java`. Expanding the row opens the whole chain. Right-clicking a segment acts on that folder; other actions on the row apply to the deepest folder |
| `explorer.folderIcons` | bool | `false` | Show an icon on folders, with their own glyph for common names such as `.git`, `node_modules`, `docs` or `tests`. Needs `appearance.icons` set to `"nerd-font"`. Files shift right by the width of the chevron so icons stay in one column |
| `explorer.useTrash` | bool | `true` | Move deleted files and folders to system Trash. Linux and FreeBSD require `gio` from GLib; Android is unsupported. Failed Trash operations report an error without deleting permanently. Set to `false` for permanent deletion with an explicit warning. Available under **Settings > Explorer > Files** |

## Quick Open

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `quickOpen.showHidden` | bool | `false` | Show dot-prefixed files and directories in Go to File |
| `quickOpen.showGitIgnored` | bool | `false` | Show Git-ignored files in Go to File |

Set these independently in **Settings > Sidebar > Quick Open**. Hidden files still respect Git ignore rules unless `showGitIgnored` is enabled; showing Git-ignored files does not include hidden paths unless `showHidden` is enabled. `.git` files and directories always stay excluded. These options do not affect Explorer or workspace text search.

## Sidebar

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `sidebar.panelOrder` | string[] | built-in order | Initial sidebar panel-header order. Unknown plugin panel IDs are retained until that plugin loads. |
| `sidebar.width` | int | `30` | Initial sidebar width in columns. |
| `sidebar.commitHistoryHeight` | int | proportional | Initial height of the commit history in the Changes panel, in rows. |
| `sidebar.tabStyle` | string | `"label"` | How the Explore, Find, Changes, Outline and Plugins tabs appear: `"label"`, `"label-icon"` or `"icon"`. Glyphs follow `appearance.icons`. A plugin panel uses the [`icon` it registers](/guides/plugin-authoring/#sidebar-icons) and shows only its title without one. Also in **Settings > Sidebar > Look** and **Options > Appearance > Sidebar Tab Style**. |

These are starting values. Once you drag a header, resize the sidebar, the commit history, or the panel, the new layout is saved to `state.json` next to `settings.json` and takes precedence. Delete `state.json` to return to these values.

The sidebar starts on the left. Open its **⋮** menu and choose **Dock Sidebar Right** or **Dock Sidebar Left** to switch sides. Both commands are also available in the command palette. The choice is saved only in `state.json`. Deleting that file returns the sidebar to the left.

## Panel

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `panel.position` | string | `"bottom"` | Where the panel (terminal, diagnostics, output) is initially docked: `"bottom"` or `"right"`. **Dock Panel Right/Bottom** saves the choice to `state.json`, which takes precedence. |
| `panel.restoreVisibility` | bool | `false` | Start with the panel open or closed as it was left. Whether the panel is open is always saved to `state.json`, so turning this on applies at the next launch. When the panel reopens on the Terminal tab and no panel terminal exists, a shell starts; focus stays in the editor. Off: the panel starts closed and no shell starts, while its size and position are still restored. Also in **Settings > General > Startup**. |

## Welcome

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `welcome.showOnHome` | bool | `false` | Start on the welcome page instead of opening `$HOME` when ttt runs there with no arguments, as desktop launchers do. `ttt --welcome` does the same from anywhere. Also in **Settings > General**. |
| `welcome.favorites` | string[] | `[]` | Folders listed on the welcome page, opened with one click. `~` is expanded; missing folders are skipped. **Add to Favorites** / **Remove from Favorites** in an Explorer root's right-click menu (or **Welcome: Add/Remove Folder to/from Favorites** in the palette) update it automatically. |
| `welcome.recentFolders` | bool | `true` | Save opened folders in `state.json` and show them on the welcome page. Turning this off immediately removes the saved history. Also in **Settings > General**. |

Below the favorites, the welcome page lists the last 10 folders opened under **Recent**, most recent first. ttt keeps the history in `state.json`, so a `settings.json` in a dotfiles repo is not rewritten every time you open a folder. Favorites and folders that no longer exist are left out.

## Update

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `update.startupCheck` | bool | `false` | When enabled, check for a newer ttt release at startup. Off by default. `--exec` skips the check. Also in **Settings > General**. |
| `update.startupCheckInterval` | string | `"daily"` | How often an eligible startup runs the check: `"daily"` (at most once every 24 hours) or `"everyLaunch"`. Used only when `update.startupCheck` is enabled. Also in **Settings > General**. |

The last attempt is stored as `lastUpdateCheckAt` in `state.json`, not in `settings.json`, so a shared settings file does not reset the interval. A startup check only opens the existing Check for Updates dialog when a newer release is available. Installation and restart stay explicit actions in that dialog. A failed lookup or an already-current release is recorded and stays quiet. If a newer release cannot be shown because another dialog is open, the attempt is not recorded and the next launch can try again.

## Git

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `git.fileView` | string | `"list"` | Show working-tree and expanded commit files as a compact `"tree"` or full-path `"list"` |
| `git.pollInterval` | integer | `5` | Seconds between fallback status refreshes while Changes or a Current Changes tab is visible. Use a positive value. Metadata events and manual refreshes trigger separate status refreshes. |

## Terminal

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `terminal.shell` | string | `""` | Shell command (empty uses system default) |
| `terminal.args` | string[] | omitted | Arguments passed to `terminal.shell` unchanged, for example to run a program instead of an interactive shell. Setting it skips `terminal.shellIntegration` |
| `terminal.padding_x` | int | `1` | Blank columns on each side of terminal text, before the scrollbar; `0` removes both margins. Applies immediately. The settings UI rejects negative values; negative values in `settings.json` become `0`. Narrow panels reduce padding equally to preserve terminal content |
| `terminal.ctrlVPastes` | bool | `true` | Paste with Ctrl+V. Set to `false` to send `^V` to the terminal program. Ctrl+Shift+V always pastes when reported distinctly by the outer terminal |
| `terminal.forwardShortcuts` | bool | `false` | Forward reserved TTT shortcuts and chord prefixes directly to the focused terminal. When false, TTT takes priority and Ctrl+K forwards the next modified key while plain/Shift-only continuations complete TTT chords. Applies immediately; available in General → Keyboard beside the editable forwarding shortcut |
| `terminal.scrollback` | int | `1000` | Number of scrollback lines to retain |
| `terminal.selectionStyle` | string | `"background"` | Selection highlight style: `"background"` (use theme's selection background) or `"invert"` (invert foreground and background colors) |
| `terminal.shellIntegration` | bool | `true` | Start bash with an rcfile that loads `~/.bashrc` and adds OSC 133 prompt marks, so resizing redraws the prompt without leaving copies. Needs bash 4.4+; skipped when `terminal.args` is set. Applies to new terminal tabs |

## LSP

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `lsp.enabled` | bool | `true` | Enable LSP support |
| `lsp.hover` | bool | `true` | Show hover information from the language server when the mouse rests over code. `editor.hover` (Ctrl+K I) works regardless |
| `lsp.providerGracePeriod` | int | `100` | Milliseconds to wait for the primary after another server finds a navigation target. Set to `0` to use the first useful reply immediately. |
| `lsp.hoverDelay` | int | `500` | Milliseconds to wait before showing hover information |
| `lsp.inlayHints` | bool or null | `null` | Global override for inlay hints. `true` or `false` overrides per-server and per-language settings; omitted or `null` uses those settings, with hints off when none enable them. See [Inlay hints](/guides/lsp/#inlay-hints). |
| `lsp.semanticTokens` | bool | `false` | Color identifiers from the language server's semantic tokens. `false` sends no semantic token requests and clears the tokens already shown. See [Semantic tokens](/guides/lsp/#semantic-tokens). |
| `lsp.shareServers` | bool | `true` | Use one language server for all open folders and files. `false` starts one per folder, or one per project for files opened without a folder. Servers with a non-empty `rootMarkers` start one per project either way ([Project roots](/guides/lsp/#project-roots-the-rootmarkers-field)) |
| `lsp.saveOnRename` | bool | `false` | Auto-save files affected by a rename operation |
| `lsp.codeActionsOnSave` | string[] | `[]` | Code actions to run before save (e.g. `"source.organizeImports"`) |
| `lsp.notifyAvailability` | bool | `true` | Suggest setting up a language server when one is available |
| `lsp.notifyMissingServer` | bool | `true` | Warn when a configured language server executable is missing |
| `lsp.servers` | object | `{}` | Map of server key to `{ "command": [...], "languages": {...} }`. Configured from [Language Tools](/guides/lsp/#language-tools) or by LSP plugins (e.g. `lsp-go`, `lsp-typescript`). The optional `languages` field maps file extensions to language IDs for servers handling multiple file types. When several servers list the same extension, the optional `order` (default `0`, lower first, then server key) picks the primary. All matching servers [provide completions, diagnostics, navigation targets, references, document symbols, hover information and interactive code actions](/guides/lsp/#additional-completion-providers). The optional `rootMarkers` field lists files or globs, in priority order, that mark a project root; each root gets its own server ([Project roots](/guides/lsp/#project-roots-the-rootmarkers-field)). The optional `initializationTimeout` sets the initialize timeout in milliseconds (default `30000`; non-positive or unrepresentable values use the default), without changing ordinary request timeouts. The optional `idleTimeout` sets how long a root's server stays up after its last document closes, in milliseconds (default `300000`; non-positive or unrepresentable values use the default), so heavy servers can stay warm between editing sessions while light ones stop sooner. The optional `initializationOptions` object is sent with the `initialize` request and the optional `settings` object with `workspace/didChangeConfiguration`; `settings` also answers the server's `workspace/configuration` requests ([Server options](/guides/lsp/#server-options-initializationoptions-and-settings)). The optional `semanticTokenTypes` object maps the server's own semantic token types to standard ones ([Mapping token types](/guides/lsp/#mapping-a-servers-own-token-types)). |

## Debug adapters

`debug.adapters` defaults to `{}`. Use [Language Tools](/guides/debugging/#set-up-an-adapter) to add an adapter or configure one manually. Each key names a `type` in a [workspace launch configuration](/reference/launch/). For example, this entry describes a GDB adapter for C and C++:

```json
{
  "debug": {
    "adapters": {
      "gdb": { "command": ["gdb", "-i", "dap"], "languages": ["c", "cpp"] }
    }
  }
}
```

| Adapter field | Meaning |
| --- | --- |
| `command`, `cwd`, `env` | Adapter executable and arguments, optional working directory, and environment overrides. |
| `transport` | `stdio` (default), `server` (command contains `${port}`, requires `lsof` on Unix to verify the adapter connection), `listen` (capture the address from output using `addressPattern`), or `tcp` (use `address`). |
| `languages` | Language IDs associated with the adapter. |
| `markers` | Filename globs, such as `go.mod` or `*.csproj`, matched against the workspace folder's top-level entries. A match marks the adapter as detected when creating a launch file. |
| `configurations` | Launch configurations that **Configure** writes to a new launch file. Each entry's `type` is set to the adapter name; `name` defaults to the adapter name and `request` to `launch`. Placeholders are kept as written. |
| `provider` | Defaults to `generic`. Adapter-specific hooks use an explicit `delve`, `jsdebug`, or `debugpy` value. |
| `overrides.evaluateForHovers` | Optional boolean overriding the adapter's advertised hover evaluation capability. Omit to follow the adapter, use `true` to enable runtime value hovers, or `false` to disable them. Applies to all providers and child sessions. |
| `fileLaunch` | Optional launch arguments for a single file. Recipes support `${file}`, `${fileDirname}`, and `${workspaceFolder}`. |
| `fileLaunchOverrides` | Ordered entries with a filename glob in `pattern` and replacement fields in `arguments`. The first matching glob applies. |

Workspace targets come from `.ttt/launch.json`, with `.vscode/launch.json` as a fallback. The generic provider passes adapter-specific arguments through and expands `${workspaceFolder}`. Task execution and interactive input substitution are unsupported.

For a GDB process picker, add the following entry to the launch file's `configurations` array. Use a numeric PID to select a known process directly. Adapters that name their PID argument `processId` accept the same picker placeholder in that field.

```json
{
  "name": "Attach GDB",
  "type": "gdb",
  "request": "attach",
  "pid": "${command:pickProcess}"
}
```

To attach to a running gdbserver, replace `pid` with `"target": "127.0.0.1:2345"` and supply `program` for the local binary with debug symbols. The sidebar's Detach action requests that the adapter leave the target running. When the *DAP adapter itself* is already listening, configure its `debug.adapters` entry with `"transport": "tcp"` and `"address": "host:port"`.

Local stdio adapters and adapters using a ttt-owned private socket can use DAP `runInTerminal` to open the debuggee in ttt’s integrated terminal. The request supplies the working directory, literal argument list, and environment overrides. A null environment value removes an inherited variable. External terminal requests and shell-interpreted arguments are unsupported. TCP adapters cannot start local terminal processes.

Adapters can request a child session with `startDebugging`. Each child reconnects to the same adapter endpoint or starts another instance of the configured stdio command. Breakpoints are shared, while stepping and variable inspection use the session that stopped.

The `delve` provider supports local PID attach, headless server attach, and Go launches with `console` set to `"integratedTerminal"` or `"externalTerminal"`. The `jsdebug` provider supports Node and source-mapped TypeScript. To attach by PID, start Node with a loopback inspector and set `port` if it differs from 9229. The `debugpy` provider uses the workspace’s `.venv` interpreter when available and accepts a `python` override. Use `${python}` in the adapter command to run debugpy with that interpreter.

## Search

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `search.debounce` | int | `350` | Milliseconds to debounce global search and explorer filter input |

## Plugins

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `plugins.enabled` | bool | `true` | Enable the plugin system. When `false`, no plugins are loaded and the Plugins sidebar tab is hidden. |
| `plugins.systemDir` | string | `""` | Optional absolute path to administrator-managed plugins. User and workspace plugins take precedence. Shared approvals are read from `plugins.ttt.json` inside this directory; disabling remains per user. Requires restart. |
| `plugins.selectionStyle` | string | `"invert"` | Selection highlight style inside plugin panels, tabs and dialogs: `"invert"` (invert foreground and background colors) or `"background"` (use theme's selection background). Inverted selections stay visible on a plugin's highlighted rows. |

## Markdown

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `markdown.wrapWidth` | int | `80` | Maximum columns for rendered prose in Markdown previews, Commit Details, and plugin Markdown widgets. Set a positive integer in Options > Markdown > Preview Wrap Width or Settings > Appearance > Markdown > Wrap width |
| `markdown.rememberViewState` | bool | `true` | Remember the last preview/source choice across restarts and use it for all newly opened Markdown files. Available in Settings > Markdown and Options > Markdown. When disabled, files open in source view and the saved choice is left unchanged |

## Autocomplete

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `autocomplete.enabled` | bool | `true` | Enable LSP-powered autocompletion |
| `autocomplete.autoSuggest` | bool | `true` | Show completions automatically as you type |
| `autocomplete.pathCompletion` | bool | `true` | Suggest filesystem paths starting with `./` or `../` when LSP has no suggestions. Paths are relative to the workspace, or the open file’s directory in a file-only window. Enables absolute path completion when that option is on. |
| `autocomplete.absolutePathCompletion` | bool | `false` | Also suggest absolute filesystem paths; requires `autocomplete.pathCompletion` |
| `autocomplete.debounce` | int | `150` | Milliseconds to wait after typing before requesting completions |
| `autocomplete.signatureHelp` | bool | `true` | Show function signature help on `(` and `,` |

## Display language

See [Languages](/guides/languages/) for available packs, installation steps, and switching back to English.

Open **Settings → Languages** to download a pack. Select it in the **Display language** selector above the table and restart ttt to apply it. Both **Change Display Language** and **Settings → General → Display language** list installed packs and built-in English. Choose **Download more languages…** in either picker to browse the registry. Missing or stale translations fall back to English per message.

```json
{
  "language": {
    "locale": "es",
    "autoUpdate": true,
    "packs": [{
      "locale": "es",
      "name": "Español",
      "path": "languages/es.json",
      "source": "languages/en.json",
      "tttVersion": "1.12.0"
    }]
  }
}
```

`language.packs` is maintained by plugin installation. For a manual catalog, provide `locale`, `name`, and `path`; `source` (a flat English catalog snapshot) and `tttVersion` are optional. Relative paths resolve from the ttt configuration directory; absolute paths also work. Plugin-managed entries additionally store `sourceCommit`, their plugin/repository identity, and cache metadata; leave those fields intact. English catalogs referenced by `sourceCommit` are cached once per commit and shared across installed languages. Automatic updates apply to plugin-managed packs from public GitHub repositories. Omitting `autoUpdate` means enabled; explicit `false` disables downloads. See [Language packs](/guides/plugin-authoring/#language-packs) for the file formats and version behavior.

## Grammars

ttt embeds TextMate grammars for over 120 languages. `editor.grammars` adds more, or replaces a built-in one, from TextMate grammar files in JSON format (`.tmLanguage.json`). Most VS Code language extensions ship one.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `path` | string | yes | Grammar file, relative to the config directory (`~/.config/ttt/`) unless absolute. |
| `language` | string | no | Language name shown in the status bar. Defaults to the grammar's `name`. |
| `fileTypes` | string[] | no | File extensions or exact file names, such as `zig` or `Justfile`. Defaults to the grammar's `fileTypes`. |
| `plugin` | string | no | Set by ttt on entries a plugin installed. Uninstalling that plugin removes the entry and its file. |

```json
{
  "editor": {
    "grammars": [
      { "path": "grammars/zig.tmLanguage.json", "fileTypes": ["zig", "zon"] }
    ]
  }
}
```

Entries earlier in the list take precedence over later ones, and all of them take precedence over the embedded grammars, so an entry whose file types match a built-in language replaces it. Grammars can include each other across sources: an embedded Markdown grammar highlights a fenced block with an external grammar, and an external grammar can include an embedded one. A grammar file that is missing or invalid is skipped and reported in the Output panel.

Plugins can contribute grammars too. Installing one copies its grammar files into `~/.config/ttt/grammars/` and adds entries here (see [Grammar plugins](/guides/plugin-authoring/#grammar-plugins)).

## Applications

Programs to launch from the **Apps** sidebar tab. An empty Apps tab shows an **Add App** button; the dialog opens only when you choose Add App from the button, palette or menu. Apps are saved in `settings.json`. Each app row has a **⋮ → Remove App** action that removes its definition, palette entry and Explorer shortcut. Running terminals stay open; if saving the removal fails, the definition remains available. Use the search field above the list to filter by name; typing is debounced. Each app gets a command palette entry that can be bound to a key. Its title is `App: <command-text>` when provided, otherwise `App: <name>`. The `App:` category prefix is added automatically; leave it out of `command-text`. The app list, Open with picker and terminal tab continue to use `name`. An app opens in a terminal, as an editor tab by default. Launching an app that is still running focuses its tab. Once it exits, launching it again starts a new run and preserves any retained output tab. Apps that use `{file}` have a separate terminal for each file, shared with Explorer and the current-file picker. Enable **Show in Explorer Open with** to add the app to the right-click menu for files and folders, including workspace roots. Open with uses the clicked path without changing the current file tab; each app/path pair has its own terminal. The menu also has **Add App**, with Open with enabled by default.

To open the current document independently of Explorer selection, run **File: Open Current File With…** from the command palette, search for an app by its configured name, and press Enter. This picker lists all configured apps; `openWith` only controls Explorer submenu shortcuts. It uses the current saved file path (or the last file tab when an app tab is in front). When no saved document is available, the app still launches and file-dependent arguments are omitted. External apps read the file on disk; this does not save unsaved edits automatically.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `applications[].name` | string | — | Name shown in the Apps tab and used as the tab title. Must be unique. |
| `applications[].command-text` | string | `name` | Optional palette label, such as `"Preview Markdown"`. The palette shows `App: Preview Markdown`; blank values use `App: <name>`. The `App:` prefix is automatic. The command ID remains `apps.run:<name>` and existing keybindings keep working. |
| `applications[].command` | string | — | Executable name or path, such as `"ttt"` or a full path containing spaces. This is always passed directly to the process launcher; put arguments in `args`. |
| `applications[].args` | string[] | omitted | Optional ordered arguments. Each array entry is one argument, with `{file}`, `{dir}` and `{workspace}` replaced as literal paths. Entries containing `{file}` are omitted when no file can be resolved; static arguments keep their order. Missing or empty `args` launches the executable without arguments. Shell syntax requires an explicit shell, such as `"command": "sh", "args": ["-c", "make test \| tee results.txt"]`. |
| `applications[].icon` | string | Apps icon | Optional glyph shown as-is beside the app name and on its editor tab. This is the only per-app icon setting; choose a glyph supported by your terminal font. If omitted, the default Apps icon follows the plain/Nerd Font setting. |
| `applications[].openWith` | bool | `false` | Include the app in Explorer’s **Open with** submenu. |
| `applications[].cwd` | string | workspace root | Working directory. Accepts the same placeholders, unquoted. |
| `applications[].location` | string | `"editor"` | `"editor"` opens the app as an editor tab, `"panel"` in the docked terminal. |
| `applications[].padding_x` | int | `1` | Number of character columns on each side of this app’s terminal content, in either editor tabs or the dock. Set `0` for no padding. This overrides global `terminal.padding_x` for the app and applies to its existing terminals when settings are reloaded. |
| `applications[].keepOpen` | bool | `false` | Keep the tab and its output after the program exits. When omitted from JSON, the tab closes when the program exits. The Add App dialog enables this option by default. |

**Example:**

```json
{
  "applications": [
    { "name": "edamame", "command": "edamame", "args": ["{file}"], "command-text": "Preview Markdown", "icon": "E", "openWith": true },
    { "name": "lazygit", "command": "lazygit", "cwd": "{workspace}" },
    { "name": "btop", "command": "btop", "location": "panel" },
    { "name": "tests", "command": "make", "args": ["test"], "keepOpen": true }
  ]
}
```

## Formatters

Configure common formatters through [Language Tools](/guides/lsp/#language-tools), or set custom commands in `settings.json`. External code formatters are configured per file extension. Each formatter receives the buffer content via stdin and must write the formatted output to stdout. Use `{file}` as a placeholder for the file path (needed by formatters like prettier for filetype detection).

If a formatter produces empty output for a nonempty document, ttt rejects the result and reports a formatting error instead of replacing the document with empty text. This also applies when final-newline handling makes the output empty.

External formatting runs synchronously with a five-second timeout. If the formatter times out, ttt stops it, discards any partial output, and shows a warning. Format on save continues saving your edits without formatting or falling back to LSP formatting.

When `editor.formatOnSave` is `true`, external formatters take priority over LSP formatting. If no external formatter is configured for the file type, LSP formatting is used as a fallback.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `formatters.<ext>` | string | — | Formatter command for files with this extension. `<ext>` is the extension without the dot (e.g. `go`, `js`, `py`). |

**Example:**

```json
{
  "formatters": {
    "go": "gofmt",
    "lua": "stylua -",
    "js": "prettier --stdin-filepath {file}",
    "py": "black -"
  }
}
```

**Keybinding:** `Ctrl+L F` runs the external formatter. `Ctrl+L E` runs the LSP formatter.

## Full Example

```json
{
  "version": 1,
  "theme": "default-dark",
  "debugMode": false,
  "appearance": {
    "icons": "none",
    "scrollbarGlyphs": "blocks",
    "colorDepth": "auto",
    "pointerShapes": true,
    "highlightActiveGroupBorder": true,
    "highlightDividers": true
  },
  "editor": {
    "tabSize": 4,
    "insertSpaces": true,
    "wordWrap": false,
    "wordWrapColumn": 0,
    "languageOverrides": {
      "markdown": { "wordWrap": true }
    },
    "diffMode": "split",
    "diffContext": "changes",
    "diffWordWrap": false,
    "diffHighContrast": false,
    "diffEmphasizeCollapsedRows": false,
    "diffSigns": false,
    "diffSignsColor": true,
    "diffGutterHighlight": true,
    "diffColorGutterNumbers": false,
    "diffScrollbarGitMarks": false,
    "autoIndent": true,
    "autoDedent": true,
    "lineNumbers": true,
    "cursorStyle": "",
    "formatOnSave": false,
    "insertFinalNewline": true,
    "trimTrailingWhitespace": false,
    "focusOnOpen": false,
    "syntaxHighlight": true,
    "gitGutter": true,
    "inlineBlame": false,
    "menuBar": true,
    "tabBarStyle": "extended",
    "gutterStyle": "compact",
    "borderStyle": "rounded",
    "selectionStyle": "background",
    "bracketPairColorization": false,
    "fullLineSelection": false
  },
  "quickOpen": {
    "showHidden": false,
    "showGitIgnored": false
  },
  "search": {
    "debounce": 350
  },
  "explorer": {
    "showHidden": true,
    "showGitIgnored": true,
    "gitStatusColors": true,
    "dimStagedGitColors": false,
    "autoReveal": false,
    "compactFolders": true,
    "folderIcons": false,
    "useTrash": true
  },
  "sidebar": {
    "panelOrder": ["explorer", "search", "changes", "outline"]
  },
  "git": {
    "fileView": "list",
    "pollInterval": 5
  },
  "terminal": {
    "padding_x": 1,
    "shell": "/bin/zsh",
    "scrollback": 1000,
    "forwardShortcuts": false,
    "selectionStyle": "background"
  },
  "lsp": {
    "enabled": true,
    "hover": true,
    "hoverDelay": 500,
    "providerGracePeriod": 100,
    "saveOnRename": false,
    "notifyAvailability": true,
    "notifyMissingServer": true,
    "codeActionsOnSave": [
      "source.organizeImports",
      "source.fixAll"
    ]
  },
  "autocomplete": {
    "enabled": true,
    "autoSuggest": true,
    "pathCompletion": true,
    "absolutePathCompletion": false,
    "debounce": 150,
    "signatureHelp": true
  },
  "plugins": {
    "enabled": true,
    "selectionStyle": "invert"
  },
  "formatters": {
    "go": "gofmt",
    "lua": "stylua -",
    "js": "prettier --stdin-filepath {file}",
    "py": "black -"
  }
}
```
