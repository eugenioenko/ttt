---
title: Plugin Authoring
description: Complete guide to creating plugins for TTT.
---

TTT supports Lua plugins that can render panels in the sidebar and bottom panel using either a widget-based API or raw cell drawing. Plugins run inside a sandboxed Lua 5.1 VM with no file system or network access by default — all capabilities are gated behind a permission system that users approve on first load.

## Getting Started

### Directory Structure

Plugins live in one of two locations:

- **Global:** `~/.config/ttt/plugins/<plugin-name>/` — available in all sessions. `~/.config/ttt` is the default [config directory](/reference/settings/#config-directory); use yours if another one is active.
- **Workspace-local:** `<workspace-root>/plugins/<plugin-name>/` — scoped to a specific project. The workspace root is the primary folder opened by ttt.

If a plugin with the same name exists in both locations, the global one takes precedence.

Each plugin is a directory containing a manifest file and Lua source files or declarative contributions:

```
~/.config/ttt/plugins/my-plugin/
  plugin.ttt.json    # manifest (required)
  init.lua           # entry point (referenced by manifest)
```

### Manifest

Every plugin requires a `plugin.ttt.json` manifest file at the root of its directory:

```json
{
  "name": "my-plugin",
  "displayName": "My Plugin",
  "description": "A short description of what this plugin does",
  "version": "1.0.0",
  "author": "Your Name",
  "entry": "init.lua",
  "api": 1,
  "permissions": {
    "panel.sidebar": true
  }
}
```

| Field         | Type   | Required | Description                                         |
|---------------|--------|----------|-----------------------------------------------------|
| `name`        | string | yes      | Unique plugin identifier. Must match directory name. Used for the install directory, registry key, and panel IDs — keep it stable and kebab-case. |
| `displayName` | string | no       | Human-facing name shown in the plugin list, approval dialog, and detail view. Falls back to `name` when omitted. |
| `description` | string | no       | Shown in the plugin list dialog.                    |
| `version`     | string | no       | Semver version string.                              |
| `author`      | string | no       | Plugin author name.                                 |
| `entry`       | string | yes      | Path to the Lua entry point, relative to the plugin directory. Optional when the plugin declares `grammars`, `themes`, or `languages`. |
| `api`         | number | no       | Plugin API version the plugin targets. Defaults to `1` when omitted. The editor refuses to load plugins that target a newer API than it supports. |
| `permissions` | object | no       | Object declaring required permissions (see [Permissions Reference](#permissions-reference)). |
| `grammars`    | array  | no       | TextMate grammars the plugin contributes (see [Grammar plugins](#grammar-plugins)). |
| `themes`      | array  | no       | Theme JSON files the plugin contributes (see [Theme plugins](#theme-plugins)). |
| `languages`   | array  | no       | Interface translation catalogs (see [Language packs](#language-packs)). |

### Minimal Example

`~/.config/ttt/plugins/hello/plugin.ttt.json`:

```json
{
  "name": "hello",
  "entry": "init.lua",
  "permissions": { "panel.sidebar": true }
}
```

`~/.config/ttt/plugins/hello/init.lua`:

```lua
local ttt = require("ttt")

ttt.register({
  sidebar = {
    title = "Hello",
    render = function(panel)
      panel:label("Hello from a plugin!")
    end,
  },
})
```

### TypeScript and JSX

You can also write plugins in TypeScript. The experimental [ttt-plugins-ts SDK](https://github.com/eugenioenko/ttt-plugins-ts) provides types for part of the plugin API and optional JSX for native TTT widgets. Here is the same sidebar in `main.tsx`.

```tsx
import * as ttt from "ttt";
import { h, view } from "ttt-plugins-ts/jsx";

ttt.register({
  sidebar: {
    title: "Hello",
    render: view(() => <label text="Hello from a plugin!" />),
  },
});
```

Follow the [SDK setup instructions](https://github.com/eugenioenko/ttt-plugins-ts#start-a-plugin) to compile `main.tsx` to Lua 5.1. Put the generated `init.lua` beside the same `plugin.ttt.json` shown above. TTT runs the bundle in its Lua sandbox with the permissions from the manifest. Users can install the plugin without Node.js or TypeScript.

The [counter example](https://github.com/eugenioenko/ttt-plugins-ts/tree/main/example) shows how to open a sidebar from the command palette and redraw it when a button is clicked. For a larger example, see how [PR Review TS](https://github.com/eugenioenko/ttt-plugins/tree/main/pr-review-ts) displays review threads and CI checks.

### Theme plugins

A plugin can contribute one or more ttt theme JSON files. Theme-only plugins need no Lua entry point or permissions:

```json
{
  "name": "my-themes",
  "version": "0.1.0",
  "themes": [
    { "path": "themes/dark.json", "name": "midnight" },
    { "path": "themes/light.json" }
  ]
}
```

Each entry requires a `path` relative to the plugin directory. The optional `name` defaults to the filename without its extension. Names must be unique within the plugin and must be plain filenames, without directory separators. Paths cannot escape the plugin directory, including through symlinks. Files use the [ttt theme format](/guides/themes/).

The approval dialog lists every theme. After approval, ttt copies the files into `~/.config/ttt/themes/plugins/<plugin-name>/`. **Switch Theme** lists them as `plugins/<plugin-name>/<theme-name>`; these names also work in the `theme` setting. This namespace prevents collisions with other plugins and manually installed themes. Installing a plugin does not select its theme.

Updating or reloading replaces the plugin's theme files, removes contributions dropped from its manifest, and refreshes an active theme immediately. Invalid source files leave the previously installed themes intact. Disabling keeps the installed themes available. Uninstalling removes them; if the active theme was removed, ttt switches to its default colors and saves that selection.

### Language packs

To install a pack or change the interface language, see the [Languages guide](/guides/languages/).

A language pack translates the core editor interface. It needs no Lua entry point or permissions:

```json
{
  "name": "ttt-i18n-es",
  "displayName": "Español Language Pack",
  "version": "0.1.0",
  "languages": [{
    "locale": "es",
    "name": "Español",
    "path": "messages.json",
    "sourceCommit": "e2c249393ab523cea4a5229640cd0c8ba641e13c",
    "tttVersion": "1.12.0"
  }]
}
```

`locale` is a BCP 47 language tag, such as `es`, `pt-BR`, or `zh-TW`; `name` is its native display name. Each locale can have one installed provider. English (`en`) is built in. `path` points to a flat JSON string map using the keys from `internal/i18n/en.json`, for example `{"general.save": "Guardar"}`. Paths are relative to the plugin directory and cannot escape it, including through symlinks. Catalog files are limited to 2 MiB each. Preserve named placeholders and their occurrence counts exactly; icons belong in the editor's icon definitions.

The optional `sourceCommit` identifies the full 40-character commit ID in `eugenioenko/ttt` whose `internal/i18n/en.json` was used for translation. During managed plugin installation or update, the host downloads that English catalog into `languages/sources/<commit>.json` in the config directory: `~/.config/ttt`, `$XDG_CONFIG_HOME/ttt` when that directory exists, or `TTT_CONFIG_DIR` when it is set. Installed languages referencing the same commit share one cached English file, which remains available offline. Initial installation fails if a required source cannot be obtained; a failed automatic update keeps the previous language cache.

Copying a plugin directory manually does not download its English source. If its manifest declares `sourceCommit`, download `https://raw.githubusercontent.com/eugenioenko/ttt/<commit>/internal/i18n/en.json` into the configured source cache described above before starting ttt, replacing `<commit>` with the manifest's `sourceCommit`. If that file is missing or invalid, ttt logs an error and does not install the language contribution. A pack without `sourceCommit` does not need this file. Downloading a pack from **Settings → Languages** prepares its required source automatically.

When loading a translation, ttt compares the original English value with its embedded English value. Changed or missing source values fall back to English per message. Missing, empty, unknown, or invalid-placeholder translations also fall back individually. Duplicate keys or malformed JSON reject a file and leave the previous installation intact. Without `sourceCommit`, missing-message and placeholder validation still apply.

For discovery in **Settings → Languages**, give the community registry entry the `language-pack` tag and a locale tag such as `es` or `zh-TW`. Use the native language name for `displayName`; the picker accepts the existing ` Language Pack` suffix.

After approval, ttt caches the files under `~/.config/ttt/languages/plugins/<plugin-name>/`. Installing a pack adds it to **Change Display Language** and **Settings → General → Display language** without selecting it. Selection takes effect after restarting. Disabling the plugin keeps the cached language available; uninstalling removes it and selects English if necessary. Updating or reloading replaces the bundled contributions.

`tttVersion` identifies the editor release the catalog targets, separately from the plugin's `version`. **Update languages on upgrade** (`language.autoUpdate`) defaults to on. When a newer ttt version starts, it checks installed packs from public GitHub repositories for a catalog targeting that version or later. The check runs in the background, downloads the manifest and JSON files from one pinned commit, and replaces the cache only after validation. It never updates or executes Lua code. Failed or unavailable updates keep the cached language; an updated active language takes effect after restarting. Versions without release numbers, such as `dev`, skip this check. Turn the setting off to manage updates manually with **Plugins: Update**.

The [ttt-plugins language packs](https://github.com/eugenioenko/ttt-plugins/tree/main/i18n) include common-language packs and a local Codex CLI script that compares one shared English snapshot and translates only added or changed messages. Use `make languages` to generate and `make languages-check` to validate. Per-language ignore lists and `--ignore-keys` preserve selected translations even when their English text changes. These ignored keys are skipped during generation, retaining their existing translations as approved against the new English source. Runtime loading does not read ignore lists; placeholder validation still applies. Third-party plugin UI copy is owned by each plugin and is not translated by these core catalogs.

### Grammar plugins

A plugin can add syntax highlighting for a language by shipping a TextMate grammar in JSON format. A plugin that only contributes grammars needs no Lua code and no permissions:

```
ttt-lang-zig/
├── plugin.ttt.json
└── syntaxes/
    └── zig.tmLanguage.json
```

```json
{
  "name": "ttt-lang-zig",
  "displayName": "Zig",
  "version": "1.0.0",
  "grammars": [
    { "path": "syntaxes/zig.tmLanguage.json", "language": "Zig", "fileTypes": ["zig", "zon"] }
  ]
}
```

| Field       | Type     | Required | Description |
|-------------|----------|----------|-------------|
| `path`      | string   | yes      | Grammar file, relative to the plugin directory. |
| `language`  | string   | no       | Language name shown in the status bar. Defaults to the grammar's `name`. |
| `fileTypes` | string[] | no       | File extensions or exact file names. Defaults to the grammar's `fileTypes`. |

The grammar's `scopeName` comes from the file itself. Grammars from VS Code extensions (`contributes.grammars`) work as-is; convert XML (`.tmLanguage`) or YAML grammars to JSON first.

The approval dialog lists each grammar. When the user allows the plugin, ttt copies its grammar files into `~/.config/ttt/grammars/` and adds them to the [`editor.grammars`](/reference/settings/#grammars) setting, and open files switch to the new highlighting right away. Updating or reloading the plugin copies the files again. Disabling it keeps its grammars; uninstalling removes the files and their settings entries.

A grammar whose file types match a built-in language replaces it, and other grammars that include the replaced scope (for example, Markdown code fences) use the replacement.

## Plugin Lifecycle

### Loading

1. On startup, ttt scans `~/.config/ttt/plugins/`, `<workspace-root>/plugins/`, and the optional `plugins.systemDir`, in that order, for directories containing `plugin.ttt.json`.
2. For each plugin, the manifest is parsed and permissions are compared against the user's stored approvals in `~/.config/ttt/plugins.ttt.json`. System plugins can also inherit administrator approvals from `<plugins.systemDir>/plugins.ttt.json`; see [system-wide installation and approval](/guides/plugins/#system-wide-installation-and-approval). Disabling remains per user.
3. If the plugin has been approved and its permissions haven't changed, it loads immediately: a sandboxed Lua VM is created, the entry file is executed, and `ttt.register()` wires up the panels.
4. If the plugin is new or its permissions have changed since approval, an approval dialog appears showing the requested permissions. The user can Allow or Cancel.

### Approval

When a plugin requests permissions the user hasn't approved yet, ttt shows a dialog listing each permission. Once approved, the permissions are saved to `~/.config/ttt/plugins.ttt.json` and the plugin won't ask again unless its `plugin.ttt.json` requests new permissions.

### Shutdown

When ttt exits, all plugin Lua VMs are closed. Plugins don't need cleanup logic unless they hold external resources.

### Reloading

Run **Plugins: Reload** from the command palette to reload a plugin without restarting ttt. This destroys the plugin's Lua VM, re-reads the manifest, and re-initializes. State is reset — local variables start fresh. Use **Plugins: Reload All** to reload every loaded plugin at once.

## Registration

The entry point Lua file must call `ttt.register()` to declare what the plugin provides. `ttt.register()` accepts a single table with `sidebar`, `bottom`, `commands`, `keybindings`, and/or `file_handlers` fields. A plugin can register any combination:

```lua
local ttt = require("ttt")

ttt.register({
  sidebar = {
    title = "Panel Title",
    render = function(panel) end,
    on_event = function(event) end,
    actions = { ... },
    on_action = function(command) end,
  },
  bottom = {
    title = "Output",
    render = function(panel) end,
    on_event = function(event) end,
  },
  commands = {
    { id = "myplugin.doSomething", title = "My Plugin: Do Something", handler = function() end },
  },
  keybindings = {
    { key = "ctrl+k d", command = "myplugin.doSomething" },
  },
  file_handlers = {
    { id = "pdf", extensions = { "pdf" }, magic = "%PDF-", open = function(path, tab) end },
  },
})
```

### Sidebar Panel

Sidebar panels appear in the left sidebar alongside the file explorer. Requires the `panel.sidebar` permission.

| Field       | Type     | Required | Description                                                             |
|-------------|----------|----------|-------------------------------------------------------------------------|
| `title`     | string   | yes      | Displayed as the panel's tab label.                                     |
| `icon`      | string or table | no | Tab icon for when `sidebar.tabStyle` is `"label-icon"` or `"icon"`. See [Sidebar icons](#sidebar-icons). |
| `render`    | function | yes      | Called each render frame. Receives a [panel proxy](#widget-api) object. |
| `on_event`  | function | no       | Fallback handler for key/mouse events not consumed by widgets.          |
| `actions`   | table    | no       | Array of menu entries for the panel's "..." header menu.                |
| `on_action` | function | no       | Callback when a header menu action is selected. Receives the command string. |

#### Sidebar icons

Give both forms so the tab suits the user's `appearance.icons` setting. Each must be one character; Lua 5.1 has no `\u` escape, so paste the glyph or write its UTF-8 bytes:

```lua
sidebar = {
  title = "Todo",
  icon = { plain = "T", nerd = "\238\171\176" },
  render = function(panel) end,
}
```

| `appearance.icons` | `{ plain, nerd }` | `{ plain }` | `{ nerd }` | `"T"` (string) | no icon |
|--------------------|-------------------|-------------|------------|----------------|---------|
| `nerd-font`        | nerd              | plain       | nerd       | `T`            | title   |
| `none`             | plain             | plain       | title      | `T`            | title   |

The tab shows only its title when the plugin gives no icon, or none for the current mode. An invalid value is ignored with a warning in the Output panel, and the plugin still loads. A string is used in both modes, so don't pass a Nerd Font glyph as one: it appears as a box without the font.

The `actions` array defines entries for the sidebar panel's header menu (the "..." button). Each entry uses the [menu entry format](#menu-entry-format):

```lua
sidebar = {
  title = "Docker",
  actions = {
    { label = "Refresh All", command = "refresh" },
    { separator = true },
    { label = "Prune Containers", command = "prune_containers" },
  },
  on_action = function(command)
    if command == "refresh" then
      refresh()
    elseif command == "prune_containers" then
      prune()
    end
  end,
  render = function(panel) ... end,
}
```

### Bottom Panel

Bottom panels appear in the bottom panel alongside the terminal. Requires the `panel.bottom` permission.

| Field      | Type     | Required | Description                                                    |
|------------|----------|----------|----------------------------------------------------------------|
| `title`    | string   | yes      | Displayed as the panel's tab label.                            |
| `render`   | function | yes      | Called each render frame. Receives a panel proxy object.       |
| `on_event` | function | no       | Fallback handler for key/mouse events not consumed by widgets. |

### Commands

Plugins can register commands that appear in the command palette. Requires the `commands` permission.

The palette automatically displays commands as `Plugin Name: Command Title`, using the manifest `displayName` or the registered plugin name. Existing prefixes using a colon, dash, or pipe (ignoring case and surrounding whitespace) are preserved. Command IDs and registered titles remain unchanged; palette search matches both the display title and original title.

Each command entry is a table with:

| Field     | Type     | Required | Description                              |
|-----------|----------|----------|------------------------------------------|
| `id`      | string   | yes      | Unique command ID (e.g. `myplugin.run`). |
| `title`   | string   | yes      | Display title in the command palette.     |
| `handler` | function | yes      | Function called when the command runs.    |

### Keybindings

Plugins can register keyboard shortcuts for their commands. Requires the `keybindings` permission.

Each keybinding entry is a table with:

| Field     | Type   | Required | Description                                           |
|-----------|--------|----------|-------------------------------------------------------|
| `key`     | string | yes      | Key combination string (e.g. `ctrl+k d` for a chord). |
| `command` | string | yes      | Command ID to execute when the key is pressed.        |

Use `ctrl+k <key>` chords for plugin keybindings to avoid conflicts with built-in shortcuts. Avoid `ctrl+shift` combos — they are unreliable in many terminals.

### File Handlers

A plugin can present a binary file type that ttt cannot display itself. Requires the `editor.file_handlers` permission.

Each file handler entry is a table with:

| Field        | Type     | Required | Description |
|--------------|----------|----------|-------------|
| `id`         | string   | yes      | Handler ID, unique within the plugin. |
| `open`       | function | yes      | Called as `open(path, tab)` when a matching file is opened. |
| `extensions` | table    | one of   | File extensions without the dot (`{ "pdf" }`), matched case-insensitively. |
| `magic`      | string   | one of   | Bytes the file must start with (`"%PDF-"`), at most 512. |
| `title`      | string   | no       | Name used in error messages. Defaults to `id`. |

ttt consults handlers only for files that would otherwise open as the binary file card. Text files and the images ttt displays natively (PNG, JPEG, GIF) always open normally. When several handlers match, a `magic` match wins over an `extensions` match; ties go to plugin load order, then registration order.

`open` receives the absolute file path and a `tab` table. Set `tab.render` (and optionally `tab.on_event`) exactly as you would pass them to [`ttt.open_tab`](#tttopen_tabconfig). The tab is bound to the file: it is titled with the file name, opening the same file again switches to it without calling `open`, and the `file.open` and `file.close` events fire for it.

`tab.id` is set before `open` runs: it is the tab's ID, the same absolute path. Pass it to [`ttt.focus_tab`](#tttfocus_tabid) or [`ttt.close_tab`](#tttclose_tabid) later, for example to close the viewer when its file is deleted. It is the plugin's own ID, so `ttt.open_tab` with the same `id` switches to this tab.

```lua
local ttt = require("ttt")
local sys = require("ttt.system")

ttt.register({
  file_handlers = {
    { id = "pdf", title = "PDF Viewer", extensions = { "pdf" }, magic = "%PDF-",
      open = function(path, tab)
        local info = "Loading..."
        sys.exec_async("pdfinfo", { path }, function(result)
          info = result.exit_code == 0 and result.stdout or "pdfinfo failed"
          if tab.panel then tab.panel:redraw() end
        end)
        tab.render = function(panel)
          tab.panel = panel
          panel:label(info)
        end
      end },
  },
})
```

Keep `open` fast: it runs on the UI thread. Start slow work with `sys.exec_async` and call `panel:redraw()` when it finishes. If `open` raises an error or does not set `tab.render`, the error is logged to the OUTPUT panel and the file opens as the binary card.

## ttt Module Functions

These functions are available on the `ttt` module directly:

```lua
local ttt = require("ttt")
```

### `ttt.register(config)`

Registers the plugin's panels, commands, and keybindings. See [Registration](#registration) for the full config table format.

### `ttt.log(message)` / `ttt.log(level, message)`

Log a message to the OUTPUT panel. No permission required.

```lua
ttt.log("plugin loaded")                -- defaults to "info" level
ttt.log("warn", "config not found")     -- explicit level
ttt.log("error", "connection failed")   -- error level
```

See [Logging](#logging) for details.

### `ttt.confirm(message, callback)`

Show a confirmation dialog. The callback is called (with no arguments) only if the user clicks "Allow" / confirms.

| Parameter  | Type     | Description                                       |
|------------|----------|---------------------------------------------------|
| `message`  | string   | Question or warning text shown in the dialog.     |
| `callback` | function | Called with no arguments if the user confirms.    |

```lua
ttt.confirm("Remove container 'web-app'?", function()
  -- only runs if user confirmed
  sys.exec_async("docker", {"rm", "-f", "web-app"}, function(result)
    ttt.log("Removed container")
    panel:redraw()
  end)
end)
```

### `ttt.show_info(title, entries)`

Show an informational dialog with key-value pairs.

| Parameter | Type   | Description                                          |
|-----------|--------|------------------------------------------------------|
| `title`   | string | Dialog title.                                        |
| `entries` | table  | Array of `{key = string, value = string}` tables.    |

```lua
ttt.show_info("Shortcuts", {
  { key = "r", value = "Refresh all" },
  { key = "Enter", value = "Expand / collapse" },
  { key = "Ctrl+K r", value = "Refresh (global)" },
})
```

### `ttt.notify(message[, level])`

Show a transient message in the status bar.

| Parameter | Type   | Required | Description                                                       |
|-----------|--------|----------|-------------------------------------------------------------------|
| `message` | string | yes      | The text to show.                                                 |
| `level`   | string | no       | `"info"` (default), `"warn"`, or `"error"` — controls the colour. |

```lua
ttt.notify("Formatted 3 files")
ttt.notify("aspell not found in PATH", "warn")
ttt.notify("Could not reach the server", "error")
```

Use `notify` for lightweight, non-blocking feedback (a linter's "binary missing"
hint, "added to dictionary", and so on). For anything the user must respond to,
use [`ttt.confirm`](#ttt-confirm) or [`ttt.show_info`](#ttt-show_info) instead.

### `ttt.set_status_item(side, id, text, [opts])`

Add or update a status bar segment. Requires the `commands` permission. ttt removes a plugin's status items when the plugin is uninstalled, disabled, updated or reloaded.

| Parameter | Type   | Required | Description                                                        |
|-----------|--------|----------|--------------------------------------------------------------------|
| `side`    | string | yes      | `"left"` or `"right"` — which side of the status bar.              |
| `id`      | string | yes      | Unique segment identifier (scoped per plugin: stored as `pluginName:id`). |
| `text`    | string | yes      | Text to display in the segment.                                    |
| `opts`    | table  | no       | Options table (see below).                                         |

**Options:**

| Field      | Type     | Default | Description                                      |
|------------|----------|---------|--------------------------------------------------|
| `priority` | number   | `1000`  | Lower = closer to the edge. Core segments use 100–500. |
| `on_click` | function | nil     | Callback when the segment is clicked.            |

```lua
-- Simple status item
ttt.set_status_item("left", "mode", "NORMAL")

-- With priority and click handler
ttt.set_status_item("right", "stats", "Ln 42", {
  priority = 50,
  on_click = function()
    ttt.exec_command("editor.goToLine")
  end,
})
```

### `ttt.remove_status_item(id)`

Remove a status bar segment previously added with `set_status_item`. The `id` is scoped per plugin (same `id` used when creating). Requires the `commands` permission.

```lua
ttt.remove_status_item("mode")
```

### `ttt.exec_command(id)`

Execute any registered command by its ID (the same IDs shown in the command palette). Requires the `commands` permission.

**Returns:** `true` if the command was found and executed, `false` otherwise.

```lua
local ok = ttt.exec_command("editor.undo")
if not ok then
  ttt.log("warn", "command not found")
end
```

### `ttt.list_commands()`

Return a list of all registered commands. Requires the `commands` permission.

**Returns:** An array of tables, each with `id` (string) and `title` (string) fields.

```lua
local cmds = ttt.list_commands()
for _, cmd in ipairs(cmds) do
  ttt.log(cmd.id .. " — " .. cmd.title)
end
```

### `ttt.clipboard_write(text)`

Write `text` to the system clipboard. Requires the `commands` permission.

**Returns:** nothing.

```lua
ttt.clipboard_write("copied from my plugin")
```

### `ttt.clipboard_read()`

Read the system clipboard. Requires the `clipboard.read` permission. Reading has its own permission because the clipboard may hold passwords or tokens; `ttt.clipboard_write` stays under `commands`.

**Returns:** the clipboard text as a string, or `""` when the clipboard is empty or unavailable (never `nil`). Raises a Lua error when the permission was not granted.

```lua
local text = ttt.clipboard_read()
if text ~= "" then
  ttt.notify("clipboard: " .. text)
end
```

Declare the permission in the manifest:

```json
"permissions": { "commands": true, "clipboard.read": true }
```

### `ttt.command_line` Module

A single-line, framed input docked directly above the status bar — the `:` prompt of a modal editor. It is drawn as a modal overlay, so opening it never resizes the editor underneath and the buffer does not jump.

All four functions require the `keybindings` permission: taking the command line is a keyboard-focus grab, the same class of capability as claiming a key binding.

While the command line is open it consumes **all** keys. In particular, a plugin's `key.press` listener stops receiving events until it closes — so a modal plugin goes silent for free, with no mode flag to track.

#### `ttt.command_line.show(config)`

Open the command line and move focus to it. If one is already open, it is replaced rather than stacked. The call is a no-op while another modal overlay (a dialog, the command palette, a menu) is up. Non-modal Find and Replace bars remain open underneath the command line.

| Field       | Type     | Description                                                        |
|-------------|----------|--------------------------------------------------------------------|
| `prefix`    | string   | Prompt character shown before the text. Default `":"`. Typically `":"`, `"/"`, or `"?"`. |
| `text`      | string   | Initial text. Default empty.                                       |
| `on_change` | function | Called with the full text after every edit. Use for incremental search. |
| `on_submit` | function | Called with the full text when Enter is pressed. The command line closes first. |
| `on_cancel` | function | Called when Escape is pressed. The command line closes first.      |
| `on_key`    | function | Called with a key event **before** the input handles it. Return `true` to consume the key, `false` to let it through. |

##### `on_key`: driving the prompt yourself

`on_change` and `on_submit` are enough for a "type a string, press Enter" prompt. They are not enough when the *keys themselves* are the interface — an Emacs-style incremental search binds `Ctrl+S` to "next match", `Ctrl+G` to "abort back to where I started", and Backspace to "undo the last search step, not the last character". None of those are recoverable from watching the text change.

`on_key` receives the same event table as a [`key.press`](#keypress) listener — `{ type, key, rune, mod }` — so whatever key-normalisation a plugin already has works unchanged in both places. It sees **every** key including Enter and Escape, so it can preempt `on_submit` and `on_cancel`.

```lua
ttt.command_line.show({
  prefix = "I-search: ",
  on_key = function(ev)
    if ev.key == "Ctrl-S" then
      next_match()
      return true            -- consumed; the input never sees it
    end
    return false             -- fall through to normal editing
  end,
  on_change = function(text) search(text) end,
})
```

An `on_key` that raises an error declines the key rather than consuming it, so a broken hook cannot wedge the prompt with no way to type or cancel.

```lua
local ttt = require("ttt")
local events = require("ttt.events")

events.on("key.press", function(ev)
  if ev.key == ":" then
    ttt.command_line.show({
      prefix = ":",
      on_submit = function(text)
        if text == "w" then
          ttt.exec_command("file.save")
        elseif text == "q" then
          ttt.exec_command("tab.close")
        end
      end,
    })
    return true
  end
  return false
end)
```

Incremental search, using `on_change`:

```lua
ttt.command_line.show({
  prefix = "/",
  on_change = function(query)
    highlight_matches(query)   -- runs on every keystroke
  end,
  on_submit = function(query)
    jump_to_first_match(query)
  end,
  on_cancel = clear_highlights,
})
```

Focus returns to whatever was focused before `show` — normally the editor — on submit, on cancel, and on `hide()`.

#### `ttt.command_line.hide()`

Close the command line without firing `on_submit` or `on_cancel`. No-op if none is open.

#### `ttt.command_line.set_text(text)`

Replace the current text. Fires `on_change`, exactly as typing would. No-op if no command line is open.

#### `ttt.command_line.active()`

**Returns:** `true` while a command line is open, `false` otherwise.

### `ttt.open_drawer(config)`

Open a drawer panel anchored to the left or right side of the editor. Requires `panel.drawer` permission.

| Parameter   | Type     | Required | Description                                      |
|-------------|----------|----------|--------------------------------------------------|
| `width`     | number   | no       | Initial drawer width in columns. Default: `40`.  |
| `min_width` | number   | no       | Minimum resize width in columns. Default: `20`.  |
| `side`      | string   | no       | `"left"` or `"right"`. Default: `"right"`.       |
| `render`    | function | yes      | Render function. Receives a panel proxy object.  |

```lua
ttt.open_drawer({
  width = 50,
  min_width = 30,
  side = "right",
  render = function(panel)
    panel:label("Drawer content")
  end,
})
```

### `ttt.close_drawer()`

Close the current drawer panel. No arguments. Requires `panel.drawer` permission.

```lua
ttt.close_drawer()
```

### `ttt.show_panel(area)` / `ttt.focus_panel(area)`

Show the plugin's own panel in `area`, `"bottom"` or `"sidebar"`: make it the active tab and open the area if it is hidden. Requires the `panel.bottom` or `panel.sidebar` permission, and raises an error if the plugin registered no panel there.

`show_panel` does not move focus. If the area is open and the user is typing in another of its tabs (a terminal, say), it leaves that tab in front and marks the plugin's tab with a dot (or the `»` overflow menu, when the tab is in it) until it is next shown. It returns `true` if the panel is showing.

`focus_panel` shows the panel and moves focus to it, landing on an input with `autofocus` if there is one (including one the same callback has just added). While a dialog is open it shows the panel but leaves focus in the dialog, and returns `false`; otherwise it returns `true`.

```lua
-- New output arrived: show it without interrupting the user.
ttt.show_panel("bottom")

-- The user asked to reply: focus the panel's input.
ttt.focus_panel("bottom")
```

### `ttt.open_tab(config)`

Open a custom editor tab with plugin-rendered content. Requires `panel.editor` permission.

| Parameter  | Type     | Required | Description                                       |
|------------|----------|----------|---------------------------------------------------|
| `id`       | string   | no       | Stable ID for the tab. Opening an ID that is already open switches to that tab and keeps its state; the new `render` is ignored. |
| `title`    | string   | yes      | Tab title displayed in the editor tab bar.        |
| `render`   | function | yes      | Render function. Receives a panel proxy object.   |
| `on_event` | function | no       | Fallback handler for key/mouse events not consumed by widgets. |
| `on_close` | function | no       | Called once after the tab closes, by the user or `ttt.close_tab`. It runs on the next main-loop tick, so it may open or close other tabs. Like `render`, it is ignored when the `id` is already open. |
| `focus`    | boolean  | no       | Default `true`: move keyboard focus into the tab, landing on an input with `autofocus` if it has one. Pass `false` to open or switch to the tab and leave focus where it is (in a sidebar list the user is browsing, say). |

Returns the tab's ID: the `id` you passed, or the title when you passed none.

Focus moves even when `open_tab` runs from a click in the plugin's sidebar or bottom panel: the click does not take it back. While a dialog is open the tab opens behind it and focus stays in the dialog.

Text in a plugin panel can be selected like in a terminal: dragging from one cell to another selects what the panel drew, in reading order, borders included. A click without a drag still reaches the widgets, and a widget that captures the pointer (a scrollbar) or selects its own text (`markdown`) keeps its drag. Ctrl+C copies the selection; Escape or a click clears it. Right-clicking a plugin tab shows Copy and Select All, unless a widget there, like a table row with a `node_menu`, opens its own menu.

```lua
local id = ttt.open_tab({
  id = "preview",
  title = "Preview",
  render = function(panel)
    panel:label("Tab content here")
  end,
  on_event = function(ev) end,
})
```

Without an `id`, the title is the key, and opening the same title again replaces the tab's content.

### `ttt.focus_tab(id)`

Switch to one of the plugin's open editor tabs by the ID `open_tab` returned (or a file handler's `tab.id`) and move keyboard focus into it, landing on an input with `autofocus` if it has one. Returns `true` if the tab is open, `false` otherwise. Like `open_tab`, it leaves focus in an open dialog. Requires `panel.editor` or `editor.file_handlers` permission.

```lua
ttt.open_tab({ id = "draft", title = "Draft", focus = false, render = render_draft })
-- later, when the user is ready to type:
ttt.focus_tab("draft")
```

### `ttt.close_tab(id)`

Close one of the plugin's editor tabs by the ID `open_tab` returned, or a tab its file handler opened by `tab.id`. File tabs, buffers and other plugins' tabs are never closed, even when the ID matches their path. Requires `panel.editor` or `editor.file_handlers` permission.

```lua
ttt.close_tab("my-tab-id")
```

### `ttt.terminal` Module

Host a program (for example an AI coding agent or build runner) in a terminal tab and drive it
from the plugin. Requires `terminal.control` (gates `spawn`, `send`, `focus`, `close`) and/or
`terminal.read` (gates `read`, `screen`, `list`). Functions whose permissions are not granted are
`nil` on the module table, so `if term.spawn then … end` serves as the capability check.

```lua
local term = require("ttt.terminal")

-- 1. Spawn a program in a dedicated terminal tab (requires terminal.control)
local id, err = term.spawn{
  shell = "pi",                    -- program to run ("" = configured user shell)
  args  = {"--model", "claude-3"}, -- argv array, verbatim
  cwd   = "/path/to/project",      -- working directory ("" = workspace root)
  label = "pi",                    -- short badge in the tab strip (2 chars shown)
  env   = {FORSETI_AGENT = "a1"},  -- extra environment variables (map or {"K=V"} array)
}
if not id then error(err) end

-- Or open it as an editor tab, here a markdown editor on the active file
-- (ttt.editor requires editor.read). The tab is titled after label, or the program.
local editor = require("ttt.editor")
term.spawn{ shell = "edamame", args = {editor.file_path()}, location = "editor" }

-- 2. Send input to the terminal (requires terminal.control)
term.send(id, "Review the staged diff\n")   -- writes to PTY stdin; trailing newline acts as Enter

-- 3. Read terminal output (requires terminal.read)
local tail, err = term.read(id, 4000)       -- retained raw PTY stream (up to 4000 bytes; 0/omitted = all)

-- 4. Inspect visible screen rows (requires terminal.read)
local screen_text, err = term.screen(id)    -- rendered visible screen as plain text (no ANSI escapes)
if screen_text and screen_text:find("Done in") then
  ttt.log("Task finished successfully")
end

-- 5. List all open terminal tabs (requires terminal.read)
for _, t in ipairs(term.list()) do
  ttt.log(string.format("Tab %s [%s] in %s %dx%d", t.id, t.label, t.location, t.cols, t.rows))
end

-- 6. Focus the terminal tab (requires terminal.control)
term.focus(id)                              -- reveals the panel or editor tab and focuses it

-- 7. Close the terminal tab (requires terminal.control)
local ok, err = term.close(id)              -- terminates child process and removes tab
```

#### Functions and Permissions

| Function | Permission | Description |
|---|---|---|
| `term.spawn(spec)` | `terminal.control` | Spawns a new terminal tab running the specified program. `spec` is a table containing `shell` (string), `args` (array of strings), `cwd` (string), `label` (string; the panel's tab strip shows up to 2 characters, an editor tab shows all of it), `env` (map of `KEY = "val"` or array of `"KEY=val"` strings), and `location` (`"panel"`, the default, for a terminal panel tab, or `"editor"` for an editor tab titled `label` or the program name). Returns `id` (string) on success, or `nil, err`. |
| `term.send(id, text)` | `terminal.control` | Writes input string to the terminal's PTY. Pass a trailing `\n` or `\r` to submit commands. Returns `true` on success, or `nil, err`. |
| `term.focus(id)` | `terminal.control` | Selects the terminal's tab and focuses it, revealing the bottom panel first for a panel terminal. Returns `true` on success, or `nil, err`. |
| `term.close(id)` | `terminal.control` | Terminates the terminal child process, closes the PTY, and removes its tab (from the terminal panel or the editor). Returns `true` on success, or `nil, err`. |
| `term.read(id, [max_bytes])` | `terminal.read` | Returns the retained raw PTY stream output (including ANSI escape sequences and command echo) up to `max_bytes` (capped at 64 KB; passing `0` or omitting returns all retained bytes). Returns `string` on success, or `nil, err`. |
| `term.screen(id)` | `terminal.read` | Returns the current visible screen content as plain text lines separated by `\n` with trailing blanks trimmed. Automatically selects the active buffer (including alternate screen buffer when full-screen TUIs like vim or agents run). Contains no ANSI escape codes, making it ideal for regex pattern matching. Returns `string` on success, or `nil, err`. |
| `term.list()` | `terminal.read` | Returns an array of tables describing all open terminal tabs: `{ { id = string, label = string, location = "panel" \| "editor", cols = number, rows = number }, … }`. Returns an empty table if none are open. |
| `term.request_palette()` | `terminal.palette` | Starts a fresh asynchronous serial capture of OSC 10/11/12/17 and OSC 4 indices 0–15. Returns `true`; requests during a capture coalesce into one additional capture after it finishes. A later call after completion starts a fresh capture, allowing plugin reload to reflect changed terminal colors. |
| `term.palette()` | `terminal.palette` | Reads `{ status = "pending" \| "unavailable" \| "partial" \| "complete", colors = { ["10"] = color, ["11"] = color, ["4;0"] = color, … } }` without starting or restarting capture. No polling or terminal query occurs from reads. Each of the 20 serial queries has a 350 ms timeout, so an unresponsive terminal can take up to about 7 seconds to settle. Missing replies do not erase colors already captured. OSC replies have no request ID, so an unusually late reply may be mistaken for a later query of the same color. Cancellation stops further queries on shutdown, but cannot interrupt an OS-level TTY write already blocked; that goroutine may outlive shutdown until the write returns. This permission grants access only to captured color values, not terminal history or PTY output. |

During palette queries, a lone Escape is held for at most 20 ms before reaching tcell's normal key parser, provided no partial reply is already buffered. Escape following a partial matching reply is ambiguous with the start of its terminator: it can remain buffered through the query timeout and the subsequent 350 ms recovery window, and may combine with the next key. If a reply is truncated, TTT suppresses its remaining bytes for at most another 350 ms after the query timeout, or until a terminator or a new non-terminating Escape sequence arrives. This bounds keyboard suppression when the terminal never finishes a reply. Text typed during that recovery window can be indistinguishable from a reply tail; tails arriving after recovery may instead reach the normal input parser.

#### Raw Tail vs. Screen Text

- `read(id, n)` returns raw PTY bytes exactly as emitted by the terminal, with terminal control sequences, color codes, and keyboard echo preserved. Use it when capturing raw terminal streams or streaming to an ANSI parser.
- `screen(id)` renders what a human sees on the terminal emulator screen as newline-delimited plain text without ANSI escapes. If a TUI application runs in the alternate screen buffer, `screen(id)` extracts text from the alternate buffer directly.

#### Security and Permission Scope

Both terminal permissions grant broad capabilities that interact directly with the operating system:

- **Arbitrary Program Execution**: `terminal.control` can execute arbitrary programs specified in `spec.shell` with plugin-chosen arguments (`spec.args`). Child programs inherit the host environment (plus any `spec.env`) and run with the host user account's full OS access.
- **Independence from `system.exec` and `fs.*`**: Unlike `ttt.system.exec`, `terminal.control` is **not** restricted to an allowlist of permitted binary names in the plugin manifest. Similarly, child processes launched in the terminal operate directly at the OS level and are **not** constrained by `ttt.fs.read` or `ttt.fs.write` sandbox path restrictions.
- **Access to User-Created Terminals**: Both `terminal.control` and `terminal.read` apply to **all** open terminal tabs in the editor, including tabs opened manually by the user or by other plugins. `terminal.control` can send input to or close user terminals, and `terminal.read` can list and read the contents of user terminals.

### `ttt.open_toast(config)` / `ttt.close_toast()`

Show a non-blocking toast at the bottom right, above the status bar. It never
takes keyboard focus: typing, shortcuts, and terminal input continue normally.
Dialogs and menus draw above it. No special permission is required. Call it
from a command or callback after the plugin is wired.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `title` | string | `""` | Optional heading in the border. |
| `width` | number | `38` | Total width in columns; integer from 8 to 10000, clipped to the screen. |
| `height` | number | `2` | Content rows; integer from 1 to 10000, clipped to the screen. |
| `duration_ms` | number | `4000` | Auto-dismiss delay; integer from 1 to 3600000 milliseconds. |
| `render` | function | required | Receives the same panel proxy as plugin panels; widget state survives redraws. |

Returns `true` when opened, or `false` if the host is not wired or is shutting
down. There is one visible toast shared by the app and plugins: a new call replaces it and
restarts the timeout. `close_toast()` closes only the calling plugin's toast.
Disabling, reloading, or uninstalling its plugin also closes it.

Toast contents are display-only: widgets and raw cell drawing work, but mouse
and keyboard events are not sent to them. Mouse events inside the toast are
consumed so clicks do not reach the editor underneath. For interactive content,
use a panel or dialog. Images behind the toast are hidden while their bounds overlap.
Very small terminals hide the toast until there is room;
its timeout still runs. `ttt.notify` continues to show status-bar messages.

```lua
ttt.open_toast({
  title = "Build",
  duration_ms = 4000,
  render = function(panel)
    panel:label("Build completed successfully")
    panel:label({text = "12 files compiled", style = "muted"})
  end,
})
```

### `ttt.open_dialog(config)` / `ttt.close_dialog()`

Open a modal dialog built with the same widgets as plugin panels. No special permission is required, as with `ttt.confirm`. Call it from a command or callback after the plugin is wired.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `title` | string | `""` | Dialog heading. |
| `width` | number | `70` | Width in columns, clipped to the screen; at least 8. |
| `height` | number | `12` | Content height in rows, clipped to the screen; positive. |
| `render` | function | required | Receives a panel proxy; widget state survives redraws. |
| `on_event` | function | none | Fallback event handler. |
| `on_close` | function | none | Called after Escape or `close_dialog`, with focus restored. Not called during plugin teardown. |

Returns `true` when opened, or `false` if another modal overlay is already open or the host is not wired. Non-modal Find and Replace bars do not block opening the dialog and remain open when it closes. Escape closes the dialog. `close_dialog` closes only the calling plugin's dialog. Disabling, reloading, or uninstalling the plugin also closes it. An input with `autofocus = true` receives keyboard focus on opening; Tab and Shift+Tab navigate its widgets.

```lua
local message = ""
ttt.open_dialog({
  title = "Review",
  render = function(panel)
    panel:input({wrap = true, autofocus = true,
      on_change = function(text) message = text end})
    panel:button({label = "Submit", on_click = function()
      ttt.close_dialog()
      ttt.log(message)
    end})
  end,
})
```

### `ttt.open_changes(config)`

Open a native multi-file diff detail tab from a Git-style unified diff. No special permission is required. It uses the same split/unified layout, wrapping, file collapse, and keyboard navigation as commit details.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `diff` | string | required | Non-empty unified diff containing `diff --git` file headers. |
| `title` | string | `"Changes"` | Tab title and view heading. |
| `description` | string | `""` | Markdown displayed above the changed files, using the configured Markdown wrap width. |
| `id` | string | title | Non-empty stable ID within the plugin; opening it again refreshes the same tab. Supply an explicit ID when the title is empty. |

Configuration fields must be strings; invalid configuration raises a Lua argument error. Returns the tab ID, or `nil, error` for an unavailable host or unparseable diff. Pass the returned ID to `ttt.close_tab` to close it. Native diff tabs remain usable when the plugin is unloaded.

```lua
local id, err = ttt.open_changes({
  id = "review-123",
  title = "Review #123",
  description = "Update the parser",
  diff = unified_diff,
})
```

### `ttt.refresh_changes([path])`

Ask ttt to refresh source-control status now instead of waiting for the next `git.pollInterval` poll. No special permission is required. ttt watches open files and repository metadata, but edits to other files only appear on the next poll. Call this when a plugin learns about such an edit, for example from an agent hook or an external file watcher.

| Parameter | Type   | Required | Description |
|-----------|--------|----------|-------------|
| `path`    | string | no       | Absolute path of the changed file or directory, which may already be deleted. Paths outside every open repository are ignored. Omit to refresh unconditionally. |

Refreshes are debounced and coalesced, so calling this once per changed file is fine. A relative path raises a Lua argument error.

```lua
ttt.refresh_changes("/home/me/project/src/main.go")
ttt.refresh_changes()
```

### `ttt.open_file(path, [line], [readonly])`

Open a file in the editor, optionally jumping to a specific line and/or opening it in readonly mode.

| Parameter  | Type    | Required | Description                                    |
|------------|---------|----------|------------------------------------------------|
| `path`     | string  | yes      | File path (absolute or relative to the workspace root). |
| `line`     | number  | no       | 1-based line number to jump to after opening.  |
| `readonly` | boolean | no       | When `true`, the file opens in readonly mode -- typing, deleting, and saving are blocked. |

```lua
-- Open a file
ttt.open_file("src/main.go")

-- Open a file and jump to line 42
ttt.open_file("src/main.go", 42)

-- Open a file in readonly mode
ttt.open_file("src/main.go", 0, true)
```

No special permission is required — any plugin can open files.

### `ttt.open_diff(title, old_lines, new_lines, [file_path])`

Open a native styled diff tab showing differences between two sets of lines. It uses the shared diff presentation model and the user's saved split/unified, context, wrapping, and high-contrast preferences, with syntax highlighting layered on diff backgrounds.

| Parameter   | Type   | Required | Description                                    |
|-------------|--------|----------|------------------------------------------------|
| `title`     | string | yes      | Tab title displayed in the editor tab bar.     |
| `old_lines` | table  | yes      | Array of strings representing the old content. |
| `new_lines` | table  | yes      | Array of strings representing the new content. |
| `file_path` | string | no       | File path used for syntax highlighting (matched by extension). |

```lua
-- Show what a git commit changed
local old = {"line 1", "line 2", "line 3"}
local new = {"line 1", "line 2 modified", "line 3", "line 4"}
ttt.open_diff("commit abc123", old, new, "main.go")
```

No special permission is required — any plugin can open diff tabs.

### `ttt.open_readonly(title, lines, [file_path])`

Open a readonly buffer tab with content provided directly. The tab is not backed by a file on disk -- it displays the provided lines with syntax highlighting based on the file path extension.

| Parameter   | Type   | Required | Description                                    |
|-------------|--------|----------|------------------------------------------------|
| `title`     | string | yes      | Tab title displayed in the editor tab bar.     |
| `lines`     | table  | yes      | Array of strings to display.                   |
| `file_path` | string | no       | File path used for syntax highlighting (matched by extension). |

```lua
-- View a file at a specific git commit
local result = sys.exec("git", {"show", sha .. ":" .. file})
local lines = {}
for line in result.stdout:gmatch("[^\n]+") do
  table.insert(lines, line)
end
ttt.open_readonly("main.go @ abc123", lines, file)
```

No special permission is required — any plugin can open readonly tabs.

### `ttt.plugin_dir()`

Returns the absolute path of the plugin's install directory. Use it to read and write plugin-local files (cached data, state) with the `ttt.fs` API — the plugin directory is always a writable filesystem root for the plugin, alongside the workspace folders. No permission required to call it; reading or writing files there still requires `fs.read` / `fs.write`.

```lua
local ttt = require("ttt")
local fs = require("ttt.fs")

local state_file = ttt.plugin_dir() .. "/state.json"
local ok, err = fs.write(state_file, json.encode(state))
```

Note: the plugin directory is a git clone that `Plugins: Update` pulls into, and it is deleted on uninstall — keep only regenerable state there.

### `ttt.platform()` / `ttt.arch()` / `ttt.version()` / `ttt.executable_path()`

Return the host OS, CPU architecture, running ttt version, and the absolute path of the running ttt binary. No permission required.

| Function          | Returns                                                                 |
|-------------------|--------------------------------------------------------------------------|
| `ttt.platform()`  | Go `GOOS` value: `"linux"`, `"darwin"`, or `"windows"`.                 |
| `ttt.arch()`      | Go `GOARCH` value, e.g. `"amd64"`, `"arm64"`.                           |
| `ttt.version()`   | ttt's version string, e.g. `"1.2.3"` (`"dev"` for unreleased builds).   |
| `ttt.executable_path()` | Absolute path of the running binary, or `nil, err`. On Linux symlinks are already resolved, so a package-manager symlink yields its versioned target. |

```lua
local ttt = require("ttt")
local sys = require("ttt.system")

if ttt.platform() == "windows" then
  sys.exec("tasklist", {})
else
  sys.exec("ps", {"-eo", "pid,comm"})
end
```

### `ttt.graphics()`

Report whether images can be shown and how large a terminal cell is in pixels. No permission required.

**Returns** a table:

| Field      | Type   | Description |
|------------|--------|-------------|
| `protocol` | string | `"kitty"` when [`panel:image`](#image) can draw graphics, otherwise `"none"` (unsupported terminal, tmux, a terminal that does not report its cell size in pixels, or the `image.protocol` setting is `"none"`). |
| `cell_w`   | number | Pixels per cell horizontally, or `0` when unknown. |
| `cell_h`   | number | Pixels per cell vertically, or `0` when unknown. |

Use it to choose a render resolution or a text fallback. The values follow terminal resizes, so call it from your render function rather than caching it at load time:

```lua
render = function(panel)
  local g = ttt.graphics()
  local w = panel:size()
  if g.protocol == "kitty" then
    local dpi = math.floor(w * g.cell_w / 8.5)   -- fit a letter-size page width
    -- render an image at that DPI, then panel:image({ data = png })
  else
    panel:label("Text mode")
  end
end
```

### `ttt.set_timeout(ms, callback)` / `ttt.set_interval(ms, callback)`

Schedule a callback to run later on the editor's main loop. `set_timeout` fires once after `ms` milliseconds; `set_interval` fires every `ms` milliseconds until cleared. Both return a numeric timer id. No permission required.

Callbacks run on the main thread (the same place render and event handlers run), so they can safely touch plugin state and call any `ttt` API — no need for `panel:redraw()` juggling as with raw goroutines. Because they share the UI thread, `set_interval` enforces a minimum interval of 50ms.

```lua
local ttt = require("ttt")

-- Refresh a data panel every 5 seconds
local timer = ttt.set_interval(5000, function()
  refresh_data()
  panel:redraw()
end)

-- Run something once, shortly after load
ttt.set_timeout(200, function()
  ttt.log("plugin warmed up")
end)
```

### `ttt.clear_timeout(id)` / `ttt.clear_interval(id)`

Cancel a pending timeout or a running interval by its id. The two are interchangeable (a single timer registry backs both). Cancelling an unknown or already-fired id is a no-op.

```lua
local id = ttt.set_interval(1000, poll)
-- later...
ttt.clear_interval(id)
```

All of a plugin's timers are automatically stopped when the plugin is disabled, reloaded, or uninstalled — you don't need to clear them on shutdown.

### `ttt.debounce(ms, callback)`

Returns two functions: `run(...)` and `cancel()`. Each call to `run` restarts the timer, and `callback` runs once, `ms` milliseconds after the last call, with that call's arguments. `cancel` drops a pending call. No permission required.

```lua
local search = ttt.debounce(250, function(text)
  fetch_results(text)
end)

panel:input({ placeholder = "Search…", on_change = search })
```

Create the debounced function once (at load time, or stored on your state), not inside `render`: each `ttt.debounce` call has its own timer.

### `ttt.on_install(callback)`

Register a function that runs once when the plugin is installed (from the Plugins panel or **Plugins: Install from URL**). Use this for one-time setup like writing default settings. No permission required to register the hook; whatever the callback does is still permission-checked.

If the callback raises an error, the install fails: the plugin is not loaded, and a fresh install is removed again. When the hook runs on re-approval of an already installed plugin, its previous approval is kept, so the next startup asks again and reruns the hook.

```lua
local ttt = require("ttt")
local settings = require("ttt.settings")

ttt.on_install(function()
  settings.set("formatters.go", "gofmt")
end)
```

### `ttt.on_uninstall(callback)`

Register a cleanup function that runs when the plugin is uninstalled. Use this to remove settings, files, or other state the plugin created during its lifetime. No permission required. Tabs, drawers, panels, status items, diagnostics and decorations are closed or cleared after the callback returns, so there's no need to clean those up here.

If the callback raises an error, the plugin stays installed and the user is asked whether to remove it anyway. Raise an error when cleanup did not finish, so files the plugin created outside its directory are not orphaned silently.

```lua
local ttt = require("ttt")
local settings = require("ttt.settings")

settings.set("formatters.go", "gofmt")

ttt.on_uninstall(function()
  settings.set("formatters.go", nil)
end)
```

### `ttt.markdown(text)`

Parse a markdown string into styled spans. Returns a table of lines, where each line is a table of spans with `text` and `style` fields. No permission required.

```lua
local lines = ttt.markdown("# Hello\nSome **bold** text")
-- lines[1] = { {text = "Hello", style = "bold"} }
-- lines[2] = { {text = "Some ", style = "default"}, {text = "bold", style = "bold"}, ... }
```

### Debug helpers

These drive and capture the editor for automated testing (see [Testing Plugins](/guides/plugin-testing/)). They are the Lua equivalents of the `--exec` script commands.

| Function | Permission | Description |
|----------|------------|-------------|
| `ttt.screenshot([path])` | `screen.read` | Return the current screen as plain text, or write it to `path` (also needs `fs.write` covering `path`). |
| `ttt.debug([path])` | `screen.read`, `editor.read`, `terminal.read` | Return the editor's full state as JSON (cursor, buffer, panels, widget tree, OUTPUT log, terminal history), or write it to `path` (also needs `fs.write`). |
| `ttt.click(x, y)` | `input` | Simulate a mouse click at screen coordinates. |
| `ttt.drag(x1, y1, x2, y2)` | `input` | Simulate a mouse drag between two points. |
| `ttt.key(combo)` | `input` | Press a key combo or chord, written as in keybindings (`"ctrl+s"`, `"ctrl+k ctrl+s"`). Raises an error for an unknown key. |
| `ttt.type(text)` | `input` | Type text as individual key presses. LF, CRLF and CR produce Enter; CRLF produces one Enter. Other control characters follow key handling. Raises an error above 64 KiB of UTF-8 input; use automation `paste` for bulk text. |
| `ttt.quit()` | none | Exit the editor. |

Events within a key or text call are queued as one batch and handled in order after the current callback returns. Mouse clicks and drags run asynchronously and can interleave with, or arrive after, later keyboard input. When a click must finish before typing, chain acknowledged automation actions through their callbacks. Queued input is dropped if its originating plugin is disabled, unloaded or reloaded, or while a plugin approval dialog is open, so no plugin can grant permissions on the user's behalf.

These calls do not report when the input has been applied. When you need to know, for example to read the screen after a key press, use [`ttt.automation`](#automation-api) instead.

### `ttt.json` Module

The `ttt.json` module provides JSON encoding and decoding. No permission required.

```lua
local json = require("ttt.json")
```

#### `json.encode(value)`

Encode a Lua table or value to a JSON string.

```lua
local str = json.encode({name = "test", value = 42})
-- '{"name":"test","value":42}'
```

#### `json.decode(str)`

Decode a JSON string to a Lua table. Returns `nil, error_string` on failure.

```lua
local tbl, err = json.decode('{"name":"test"}')
if tbl then
  -- tbl.name == "test"
else
  ttt.log("error", "JSON decode failed: " .. err)
end
```

### `ttt.regex` Module

The `ttt.regex` module exposes Go's regular expressions, which use [RE2 syntax](https://github.com/google/re2/wiki/Syntax): alternation, counted repeats and quantified groups work; backreferences and lookaround are not supported. Matching runs in linear time, so a pattern can't hang the editor. No permission required.

```lua
local regex = require("ttt.regex")
```

#### `regex.compile(pattern, [opts])`

Compile a pattern. Returns `nil, error_string` for an invalid pattern. Set `opts.ignore_case` to match case-insensitively. Compile once and reuse the object.

```lua
local re, err = regex.compile("foo|bar", { ignore_case = true })
if not re then
  ttt.log("error", "bad pattern: " .. err)
end
```

#### `re:find(text, [init])`

Find the first match at or after byte offset `init` (1-based, default 1; negative counts from the end). Returns the start and end byte offsets (1-based, end inclusive, like `string.find`) and a table of capture groups, or `nil` when there is no match. A group that did not take part in the match is `false`. `^`, `\b` and `\B` still see the text before `init`, so a search from the cursor does not match in the middle of a word. Use `editor.byte_to_col` to turn offsets into columns.

```lua
local re = regex.compile("(\\w+)@(\\w+)")
local s, e, caps = re:find("mail bob@example now")
-- s == 6, e == 16, caps == { "bob", "example" }
```

An empty match has `e == s - 1`. If `init` falls inside a UTF-8 character, patterns containing `^`, `\A`, `\b`, or `\B` continue searching from the next character boundary with the preceding context preserved. Other patterns retain raw byte-offset matching.

#### `re:find_all(text, [n])`

Return every non-overlapping match in order, as a list of `{ s = start, e = end, caps = { ... } }`. `n` limits the number of matches (default: all; `0` returns none).

```lua
for _, m in ipairs(regex.compile("\\d+"):find_all("a1 b22")) do
  -- m.s, m.e: 2, 2 then 5, 6
end
```

### `ttt.text` Module

The `ttt.text` module measures text in terminal columns, the way ttt draws it. Use it instead of `#s` or `utf8.len(s)` when laying out raw cells or padding table columns: `#s` counts bytes, and a fullwidth character such as `日` is one character but takes two columns. No permission required.

```lua
local text = require("ttt.text")
```

| Function | Returns | Description |
|----------|---------|-------------|
| `text.width(s)` | number | Columns `s` occupies. |
| `text.truncate(s, width, [tail])` | string | `s` unchanged if it fits in `width` columns; otherwise the longest prefix that fits together with `tail` (for example `"…"`), followed by `tail`. A `tail` wider than `width` is dropped. `width` must not be negative. |
| `text.wrap(s, width)` | table | `s` split into lines of at most `width` columns, breaking at spaces and inside words longer than a line. `\n` starts a new line. A single character wider than `width` gets a line of its own. `width` must be at least 1. |

```lua
text.width("日本語")                    -- 6
text.truncate("日本語テキスト", 6, "…")   -- "日本…"
for i, line in ipairs(text.wrap(message, w)) do
  panel:text(0, i - 1, line)
end
```

## Widget API

The `render` function receives a **panel proxy** object. Call methods on it to build a declarative widget tree. Widgets are stacked vertically in the order they are declared.

The render function is called every time the panel needs to redraw. Widget state (selection, expanded nodes, input text, cursor position) is **automatically preserved** between render calls — you don't need to manage it yourself.

### Label

Display a line of text, optionally styled with a badge.

**Simple string form:**

```lua
panel:label("Status: OK")
```

**Table form (with style and badge):**

```lua
panel:label({ text = "Error occurred!", style = "danger" })
panel:label({ text = "Containers", style = "muted", badge = "5" })
panel:label({ text = "Hint: press Enter", style = "muted", padding_left = 1 })
```

| Field   | Type   | Required | Description                                       |
|---------|--------|----------|---------------------------------------------------|
| `text`  | string | yes      | Label text to display.                            |
| `style` | string | no       | Named style (see [Styles](#styles)). Default: `"default"`. |
| `badge` | string | no       | Badge text displayed after the label.             |
| `width` | number | no       | Fixed width in columns. Text is truncated or padded to fit. |
| `border` / `border_top` / `border_bottom` / `border_left` / `border_right` | boolean | no | Draw a border around the label (same semantics as [Box](#box)). |
| + [box model fields](#box-model) | | | Margin and padding. |

Labels are not focusable — they display text only and don't receive keyboard events.

### Title

Bold heading text with an optional right-aligned badge and dropdown menu.

**Simple string form:**

```lua
panel:title("Section Header")
```

**Table form:**

```lua
panel:title({ text = "CONTAINERS", margin_top = 1, margin_bottom = 1 })

panel:title({
  text = "CONTAINERS",
  badge = "3",
  menu = {
    { label = "Refresh", command = "refresh" },
    { separator = true },
    { label = "Prune", command = "prune" },
  },
  on_menu = function(command)
    if command == "refresh" then refresh() end
  end,
})
```

| Field     | Type     | Required | Description            |
|-----------|----------|----------|------------------------|
| `text`    | string   | yes      | Title text to display. |
| `badge`   | string   | no       | Right-aligned badge text, rendered muted. |
| `menu`    | table    | no       | Array of [menu entries](#menu-entry-format). Adds a dropdown button on the right edge. |
| `on_menu` | function | no       | Callback when a menu item is selected. Receives the command string. |
| `icon`    | string   | no       | Overrides the dropdown button icon (default `⋮`). |
| `padded`  | boolean  | no       | Adds horizontal padding around the dropdown button. |
| + [box model fields](#box-model) | | | Margin and padding. |

Titles are not keyboard-focusable; the dropdown menu button is operated with the mouse.

### Key-Value List

Display a list of key-value pairs, aligned in two columns.

```lua
panel:keyvalue({
  { key = "Status", value = "Running" },
  { key = "Image",  value = "nginx:latest" },
  { key = "Port",   value = "8080:80" },
})
```

The argument is an array of tables, each with:

| Field   | Type   | Required | Description   |
|---------|--------|----------|---------------|
| `key`   | string | yes      | Left column.  |
| `value` | string | yes      | Right column. |

The outer table also supports [box model fields](#box-model) for margin/padding, and `muted_keys = true`, which swaps the emphasis: keys muted and values in the regular item style, like ttt's own details dialogs. Use it for a details view where the values are what matters. By default the keys stand out and the values are muted.

Key-value lists are not focusable.

### Tree

Hierarchical list with expandable nodes, keyboard navigation (arrows, Enter), and mouse support.

```lua
panel:tree({
  items = {
    {
      id = "src",
      label = "src/",
      icon = "\xF0\x9F\x93\x81",
      expandable = true,
      expanded = true,
      children = {
        { id = "main.go", label = "main.go", icon = "\xF0\x9F\x93\x84" },
        { id = "util.go", label = "util.go", icon = "\xF0\x9F\x93\x84", muted = true },
      },
    },
    { id = "readme", label = "README.md", icon = "\xF0\x9F\x93\x84", badge = "modified" },
  },
  indent = 2,
  on_select = function(node)
    -- called when the selection moves to a node, and when a node is clicked
    -- or gets Enter, even if it was already selected
  end,
  on_expand = function(node)
    -- called when a node is expanded (use it to lazy-load children)
  end,
  on_command = function(command, node)
    -- called for context menu commands and inline actions, and with
    -- "activate" when a leaf node is clicked or gets Enter
  end,
  node_menu = {
    { label = "Open", command = "open" },
    { label = "Delete", command = "delete" },
  },
})
```

**Tree config fields:**

| Field        | Type     | Default | Description                                    |
|--------------|----------|---------|------------------------------------------------|
| `items`      | table    | `{}`    | Array of [tree node tables](#tree-node-format). |
| `indent`     | number   | `2`     | Number of spaces per nesting level.            |
| `on_select`  | function | nil     | Callback when the selection moves to a node, and when a node is clicked or gets Enter, even if it was already selected. Receives the node table. |
| `on_expand`  | function | nil     | Callback when a node is expanded (not fired on collapse — intended for lazy-loading children). Receives the node table. |
| `on_command`   | function | nil     | Callback when a context menu command or key command is selected. Receives `(command, node)`. |
| `node_menu`    | table    | nil     | Array of [menu entries](#menu-entry-format) for right-click context menu on nodes. |
| `key_commands` | table    | nil     | Map of single-char keys to command strings. When pressed, triggers `on_command(command, selected_node)`. |
| `truncate_left` | boolean | `false` | Truncate overflowing labels from the left (`…tail`) so the end of the label stays visible. |
| `badge_right` | boolean | `false` | Draw each item's `badge` against the right edge instead of after the label. When the label and badge do not both fit, the label keeps at least half of the row (all of it if shorter) and the badge is truncated to what is left, or hidden when fewer than 3 cells are left. |
| `active` | string | `nil` | `id` of the item to mark as current, like the Explorer's open file. It stays highlighted when the widget is not focused, unlike the keyboard selection, which only shows while focused. Omit it to mark nothing. |
| `inset` | number | `0` | Blank cells before each row's content. The selection highlight still spans the full width. |
| `menu_icon` | string | `⋯`, or `⋮` on rows with children | Icon that opens a row's `node_menu`. |

**Keyboard navigation:** When focused, Up/Down arrows move selection, Enter activates `on_select`, Left/Right collapse/expand nodes. Shift+Enter opens the context menu on the selected node.

### List

Flat list — functionally identical to a tree but without nesting or expand/collapse behavior.

```lua
panel:list({
  items = {
    { id = "item1", label = "First item", icon = "o" },
    { id = "item2", label = "Second item", icon = "o", badge = "new" },
    { id = "item3", label = "Third item", muted = true },
  },
  on_select = function(node)
    -- called when the selection moves to an item, and when an item is
    -- clicked or gets Enter, even if it was already selected
  end,
  on_command = function(command, node)
    -- called for context menu commands, and with "activate" when an item is
    -- clicked or gets Enter
  end,
  node_menu = {
    { label = "Start", command = "start" },
    { label = "Stop", command = "stop" },
    { separator = true },
    { label = "Remove", command = "remove" },
  },
})
```

**List config fields:**

| Field        | Type     | Default | Description                                            |
|--------------|----------|---------|--------------------------------------------------------|
| `items`        | table    | `{}`    | Array of [tree node tables](#tree-node-format).        |
| `on_select`    | function | nil     | Callback when the selection moves to an item, and when an item is clicked or gets Enter, even if it was already selected. Receives the node table. |
| `on_command`   | function | nil     | Callback when a context menu command or key command is selected. Receives `(command, node)`. |
| `node_menu`    | table    | nil     | Array of [menu entries](#menu-entry-format) for the right-click context menu. |
| `key_commands` | table    | nil     | Map of single-char keys to command strings. When pressed, triggers `on_command(command, selected_node)`. |
| `truncate_left` | boolean | `false` | Truncate overflowing labels from the left (`…tail`) so the end of the label stays visible. |
| `badge_right` | boolean | `false` | Draw each item's `badge` against the right edge instead of after the label. When the label and badge do not both fit, the label keeps at least half of the row (all of it if shorter) and the badge is truncated to what is left, or hidden when fewer than 3 cells are left. |
| `active` | string | `nil` | `id` of the item to mark as current, like the Explorer's open file. It stays highlighted when the widget is not focused, unlike the keyboard selection, which only shows while focused. Omit it to mark nothing. |
| `inset` | number | `0` | Blank cells before each row's content. The selection highlight still spans the full width. |
| `menu_icon` | string | `⋯`, or `⋮` on rows with children | Icon that opens a row's `node_menu`. |

### Button

Clickable button that responds to Enter, Space, and mouse click when focused.

```lua
panel:button({
  label = "Run Tests",
  on_click = function()
    -- handle the button press
  end,
})
```

**Button config fields:**

| Field      | Type     | Required | Description                                    |
|------------|----------|----------|------------------------------------------------|
| `label`    | string   | see below | Button text. Use `&` for an accelerator: `"&Save"` underlines S. |
| `spans`    | table    | see below | Styled runs: `{ {text = "12", style = "success"}, {text = " 3", style = "danger"} }`. Replaces `label` when non-empty. |
| `on_click` | function | no       | Callback when the button is pressed.           |
| `disabled` | boolean  | no       | Draws the button muted and ignores presses, for example while a request is in flight. |
| `style`    | string   | no       | How the button looks when it is not focused. Default: `"filled"`. |

Either `label` or `spans` must be given. A `spans` entry's `style` is a [named style](#styles); an unknown name keeps the button's own style for that run, and `text` entries are skipped when empty. While the button is focused or disabled it keeps its own focus/disabled colors, so span colors apply only to an unfocused, enabled button. `"bracket"` draws the spans inside `[...]`. Span updates on reconcile keep the button instance, so focus and callbacks survive; accelerators (`&`) apply to `label` only.

```lua
panel:button({
  spans = {
    { text = "12", style = "success" },
    { text = " 1", style = "warning" },
    { text = " 3", style = "danger" },
  },
  on_click = function() end,
})
```

**Button styles.** Every style draws in the focused button colors while it has focus, and muted while disabled.

| Style       | Looks like | Use it for |
|-------------|------------|------------|
| `"filled"`  | Label on a subtle background (`button.filled` in the theme) | Most actions: toolbars, rows of commands. |
| `"inverse"` | Label in the theme's colors swapped (`button.inverse`) | The one primary action of a form, such as Save or Create. |
| `"bracket"` | `[Label]` | Inline actions next to fields, and themes with few colors. |
| `"link"`    | The bare label, as ttt's own dialogs draw buttons | Places where the button is obvious from context. |
| `"muted"`   | The label in the muted color | Secondary actions such as Cancel. |

### Checkbox

Boolean toggle that renders `[x]` / `[ ]` with focus styling on the brackets. Responds to Enter, Space, and mouse click.

```lua
panel:checkbox({
  label = "Word wrap",
  checked = true,
  style = "muted",
  on_change = function(checked)
    -- called with the new boolean value
  end,
})
```

**Checkbox config fields:**

| Field       | Type     | Default | Description                                    |
|-------------|----------|---------|------------------------------------------------|
| `label`     | string   | `""`    | Text displayed next to the checkbox.           |
| `checked`   | boolean  | `false` | Whether the checkbox is checked.               |
| `style`     | string   | default | Named style (e.g. `"muted"`, `"bold"`).        |
| `on_change` | function | nil     | Called when toggled. Receives the new checked state (boolean). |

### Input

Text input with placeholder text and optional prefix. Single-line by default. Set `wrap = true` for visual wrapping, or `multiline = true` for an input where Enter inserts a line break.

```lua
panel:input({
  placeholder = "Type to search...",
  prefix = "# ",
  on_change = function(text)
    -- called on every keystroke with the current text
  end,
  on_submit = function(text)
    -- called when Enter is pressed with the current text
  end,
})
```

**Input config fields:**

| Field              | Type     | Default | Description                                    |
|--------------------|----------|---------|------------------------------------------------|
| `multiline`        | boolean  | `false` | Enables wrapping and makes Enter insert a newline. Use separate buttons to submit. |
| `min_rows`         | number   | `1`     | Minimum visible rows for a wrapping input, capped by `max_rows`. |
| `value`            | string   | unset   | Optional controlled text value (numbers are converted to text; other types are ignored). Pair it with `on_change` to keep your state current. Changing it updates the input without firing `on_change`; omitting it preserves the existing text. |
| `placeholder`      | string   | `""`    | Grayed-out hint text shown when input is empty.|
| `prefix`           | string   | `""`    | Non-editable text displayed before the input.  |
| `clear_on_submit`  | boolean  | `false` | When `true`, the input text is cleared after `on_submit` fires. |
| `wrap`             | boolean  | `false` | When `true`, long text wraps onto more rows, and the input grows up to `max_rows` and then scrolls, with an arrow at the right edge when rows are out of view. Inside a `scrollview` it wraps at the scroll view's content width, which can be wider than what is visible, so put wrapping inputs outside scroll views. Shift+Enter, Alt+Enter or Ctrl+J adds a line break (many terminals send Shift+Enter as plain Enter; the other two work in most); Enter still submits when `multiline` is disabled. Up and Down move between rows; Ctrl+Home and Ctrl+End go to the start and end of the text. |
| `max_rows`         | number   | `5`     | The most rows a wrapping input grows to. |
| `autofocus`        | boolean  | `false` | When `true`, the input takes focus when its dialog opens, when the plugin calls `ttt.focus_panel`, and when `ttt.open_tab` or `ttt.focus_tab` focuses its tab. |
| `border`           | boolean  | `false` | Draws a full border around the input, which highlights while it has focus. A one-line bordered input is 3 rows tall; `wrap` and `min_rows` add rows inside the border. |
| `title`            | string   | unset   | Label drawn in the top border of a bordered input, so a form field needs no separate label. |
| `password`         | boolean  | `false` | Shows each character as `•` and keeps the text off the clipboard. A password input is one line: `wrap` is ignored. |
| `on_change`        | function | nil     | Called after every text change. Receives the current text (string). |
| `on_submit`        | function | nil     | Called when Enter is pressed and `multiline` is disabled. Receives the current text (string). |

Drag with the left mouse button to select input text, including across wrapped rows. Double-click selects a word. The input keeps the drag when the pointer leaves its bounds; releasing the button ends it.

The input text, cursor position, and selection are automatically preserved across re-renders.

### VStack

Vertical stack layout container. Groups child widgets with an optional gap between them.

```lua
panel:vstack({
  gap = 1,
  render = function(p)
    p:label({ text = "Section Title", style = "muted" })
    p:button({ label = "&Action", on_click = function() end })
  end,
})
```

**VStack config fields:**

| Field    | Type     | Required | Description                                                |
|----------|----------|----------|------------------------------------------------------------|
| `render` | function | yes      | Builder function that receives a child panel proxy. Call widget methods on it to add children. |
| `gap`    | number   | no       | Vertical gap (in rows) between children. Default: `0`.     |

VStack is useful for grouping related widgets into sections. The child panel proxy supports all the same widget methods.

### HStack

Horizontal stack layout container. Lays out child widgets side by side; see below for how they share the width.

```lua
panel:hstack({
  gap = 1,
  render = function(p)
    p:label({ text = "Left (grows)", style = "default" })
    p:button({ label = "&Action", on_click = function() end })
  end,
})
```

**HStack config fields:**

| Field    | Type     | Required | Description                                                |
|----------|----------|----------|------------------------------------------------------------|
| `render` | function | yes      | Builder function that receives a child panel proxy. Call widget methods on it to add children. |
| `gap`    | number   | no       | Horizontal gap (in columns) between children. Default: `0`. |
| `height` | number   | no       | Fixed height in rows.                                       |
| `align`  | string   | no       | `"left"` (default), `"center"` or `"right"`. Applies only when no child expands. |

Children without a natural width (labels, inputs, checkboxes, tables) share the remaining horizontal space equally. Buttons, dropdowns and children with a `width` take their own width. This is useful for toolbar-style layouts with a search input on the left and action buttons on the right. When every child has its own width, `align` places the group, for example `align = "right"` for a dialog's buttons.

### ScrollView

Scrollable container for content that may exceed the available height. Wraps children in a scroll view with mouse wheel scrolling and a scrollbar when content overflows.

```lua
panel:scrollview({
  render = function(p)
    for i = 1, 100 do
      p:label("Line " .. i)
    end
  end,
})
```

**ScrollView config fields:**

| Field    | Type     | Required | Description                                                |
|----------|----------|----------|------------------------------------------------------------|
| `render` | function | yes      | Builder function that receives a child panel proxy. Call widget methods on it to add children. |
| `follow` | boolean  | no       | Keep the end of the content in view as it grows. Scrolling up stops following until the user scrolls back to the end. |
| `key_scroll` | boolean | no    | Scroll with the keyboard when a child does not consume the key: Up/Down one row, Page Up/Page Down one page, Home/End the ends. Default `false`. |

Use `scrollview` when the content may exceed the panel height. The scroll position is preserved across re-renders. A scrollbar indicator appears on the right edge when content overflows.

### Box

Container with optional borders and fixed height. Wraps child widgets.

```lua
panel:box({
  border = true,
  render = function(p)
    p:list({
      items = items,
      on_select = function(node) end,
    })
  end,
})
```

**Box config fields:**

| Field           | Type     | Default | Description                                    |
|-----------------|----------|---------|------------------------------------------------|
| `render`        | function | yes     | Builder function that receives a child panel proxy. |
| `border`        | boolean  | false   | Draw a full border around the box.             |
| `border_top`    | boolean  | false   | Draw only the top border.                      |
| `border_bottom` | boolean  | false   | Draw only the bottom border.                   |
| `border_left`   | boolean  | false   | Draw only the left border.                     |
| `border_right`  | boolean  | false   | Draw only the right border.                    |
| `height`        | number   | 0       | Fixed height in rows, borders and padding included. Margins are added outside it. `0` means auto-size. |
| `width`         | number   | 0       | Fixed width in columns inside an `hstack`, borders and padding included. Margins are added outside it. `0` means the box grows. |
| `title`         | string   | unset   | Label drawn in the top border, when the box has one. |

Individual `border_*` flags can be combined. If `border` is true, all four sides are drawn regardless of individual flags.

**Example with sections:**

```lua
panel:vstack({
  render = function(p)
    p:label({ text = "Containers", badge = "3", padding_left = 1 })
    p:box({
      border = true,
      render = function(bp)
        bp:list({ items = container_items })
      end,
    })
  end,
})
```

### Divider

Horizontal divider line. Renders a single-line separator across the panel width. Useful for visually separating sections.

```lua
panel:label("Section 1")
panel:divider()
panel:label("Section 2")
```

No configuration fields. The divider takes no arguments and is not focusable.

### Dropdown

A button that opens a context menu when clicked.

```lua
panel:dropdown({
  label = "Actions",
  entries = {
    { label = "Start", command = "start" },
    { label = "Stop", command = "stop" },
    { separator = true },
    { label = "Remove", command = "remove" },
  },
  on_menu = function(command)
    if command == "start" then ... end
  end,
})
```

**Dropdown config fields:**

| Field     | Type     | Required | Description                                                |
|-----------|----------|----------|------------------------------------------------------------|
| `label`   | string   | yes      | Button text displayed.                                     |
| `entries` | table    | yes      | Array of [menu entries](#menu-entry-format) for the popup. |
| `on_menu` | function | no       | Callback when a menu item is selected. Receives the command string. |

### Progress

Horizontal progress bar filling the panel width.

```lua
panel:progress({ value = 0.65 })
panel:progress({ value = 0.9, style = "success", char = "█" })
```

**Progress config fields:**

| Field   | Type   | Required | Description                                       |
|---------|--------|----------|---------------------------------------------------|
| `value` | number | yes      | Fill ratio between `0.0` and `1.0`.               |
| `style` | string | no       | Named style for the filled portion. Default: `"default"`. |
| `char`  | string | no       | Fill character (first rune used). Default: `▄`.   |
| + [box model fields](#box-model) | | | Margin and padding. |

Progress bars are not focusable.

### Table

Tabular data with column headers, row selection, keyboard navigation, and context menu support.

```lua
panel:table({
  columns = {
    { label = "Name" },
    { label = "Status", width = 10 },
    { label = "Port", width = 6, align = "right" },
    { label = "", actions = {
      { label = "Open", command = "open" },
      { menu = true },
    } },
  },
  rows = {
    { "web-app", "running", "8080" },
    { "database", "stopped", "5432" },
  },
  on_select = function(row_index)
    -- 1-based index into rows
  end,
  on_command = function(command, row_index)
    -- context menu command or key command on a row
  end,
  node_menu = {
    { label = "Restart", command = "restart" },
  },
  key_commands = { r = "restart" },
})
```

**Table config fields:**

| Field          | Type     | Required | Description                                                 |
|----------------|----------|----------|-------------------------------------------------------------|
| `columns`      | table    | yes      | Array of column tables: `{label, width, min_width, align, actions}`. `width` fixes a column's width (omit it to auto-size); `min_width` is the narrowest an auto-sized column gets (default: its label's width); `align` is `"right"`, `"center"` or default left. `actions` turns the column into [row actions](#row-actions). |
| `rows`         | table    | yes      | Array of rows; each row is an array of cell strings.        |
| `on_select`    | function | no       | Callback when the selected row changes (arrow keys, click) or Enter is pressed. Receives the 1-based row index. |
| `on_activate`  | function | no       | Callback when a row is opened with Enter. A click only selects, so a table can drive a detail view on `on_select` and open on `on_activate`; give mouse users an [action](#row-actions) to open a row. Receives the 1-based row index. |
| `selected`     | number   | no       | 1-based row to select. When set, the plugin controls the selection: keep it in step with `on_select`. When omitted, the table keeps its own. |
| `row_styles`   | table    | no       | Array of [style names](#styles), one per row, for example `"muted"` for inactive items. |
| `loading`      | boolean  | no       | Shows `Loading…` in place of the rows while there are none, or in the header while the current rows are kept. |
| `empty`        | string   | no       | Text shown in place of the rows when there are none and `loading` is not set. |
| `inset`        | number   | no       | Blank cells before the first column and after the last. Unlike `padding_left`/`padding_right`, the row highlight and the scrollbar still reach the edges. |
| `on_command`   | function | no       | Callback for context menu or key commands. Receives `(command, row_index)`. |
| `node_menu`    | table    | no       | Array of [menu entries](#menu-entry-format) for the right-click context menu on rows. |
| `key_commands` | table    | no       | Map of single-char keys to command strings. Triggers `on_command(command, selected_row_index)`. |
| + [box model fields](#box-model) | | | Margin and padding. |

Double-clicking a data cell (not an action) highlights its text, and Ctrl+C then copies the cell's full value, even when the cell is truncated with `…`. Escape, a click elsewhere, or a render that changes or removes its row clears it.

Fixed-width columns keep their `width`. Auto-sized columns share the width that is left equally, but none gets narrower than its `min_width`. When the fixed widths, the auto minimums and the two-cell gaps between columns add up to more than the table's width, the table scrolls horizontally: a scrollbar appears along its bottom row, and the header scrolls with the rows. Shift+wheel, Alt+wheel, a horizontal wheel, or dragging the scrollbar scrolls it; Left and Right jump to the previous or next column. Left and Right are left to the panel when the columns fit.

#### Row actions

A column with `actions` draws the same clickable links in every row, so the row's actions are visible instead of hidden behind Enter or a right-click. Make it the last column: it then stays pinned at the right edge while the other columns scroll horizontally. Its width is the width of its labels.

Each action is a table:

| Field     | Type            | Description |
|-----------|-----------------|-------------|
| `label`   | string          | Link text. Required unless `menu` is set, where it defaults to `⋮`. |
| `command` | string          | Passed to `on_command(command, row_index)` when the action is clicked. |
| `menu`    | boolean or table | `true` opens `node_menu` as a dropdown below the action; an array of [menu entries](#menu-entry-format) opens those instead. Picking an entry calls `on_command(command, row_index)`. |
| `style`   | string          | A [style name](#styles) for the label, such as `"danger"`. Actions are muted by default so they sit behind the row's data. The selected row always uses its own style. |

Clicking an action selects its row first. Enter, `key_commands`, Shift+Enter and right-click work as they do without an actions column.

### Tabs

A row of tabs, for switching between sections of a panel or editor tab. The plugin draws the active section itself.

```lua
local current = "details"

panel:tabs({
  items = { { id = "details", label = "Details" }, { id = "keys", label = "Keys" } },
  active = current,
  on_change = function(id)
    current = id
    panel:redraw()
  end,
})
if current == "keys" then
  -- draw the keys section
end
```

| Field       | Type     | Required | Description |
|-------------|----------|----------|-------------|
| `items`     | table    | yes      | Array of `{ id, label }` tables. |
| `active`    | string   | no       | `id` of the active tab. Defaults to the first. |
| `on_change` | function | no       | Called with the `id` of the tab the user picked. |
| + [box model fields](#box-model) | | | Margin and padding. |

### Pager

Page navigation for a list that is too long to show at once, such as a server-paged API. It shows `« ‹ 21–40 of 85 › »`; the arrows that lead nowhere are muted. When it has focus, Left/Right or PgUp/PgDn move a page and Home/End go to the first or last page.

```lua
-- load_page fetches the rows at offset and sets total from the response.
local offset, total = 0, 85

panel:pager({
  offset = offset,
  limit = 20,
  total = total,
  on_change = function(new_offset)
    offset = new_offset
    load_page(offset)
  end,
})
```

| Field       | Type     | Required | Description |
|-------------|----------|----------|-------------|
| `offset`    | number   | yes      | 0-based index of the first item on the current page. |
| `limit`     | number   | yes      | Items per page. |
| `total`     | number   | yes      | Total number of items. `0` shows `No items`. |
| `on_change` | function | no       | Called with the new 0-based offset when the user changes page. |
| + [box model fields](#box-model) | | | Margin and padding. |

The pager does not load anything itself: fetch or slice the page in `on_change` and render the rows it returns.

### Markdown

Render a markdown string as rich text with text selection and copy support. The content is wrapped in a scroll view automatically.

**Simple string form:**

```lua
panel:markdown("# Title\n\nSome **bold** and `code` text.")
```

**Table form:**

```lua
panel:markdown({ text = readme_content, margin_top = 1 })
```

| Field  | Type   | Required | Description               |
|--------|--------|----------|---------------------------|
| `text` | string | yes      | Markdown source to render. |
| `full_width_dividers` | boolean | no | Extend horizontal rules through the widget’s left/right padding. Default `false`. |
| `follow` | boolean | no     | Keep the end of the text in view as it grows, as in a log or chat. Scrolling up stops following until the user scrolls back to the end. |
| `key_scroll` | boolean | no | Scroll with the keyboard when the markdown does not consume the key: Up/Down one row, Page Up/Page Down one page, Home/End the ends. Default `false`. |
| `wrap_width` | number | no | Maximum column width for prose wrapping (positive integer). Overrides the global `markdown.wrapWidth` setting for this widget only. If omitted, uses the global setting. |
| + [box model fields](#box-model) | | | Margin and padding. |

Prose lines wrap at `wrap_width` when specified, or fall back to the `markdown.wrapWidth` setting (default 80). Headings, bold, italic, code spans, fenced code blocks, lists, and links are styled using the theme's styles. Text inside the widget can be selected with the mouse and copied. HTML `<details>` and `<summary>` tags render as collapsible disclosure sections (`▶ ` / `▼ `) that start collapsed unless `<details open>` is specified. Clicking a summary or pressing `Enter` or `Space` on a focused summary toggles its section; `Tab` and `Shift+Tab` move keyboard focus between summaries, and `Escape` clears focus.

### Image

Display a PNG, JPEG or GIF image through the terminal's graphics protocol. No permission required.

```lua
panel:image({ data = png_bytes, alt = "Page 3 of 10" })
```

| Field    | Type   | Required | Description |
|----------|--------|----------|-------------|
| `data`   | string | yes      | Encoded image bytes, for example the stdout of `sys.exec_async("pdftoppm", {"-png", ...})` or the result of `fs.read`. |
| `fit`    | string | no       | `"contain"` (default) scales the image down to fit the widget, keeping its aspect ratio and never scaling up, centered. `"none"` draws it at its natural size from the top-left corner, cropped to the widget. |
| `alt`    | string | no       | Text shown instead of the image when graphics are unavailable. Defaults to the image's format and size, or the decode error. |
| `height` | number | no       | Height in rows. Without it the image grows to fill the remaining space. |

Box model fields (`padding_*`, `margin_*`) also apply.

Graphics need a terminal that supports the Kitty graphics protocol (Kitty, Ghostty, WezTerm) and are unavailable inside tmux; check [`ttt.graphics()`](#tttgraphics) to offer a text alternative. An image inside a `scrollview` always shows its `alt` text, and needs a `height` to take up any rows there.

ttt decodes each image in the background, showing its `alt` text until it is ready, then keeps it in the terminal across redraws, so re-rendering the same bytes is cheap, even when other widgets shift the image to a different position. An image inside a container that changes position is decoded and sent again. Changing the bytes, removing the widget, or closing the panel, drawer or tab frees the previous image. Images larger than 64 MB, wider or taller than 16384 pixels, or over 40 megapixels are refused and show an error instead.

### Tree Node Format

Used in `items` arrays for both `tree` and `list` widgets.

| Field        | Type    | Default | Description                                  |
|--------------|---------|---------|----------------------------------------------|
| `id`         | string  | `""`    | Unique identifier. **Required for state preservation.** |
| `label`      | string  | `""`    | Display text.                                |
| `icon`       | string  | `""`    | Icon string displayed before the label.      |
| `badge`      | string  | `""`    | Badge text displayed after the label.        |
| `muted`      | boolean | `false` | Render the label in a dimmed style.          |
| `expandable` | boolean | `false` | Show expand/collapse chevron indicator. Auto-set to `true` if `children` is non-empty. |
| `expanded`   | boolean | `false` | Initial expanded state (only used on first render — see [Reconciliation and State Preservation](#reconciliation-and-state-preservation)). |
| `children`   | table   | `{}`    | Array of child node tables (recursive).      |
| `actions`    | table   | `{}`    | Array of `{icon, command}` tables rendered as inline, always-visible icons on the right edge of the row — no submenu required. Clicking one triggers `on_command(command, node)`, same as `node_menu` and `key_commands`. Used by the Changes panel for its stage/unstage/discard icons. |

**Callback argument:** `on_select` and `on_expand` callbacks receive a Lua table with the same fields as the node: `id`, `label`, `icon` (if non-empty), `badge` (if non-empty), `expanded`, `muted`, and `children` (if present). `expandable` and `actions` are not included — the node's `id` is enough to look the item back up, and `on_command`'s own `command_string` argument already tells you which action fired. The `on_command` callback receives two arguments: `(command_string, node_table)`, where `node_table` has the same shape.

### Menu Entry Format

Used in `actions` (sidebar header menu), `menu` (title menu), `node_menu` (tree/list/table context menu), and `entries` (dropdown).

| Field       | Type    | Required | Description                             |
|-------------|---------|----------|-----------------------------------------|
| `label`     | string  | yes*     | Display text of the menu item.          |
| `command`   | string  | yes*     | Command identifier passed to the callback. |
| `separator` | boolean | no       | If `true`, renders as a separator line instead of an item. When `true`, `label` and `command` are ignored. |
| `checked`   | boolean | no       | If provided, reserves a check indicator: `true` shows a checkmark and `false` shows an empty slot. Omit it to keep the menu indicator-free with its existing spacing. |

```lua
{
  { label = "Active", command = "active", checked = true },
  { label = "Available", command = "available", checked = false },
  { label = "Legacy action", command = "legacy" },
  { separator = true },
  { label = "Remove", command = "remove" },
}
```

### Box Model

Many widgets support margin and padding fields for spacing control. These fields can be included in the widget's configuration table.

| Field            | Type   | Default | Description               |
|------------------|--------|---------|---------------------------|
| `margin_top`     | number | `0`     | Space above the widget.   |
| `margin_bottom`  | number | `0`     | Space below the widget.   |
| `margin_left`    | number | `0`     | Space to the left.        |
| `margin_right`   | number | `0`     | Space to the right.       |
| `padding_top`    | number | `0`     | Internal top padding.     |
| `padding_bottom` | number | `0`     | Internal bottom padding.  |
| `padding_left`   | number | `0`     | Internal left padding.    |
| `padding_right`  | number | `0`     | Internal right padding.   |

All widgets support box model fields except `divider` (which takes no configuration).

```lua
panel:label({ text = "Indented label", padding_left = 2, margin_top = 1 })
panel:title({ text = "SECTION", margin_bottom = 1 })
panel:tree({ items = items, margin_top = 1 })
```

### Requesting Redraws

The editor only redraws when events occur (key press, mouse, resize). If your plugin's state changes outside of event handling — for example, after modifying a data table in a callback — call `panel:redraw()` to request a redraw:

```lua
local items = { { id = "1", label = "Loading..." } }

ttt.register({
  sidebar = {
    title = "Data",
    render = function(panel)
      panel:list({
        items = items,
        on_select = function(node)
          -- modify the data
          table.insert(items, { id = tostring(#items + 1), label = "New item" })
          -- request the panel to redraw with updated data
          panel:redraw()
        end,
      })
    end,
  },
})
```

`panel:redraw()` posts an event to the editor's event loop. The render function will be called again on the next frame, and the updated state will be reflected. This is safe to call from any callback, including async callbacks.

## Raw Cell API

For full control over pixel-level rendering, use the low-level cell API. This draws directly to the panel surface without the widget abstraction.

### `panel:size()`

Returns the panel's width and height in cells.

```lua
local w, h = panel:size()
```

**Returns:** two numbers — width, height.

### `panel:cell(x, y, char, [style])`

Draw a single character at the given position.

```lua
panel:cell(0, 0, "X")                         -- default style
panel:cell(1, 0, "Y", "success")              -- named style as string
panel:cell(2, 0, "Z", { style = "danger" })   -- named style as table
```

| Parameter | Type            | Required | Description                                |
|-----------|-----------------|----------|--------------------------------------------|
| `x`       | number          | yes      | Column (0-based).                          |
| `y`       | number          | yes      | Row (0-based).                             |
| `char`    | string          | yes      | Single character to draw (first rune used).|
| `style`   | string or table | no       | Named style string or table with `style` field. |

### `panel:text(x, y, text, [style])`

Draw a text string starting at the given position. Text is clipped to the panel width. A fullwidth character takes two columns; measure with [`ttt.text`](#ttttext-module) to place what follows.

```lua
panel:text(0, 0, "Hello World")                -- default style
panel:text(0, 1, "Error!", "danger")           -- named style as string
panel:text(0, 2, "Hint", { style = "muted" }) -- named style as table
```

| Parameter | Type            | Required | Description                                |
|-----------|-----------------|----------|--------------------------------------------|
| `x`       | number          | yes      | Starting column (0-based).                 |
| `y`       | number          | yes      | Row (0-based).                             |
| `text`    | string          | yes      | Text to draw.                              |
| `style`   | string or table | no       | Named style.                               |

### `panel:clear(x, y, w, h)`

Clear a rectangular region, filling it with spaces in the default style.

```lua
panel:clear(0, 0, 40, 10)
```

| Parameter | Type   | Required | Description         |
|-----------|--------|----------|---------------------|
| `x`       | number | yes      | Left column.        |
| `y`       | number | yes      | Top row.            |
| `w`       | number | yes      | Width in cells.     |
| `h`       | number | yes      | Height in cells.    |

## Mixing Widgets and Raw Cells

You can use both the widget API and the raw cell API in the same render function. When mixed:

- **Widgets** are rendered from the top of the panel in a vertical stack.
- **Raw cells** are drawn directly to the surface and can overlap or fill areas below the widgets.

```lua
render = function(panel)
  -- Widget at the top
  panel:label({ text = "Status Bar", style = "muted" })

  -- Raw drawing below
  local w, h = panel:size()
  for x = 0, w - 1 do
    panel:cell(x, 2, "-", "border")
  end
  panel:text(0, 3, "Custom rendered content")
end
```

Note that raw cell coordinates are relative to the full panel surface, not offset by widget height. If your widgets take up 2 rows, drawing at y=0 will overlap them.

## State Management

Plugin state lives in **Lua local variables** in your entry file. The Lua VM persists for the lifetime of the ttt process, so locals defined at the top level retain their values between render calls:

```lua
local ttt = require("ttt")

-- This table persists across renders
local counter = 0
local items = {}

ttt.register({
  sidebar = {
    title = "Counter",
    render = function(panel)
      panel:label("Count: " .. counter)
      panel:button({
        label = "&Increment",
        on_click = function()
          counter = counter + 1
          table.insert(items, { id = tostring(counter), label = "Item " .. counter })
          panel:redraw()
        end,
      })
      panel:list({ items = items })
    end,
  },
})
```

**Pattern: reactive updates.** Modify your state in callbacks, then call `panel:redraw()` to trigger a re-render with the new state. The render function reads from the current state each time it's called.

## Reconciliation and State Preservation

The widget system uses a **reconciliation** algorithm to preserve interactive state across re-renders:

1. Each render call builds a list of widget descriptors (label, tree, button, etc.).
2. After the render function returns, ttt compares the new descriptors against the previous frame.
3. If a widget at the same position has the same type, it is **updated in place** — preserving user-facing state.
4. If the type changed, the old widget is replaced with a new one.

**What is preserved:**
- **Tree/List:** Expanded/collapsed state of nodes (matched by `id`), selected item, scroll position.
- **Input:** Text content, cursor position.
- **Button:** Focus state.

**What is NOT preserved:**
- Anything that changes when you provide different data (labels, items, badges, icons — these update to reflect the new values).
- State across type changes (if position 0 was a label and becomes a tree, the tree starts fresh).

**Important:** Node `id` fields are critical for tree state preservation. If you change a node's `id`, it will be treated as a new node and lose its expanded state. Use stable, unique IDs.

## Focus and Keyboard Navigation

The plugin panel manages its own focus system. When the plugin panel is focused:

- **Tab** / **Shift+Tab** cycles focus between focusable widgets (trees, lists, tables, inputs, buttons, checkboxes, dropdowns).
- **Arrow keys** navigate within the focused widget (e.g., up/down in a tree).
- **Enter** / **Space** activate the focused widget (select tree node, press button, submit input).
- **Shift+Enter** opens the context menu on the selected tree/list node (if `node_menu` is defined).
- Events not consumed by the focused widget fall through to the `on_event` handler.

Labels, titles, and key-value lists are not focusable. If your panel has only non-focusable widgets and raw cells, all events go directly to `on_event`.

Built-in input editing and Markdown copy shortcuts follow [`keyboard.modifierKey`](/reference/settings/#keyboard), including live changes. Lua key interceptors (`key.press`), fallback `on_event` handlers, and command-line `on_key` hooks also follow this setting: in `super` and `control+super` modes, Super/Cmd shortcuts are reported as Ctrl shortcuts. For example, Super+R arrives as `{ key = "Ctrl-R", mod = "ctrl" }`, so existing Ctrl handlers work without changes.

These handlers cannot distinguish Ctrl from Super in those modes. Physical Ctrl events remain available to Lua hooks in every mode; in `control` mode, Super is reported as `mod = "super"`. Holding Ctrl and Super together preserves both modifiers. Native event routing and terminal input retain the original events.

## Event Handling

There are two levels of event handling:

### Widget Callbacks (Automatic)

Widget-specific events are routed automatically to the callbacks you provide:

| Widget   | Event              | Callback     | Argument(s)                         |
|----------|--------------------|--------------|-------------------------------------|
| Tree     | node activated     | `on_select`  | Node table (`{id, label, ...}`)     |
| Tree     | node expanded      | `on_expand`  | Node table                          |
| Tree     | context menu cmd   | `on_command` | `(command_string, node_table)`      |
| List     | item activated     | `on_select`  | Node table                          |
| List     | context menu cmd   | `on_command` | `(command_string, node_table)`      |
| Button   | pressed            | `on_click`   | (none)                              |
| Input    | text changed       | `on_change`  | Current text (string)               |
| Input    | Enter pressed      | `on_submit`  | Current text (string)               |
| Dropdown | menu item selected | `on_menu`    | Command string                      |
| Table    | row selected       | `on_select`  | Row index (number, 1-based)         |
| Tabs     | tab picked         | `on_change`  | Tab `id` (string)                   |
| Pager    | page changed       | `on_change`  | New offset (number, 0-based)        |
| Table    | row opened         | `on_activate` | Row index (number, 1-based)        |
| Table    | context menu cmd   | `on_command` | `(command_string, row_index)`       |
| Title    | menu item selected | `on_menu`    | Command string                      |

### Fallback Event Handler (`on_event`)

For key and mouse events not consumed by widgets, the `on_event` function receives a Lua table describing the event:

**Key event:**

```lua
{
  type = "key",
  key = "Enter",     -- key name: "Enter", "Tab", "Escape", "Up", "Down", "Left", "Right",
                     -- "Backspace", "Delete", "Home", "End", "PgUp", "PgDn",
                     -- or the character itself ("a", "A", "1", "/", etc.)
  rune = "a",        -- only set for printable character keys
  mod = "ctrl",      -- "ctrl", "alt", "shift", "super", joined in that order with "+"
                     -- (e.g. "ctrl+shift" or "shift+super"); nil when no modifier is held
}
```

**Mouse event:**

```lua
{
  type = "mouse",
  x = 5,             -- column (0-based, relative to panel)
  y = 10,            -- row (0-based, relative to panel)
  button = "left",   -- "left", "right", "middle", "wheel_up", "wheel_down", or "none"
}
```

**Example:**

```lua
on_event = function(event)
  if event.type == "key" then
    if event.key == "r" and not event.mod then
      -- refresh data
      reload_data()
      panel:redraw()
    end
  end
end
```

## Editor API

The `ttt.editor` module provides read and write access to the active editor buffer. All line and column numbers are **1-based** in Lua.

```lua
local editor = require("ttt.editor")
```

### Read Functions

Require the `editor.read` permission.

| Function               | Returns                                                   | Description                          |
|------------------------|-----------------------------------------------------------|--------------------------------------|
| `editor.buffer_text()` | string                                                    | Full buffer content as a single string. |
| `editor.buffer_lines()`| table of strings                                          | Array of lines.                      |
| `editor.current_line()`| string                                                    | Text of the line at cursor.          |
| `editor.get_line(n)`   | string                                                    | Text of line `n` (1-based).          |
| `editor.line_count()`  | number                                                    | Total number of lines in the buffer. |
| `editor.viewport()`    | `{top_line, bottom_line, height}`                         | Visible viewport range (1-based lines) and height in rows. |
| `editor.cursor()`      | `{line, col}`                                             | Current cursor position (1-based).   |
| `editor.selection()`   | `{active, start_line, start_col, end_line, end_col}`     | Selection state (1-based). `active` is boolean. |
| `editor.selection_text()` | string                                                 | Selected text (empty if no selection).|
| `editor.file_path()`   | string                                                    | Absolute path of the active file.    |
| `editor.file_name()`   | string                                                    | Filename only.                       |
| `editor.language()`    | string                                                    | Detected language (e.g. `"go"`, `"lua"`). |
| `editor.byte_to_col(text, byte)` | number                                          | Convert a 1-based **byte** offset in `text` to a 1-based **rune column**. |
| `editor.col_to_byte(text, col)`  | number                                          | Convert a 1-based **rune column** in `text` to a 1-based **byte** offset. |
| `editor.get_cursors()`           | table of `{line, col}`                          | All cursor positions (1-based). Returns a single-element table when no extra cursors are active. |
| `editor.diff()`                  | `{hunks, current_hunk}` or `nil`                | The active diff's change blocks; empty `hunks` inside a diff with no changes, `nil` outside a diff. |

> **Columns are runes, not bytes.** The editor — and every position in the
> `editor.replace` and diagnostics APIs — uses 1-based **rune (visual) columns**.
> But Lua string functions like `string.find` return **byte** offsets, and the
> two diverge on any line containing multi-byte characters (an em-dash `—` is
> 3 bytes but 1 column). Convert offsets you get from Lua before handing them
> to the editor:
>
> ```lua
> local s = string.find(line, "teh")            -- byte offset
> local col = editor.byte_to_col(line, s)        -- rune column the editor expects
> editor.set_cursor(lineNumber, col)
> ```
>
> Skipping this makes squiggles and edits land in the wrong place once a line
> has any non-ASCII text.

### Write Functions

Require the `editor.write` permission.

| Function                                          | Description                                    |
|---------------------------------------------------|------------------------------------------------|
| `editor.insert(line, col, text)`                  | Insert text at position (1-based).             |
| `editor.set_line(line, text)`                     | Replace the entire content of line `line` (1-based). |
| `editor.scroll_to(line)`                          | Scroll so that `line` (1-based) is at the top of the viewport. |
| `editor.scroll_by(delta)`                         | Scroll up/down by `delta` lines (negative = up). |
| `editor.replace(start_line, start_col, end_line, end_col, text)` | Replace a range with text (1-based). |
| `editor.set_cursor(line, col)`                    | Move the cursor (1-based).                     |
| `editor.set_selection(start_line, start_col, end_line, end_col)` | Set selection range (1-based).     |
| `editor.clear_selection()`                        | Clear the current selection.                   |
| `editor.begin_undo_group()`                       | Start grouping subsequent edits into a single undo step. |
| `editor.end_undo_group()`                         | Close the group; all edits since `begin` undo/redo as one operation. |
| `editor.add_cursor(line, col)`                    | Add a cursor at position (1-based). Duplicates are ignored. |
| `editor.clear_cursors()`                          | Collapse back to a single cursor (the primary). |
| `editor.go_to_diff_hunk(index)`                   | Move to a change block in the active diff (1-based). Returns `true`, or `nil, err`. |

All write operations go through the undo system — they can be undone with Ctrl+Z.

**Example:**

```lua
local editor = require("ttt.editor")

-- Read cursor position and current line
local pos = editor.cursor()
local line = editor.current_line()

-- Insert text at cursor
editor.insert(pos.line, pos.col, "// TODO: ")
```

### Diff navigation

A diff tab — a commit, a PR, a staged diff, or a view opened with
`ttt.open_changes` — has no buffer, so the functions above return empty values
there. Use `editor.diff()` and `editor.go_to_diff_hunk()` instead.

```lua
local editor = require("ttt.editor")

local d = editor.diff()
if d then
  ttt.set_status_item("right", "hunks", string.format("%d/%d", d.current_hunk, #d.hunks))
end
```

`editor.diff()` returns `nil` outside a diff. Inside a diff with no change
blocks it returns a table with an empty `hunks` list, so a plugin can tell "no
diff here" from "a diff with no changes".

`editor.diff()` also works in an editable diff (the inline diff over a working
tree file), where the blocks follow the file's current content.

| Field           | Meaning                                                          |
|-----------------|------------------------------------------------------------------|
| `hunks`         | Flat, 1-based list in document order, across every file in the tab. |
| `hunks[i].file_path` | Path of the file the block belongs to.                      |
| `hunks[i].kind` | `"added"`, `"deleted"` or `"modified"`.                          |
| `current_hunk`  | Block at or immediately before the navigation position; `0` before the first block. |

A **block** is a contiguous run of changed lines, not a whole `@@` patch
section, so one `@@` section can hold several blocks. Blocks stay addressable
across wrapping, split/unified mode and collapsing, and a block inside a
collapsed file is still listed; jumping to it expands that file. Indices are
recomputed on each call, so read them again after the diff changes rather than
caching them.

`editor.go_to_diff_hunk(index)` reveals the file, moves to the block and
scrolls it into view. It changes no buffer content and returns `nil, err` for an
index out of range.

Neither function wraps: going past the last block returns an error. Build the
wrap-around you want on top of `current_hunk`:

```lua
local d = editor.diff()
if d and #d.hunks > 0 then
  local nextIndex = d.current_hunk + 1
  if nextIndex > #d.hunks then nextIndex = 1 end
  editor.go_to_diff_hunk(nextIndex)
end
```

The palette commands `Git: Next Changed Hunk` and `Git: Previous Changed Hunk`
share this navigation inside a diff, and keep their git-gutter behaviour in a
normal file tab.

## Diagnostics

Plugins can publish editor **diagnostics** — curly-underline squiggles with a
hover message — through the `ttt.diagnostics` module. This is how linters, spell
checkers and similar tools surface problems. Requires the `editor.diagnostics`
permission.

```lua
local diag = require("ttt.diagnostics")

diag.publish("/abs/path/to/file.lua", {
  {
    line = 3, col = 5, end_line = 3, end_col = 8,   -- 1-based rune columns
    severity = "warning",                            -- "error" | "warning" | "info" | "hint"
    style = "danger",                                -- optional named style for the squiggle colour
    message = "Did you mean 'and'?",                 -- shown on hover / in the Problems panel
    source = "my-linter",                            -- optional label
  },
})

diag.clear("/abs/path/to/file.lua")   -- clear this plugin's diagnostics for one file
diag.clear()                          -- clear all of this plugin's diagnostics
```

### `diagnostics.publish(path, items)`

Replaces this plugin's diagnostics for `path` with `items`. Each item is a table:

| Field      | Type   | Required | Description                                                              |
|------------|--------|----------|--------------------------------------------------------------------------|
| `line`     | number | yes      | 1-based start line.                                                      |
| `col`      | number | yes      | 1-based start **rune column** (see the note below).                     |
| `end_line` | number | no       | 1-based end line. Defaults to `line`.                                   |
| `end_col`  | number | no       | 1-based end column, exclusive. Defaults to `col + 1`.                   |
| `severity` | string | no       | `"error"`, `"warning"` (default), `"info"`, or `"hint"`.                |
| `style`    | string | no       | A named style for the squiggle colour, overriding the severity default. |
| `message`  | string | no       | Text shown on hover and in the Problems panel.                          |
| `source`   | string | no       | A short label identifying the producer.                                 |

Publishing an empty list clears the plugin's diagnostics for that path. Your
diagnostics coexist with the language server's (they don't replace each other)
and are cleared automatically when the plugin is disabled, reloaded or
uninstalled.

> **Columns are rune columns, not bytes.** `col`/`end_col` are 1-based rune
> (visual) columns. Lua's `string.find` returns *byte* offsets, which diverge on
> multi-byte lines — convert them with `editor.byte_to_col` before publishing,
> or squiggles will land in the wrong place.

### `diagnostics.clear([path])`

Clears this plugin's diagnostics. With a `path`, clears just that file; with no
argument, clears every file.

## Decorations

Plugins can tint, reverse, or visually hide whole lines and text ranges, and
draw notes between lines, through the `ttt.decorations` module, for coverage,
review comments, matches the plugin found, or focusing on relevant code. They do
not change the buffer (notes are not part of it) or touch the user's search or
selection. Requires the `editor.decorations` permission.

```lua
local deco = require("ttt.decorations")

deco.set("/abs/path/to/main.go", {
  { line = 10, end_line = 14 },                                 -- tint lines 10 to 14
  { line = 12, col = 9, end_col = 17 },                         -- highlight text on line 12
  { line = 15, col = 8, ghost_text = " + 1" },                  -- preview an insertion at column 8
  { line = 14, note = "Flags are parsed once, here." },         -- a note under line 14
  { line = 20, col = 5, end_line = 22, end_col = 2, style = "highlight" },
  { line = 30, end_line = 35, style = "hide" },                 -- conceal text without changing layout
})

deco.clear("/abs/path/to/main.go")   -- clear this plugin's decorations for one file
deco.clear()                         -- clear all of this plugin's decorations
```

### `decorations.set(path, items)`

Replaces this plugin's decorations for `path` with `items`. An item without
`col` tints whole lines; an item with `col` and `end_col` highlights text; an
item with `note` draws the note under `line`. A `ghost_text` item previews an insertion.

| Field      | Type   | Required | Description                                                          |
|------------|--------|----------|----------------------------------------------------------------------|
| `line`     | number | yes      | 1-based start line.                                                  |
| `end_line` | number | no       | 1-based end line. Defaults to `line`; `math.huge` reaches the end of the file. |
| `col`      | number | no       | 1-based **rune column** of a text highlight or ghost text anchor.                   |
| `end_col`  | number | for text highlights | 1-based end column on `end_line`, exclusive.                       |
| `ghost_text` | string | no | A muted, single-line preview before the rune at `col`. Omit `col` to preview at the end of `line`. Columns beyond the end-of-line position are ignored. Use a nonempty string without control characters. The preview shifts the displayed text on its row and clips at the pane edge. Editing the line clears the preview. |
| `note`     | string | no       | Text drawn on rows under `line`, wrapped to the pane (at most 80 columns) and indented like the line. Blank lines separate paragraphs. A note item takes only `line` and `style`, and its style can't be `reverse` or `hide`. |
| `style`    | string | no       | A named style whose background is used; for a note, its colors. Defaults to `highlight` for lines, `highlight_strong` for text and `note` for notes. `reverse` swaps the text and background colors instead, on text only. `hide` conceals text using its background color, keeping the characters' space and the buffer unchanged. |

`hide` works on whole lines or text ranges. It uses the background already on
the text, including active-line and decoration backgrounds, and needs no theme
color. Selection and search highlights take precedence. Clearing the decoration
shows the text again; copying and saving still use the original text.

Lines and columns are whole numbers from 1. An invalid item (no `line`,
`end_line` before `line`, a text highlight with only one column field, an empty text range, an
unknown style, a blank or non-text `note`, or a note with `end_line`, `col`,
`end_col` or style `reverse` or `hide`) raises an error and sets nothing. Lines past the end of the file
are ignored.

The file does not have to be open; its decorations show when it opens, and
they follow it when it is renamed or saved under a new name. They move with
edits. A text highlight on a line that is edited is removed, since its columns
no longer match, and a tint or note goes with a deleted line. All of the file's
decorations are removed when its tab is closed with unsaved edits, or when a
single action makes too many edits at once to follow (a multi-cursor edit of
dozens of lines, say); set them again from `editor.change` or `file.open` if
you need them back. A tab showing an inline diff hides them until the diff
closes. When several plugins decorate the same text, the plugin whose name
sorts last wins. Decorations are cleared when the plugin is disabled, reloaded
or uninstalled.

Columns are rune columns: convert `string.find` byte offsets with
`editor.byte_to_col`, as for diagnostics.

### `decorations.clear([path])`

Clears this plugin's decorations. With a `path`, clears just that file; with no
argument, clears every file.

## Bookmarks

Plugins can manage gutter **bookmarks**, a per-line icon drawn left of the line
number, through the `ttt.bookmarks` module. ttt never sets a bookmark on its
own: a plugin listens for the `gutter.click` event and decides what a click
does. Storage is the plugin's responsibility too: ttt only holds bookmarks for
the current session, so a plugin that wants them to survive a restart must
persist them itself (for example with [`ttt.storage`](#tttstorage-module)),
using `get_all`/`set_all` to save and restore. Requires the `editor.bookmarks`
permission.

All functions operate on the **currently active file** — there's no `path`
argument, unlike `ttt.diagnostics` (which can target files that aren't even
open).

```lua
local bookmarks = require("ttt.bookmarks")

bookmarks.set(42, "★", "success")   -- 1-based line, icon, named style
bookmarks.remove(42)

local b = bookmarks.get(42)
if b then
  ttt.notify(b.icon .. " at line 42, style " .. b.style)
end

-- Bulk sync, e.g. right after opening a file, restoring from your own storage:
bookmarks.set_all({
  { line = 3, icon = "★", style = "success" },
  { line = 10, icon = "★", style = "success" },
})

local all = bookmarks.get_all()   -- {{line=3, icon="★", style="success"}, ...}

bookmarks.clear()   -- remove every bookmark in the current file
```

Bookmarks are shared document state, not resources owned by the plugin that last changed them. Every plugin with `editor.bookmarks` permission works with the same bookmark set for the active file:

- `get` and `get_all` read the current marks, regardless of who created them.
- `set` replaces the mark on that line, and `remove` removes the current mark.
- `set_all` replaces the entire set, while `clear` removes every mark in the file.

TTT deliberately leaves bookmarks in place when a plugin is disabled, uninstalled, updated, reloaded, or replaced by the debug runner. They belong to the document and remain until the user or an authorized plugin changes them. Because the API is shared, `set_all` and `clear` can also change marks created by other plugins; plugins that need isolated state should keep their own data rather than treating document bookmarks as private storage.

### `bookmarks.set(line, icon, style)`

Sets (or replaces) the bookmark on `line` (1-based). `icon` is a single
character; `style` is a named style (see [Styles](#styles)).

### `bookmarks.get(line)`

Returns `{icon, style}` for `line`, or `nil` if there's no bookmark there.

### `bookmarks.remove(line)`

Removes the bookmark on `line`, if any.

### `bookmarks.set_all(items)`

Replaces **all** bookmarks in the current file with `items` — a list of
`{line, icon, style}` tables. Use this instead of calling `set` in a loop when
restoring many bookmarks at once (e.g. on file open); it's one call instead of
N.

### `bookmarks.get_all()`

Returns every bookmark in the current file as a list of `{line, icon, style}`
tables.

### `bookmarks.clear()`

Removes every bookmark in the current file.

### The `bookmark.change` event

Fires via `ttt.events` whenever a bookmark is added or removed through
`set`/`remove`/`set_all`/`clear`, including calls made by other plugins:

```lua
local events = require("ttt.events")

events.on("bookmark.change", function(path, line, action, icon, style)
  -- action is "set", "remove", "set_all", or "clear"
  -- for "set_all"/"clear", line/icon/style carry no meaningful value —
  -- re-read with get_all() if you need the resulting full state
end)
```

### The `gutter.click` event

Fires via `ttt.events` when the user clicks the left side of the gutter,
including the left half of the displayed number (and the middle digit for odd widths). The callback receives the active file's path and the
clicked 1-based line. Toggle a bookmark there to give the click meaning:

```lua
local events = require("ttt.events")

events.on("gutter.click", function(path, line)
  if bookmarks.get(line) then
    bookmarks.remove(line)
  else
    bookmarks.set(line, "◆", "bookmark")
  end
end)
```

Click the right half of the number or the gutter space to its right to toggle a fold.

## Editor Context Menu

A plugin can contribute items to the editor's activation / right-click menu —
for example a spell checker's "Correct to …" actions. Requires `editor.read`.

```lua
local editor = require("ttt.editor")

editor.register_context_menu(function(line, col, word)
  -- line, col are 1-based; word is the word under the click ("" if none)
  if word ~= "recieve" then return {} end
  return {
    { label = "Correct to 'receive'", on_select = function()
        editor.replace(line, col, line, col + #word, "receive")
    end },
    { separator = true },
    { label = "Add to dictionary", on_select = function() --[[ ... ]] end },
  }
end)
```

The callback receives the clicked position and the word under it, and returns an
array of items. Each item is either `{ label = "...", on_select = function() ... end }`
or `{ separator = true }`. The items are appended to the editor's context menu,
and `on_select` runs when the user picks one. Return an empty table to
contribute nothing for that click.

## Filesystem API

The `ttt.fs` module provides file system access. Access is restricted to the paths the `fs.read` and `fs.write` permissions grant, plus the plugin's own directory. Paths outside them (including via symlinks) return an "access denied" error.

```lua
local fs = require("ttt.fs")
```

### Path scoping

`fs.read` and `fs.write` are scoped separately, and each is a boolean or an array of paths:

```json
"fs.read": true                                         // the workspace folders
"fs.read": ["{workspace}", "~/.local/state/omarchy"]    // the workspace and one extra directory
"fs.write": ["{config}/themes"]                         // only ttt's themes directory
"fs.read": ["*"]                                        // any path
```

An array grants exactly the listed paths: the workspace is included only when `{workspace}` is listed. Each entry is `*`, `{workspace}`, an absolute path, or a path starting with `~` (your home directory) or `{config}` (ttt's config directory: `~/.config/ttt`, `$XDG_CONFIG_HOME/ttt` when that directory exists, or `TTT_CONFIG_DIR`). The approval dialog shows every path, and a manifest with any other entry fails to load. Prefer the narrowest list your plugin needs.

The `fs` functions expand a leading `~` or `{config}` in their path argument the same way, so a plugin never has to look up either directory:

```lua
local palette = fs.read("~/.local/state/omarchy/current/theme/colors.toml")
fs.write("{config}/themes/omarchy.json", theme_json)
```

### `fs.read(path)`

Read the contents of a file. Requires `fs.read` permission.

**Returns:** `content_string` on success, or `nil, error_string` on failure.

```lua
local content, err = fs.read("/tmp/config.json")
if content then
  -- process content
else
  ttt.log("error", "Failed to read: " .. err)
end
```

### `fs.write(path, content)`

Write content to a file. Requires `fs.write` permission.

Missing parent directories are created only within a granted write path, including the granted directory itself if its parent already exists. Symlinks do not extend the grant.

**Returns:** `true` on success, or `nil, error_string` on failure.

```lua
local ok, err = fs.write("output.txt", "hello world")
if not ok then
  ttt.log("error", "Failed to write: " .. err)
end
```

### `fs.exists(path)`

Check if a file or directory exists. Requires `fs.read` permission.

**Returns:** boolean.

```lua
if fs.exists("/tmp/config.json") then
  -- file exists
end
```

### `fs.list(path)`

List entries in a directory. Requires `fs.read` permission.

**Returns:** array of `{name, is_dir}` tables on success, or `nil, error_string` on failure.

```lua
local entries, err = fs.list("/home/user/project")
if entries then
  for _, entry in ipairs(entries) do
    if entry.is_dir then
      ttt.log("dir: " .. entry.name)
    else
      ttt.log("file: " .. entry.name)
    end
  end
end
```

## System API

The `ttt.system` module provides command execution and environment variable access.

```lua
local sys = require("ttt.system")
```

### `sys.exec(binary, [args], [opts])`

Execute a command synchronously. Requires the `system.exec` permission with the binary listed in the allowlist.

| Parameter | Type   | Required | Description                              |
|-----------|--------|----------|------------------------------------------|
| `binary`  | string | yes      | Command to execute. Must be in the `system.exec` permission allowlist. |
| `args`    | table  | no       | Array of string arguments.               |
| `opts`    | table  | no       | Options table, see below. |

**Options:**

| Field        | Type   | Description                                                      |
|--------------|--------|------------------------------------------------------------------|
| `stdin`      | string | Written to the command's standard input. Nothing is written when omitted or empty. |
| `env`        | table  | Extra environment variables for the child, as `{NAME = "value"}`, merged over the editor's environment. |
| `timeout_ms` | number | Kill the command after this many milliseconds. Must be positive. |
| `max_output_bytes` | number | Kill the command once its stdout and stderr together exceed this many bytes. The result keeps the first `max_output_bytes` bytes and sets `truncated`. Must be at least 1. |
| `on_stdout`, `on_stderr` | function | `sys.exec_async` only: receive the output in chunks as it arrives instead of in the result. See [Streaming output](#streaming-output). |

**Returns** a table:

| Field       | Type    | Description                                     |
|-------------|---------|-------------------------------------------------|
| `stdout`    | string  | Standard output.                                |
| `stderr`    | string  | Standard error, or the error message when the command could not run, timed out or was cancelled. |
| `exit_code` | number  | Exit code (`0` for success, `-1` for exec errors, timeouts, cancellation and truncation). |
| `timed_out` | boolean | `true` when `timeout_ms` elapsed and the command was killed. |
| `cancelled` | boolean | `true` when an `exec_async` handle's `cancel()` killed the command. |
| `truncated` | boolean | `true` when the output passed `max_output_bytes` and the command was killed. `stdout` and `stderr` hold what arrived before the limit. |

```lua
local result = sys.exec("git", {"status", "--porcelain"})
if result.exit_code == 0 then
  -- parse result.stdout
end
```

Many tools read the text they operate on from standard input rather than from a
file argument — formatters like `prettier` and `gofmt`, and checkers like
`aspell`. Pass it with `stdin`:

```lua
local result = sys.exec("aspell", {"pipe", "--mode=markdown"}, {
  stdin = "!\n^" .. line .. "\n",
})
```

Prefer `stdin` over passing document text as an argument. Arguments are capped
by the OS (`ARG_MAX`, commonly 2 MB) and are visible to every process on the
machine via `ps`; standard input has neither limit.

Pass secrets such as database passwords through `env` for the same reason:

```lua
local result = sys.exec("psql", {"-h", host, "-U", user, "-c", query}, {
  env = { PGPASSWORD = password },
  timeout_ms = 10000,
})
if result.timed_out then
  ttt.notify("Query timed out")
end
```

`env` values are set only in the child's environment (and inherited by any process it starts). They are not set in the editor's environment and do not appear on the command line. Keys must be non-empty strings without `=` or NUL, and values must be strings or numbers. Keys that change which code the child loads are rejected: `PATH`, `LD_*` and `DYLD_*` for every binary, and `GIT_*` for `git`. An invalid `env` or `timeout_ms` raises an error.

Arguments go to the binary as they are, with no shell in between, so characters like `=!`, `;` or `$` in a password, connection string or query need no escaping. Only `git` arguments are checked, because git runs some configuration values as commands: an argument containing `=!` (a shell alias set through `-c`) or a flag like `--upload-pack`, `--config-env` or `core.fsmonitor` is rejected.

### `sys.exec_async(binary, [args], [opts], callback)`

Execute a command asynchronously. The callback receives the same result table and is called on the main thread when the command completes. The UI remains responsive during execution.

| Parameter  | Type     | Required | Description                                  |
|------------|----------|----------|----------------------------------------------|
| `binary`   | string   | yes      | Command to execute.                          |
| `args`     | table    | no       | Array of string arguments. May be omitted — the callback can be the second argument. |
| `opts`     | table    | no       | Options table, same fields as `sys.exec`. Requires `args` to be passed too. |
| `callback` | function | yes      | Receives the result table when done.         |

**Returns** a handle with a `cancel()` method. Cancelling kills the command, and the callback then receives a result with `cancelled = true`. `cancel()` returns `true` if the command was still running and `false` once it has finished. Running commands are also killed when the plugin is disabled, reloaded or uninstalled; their callbacks do not run.

```lua
sys.exec_async("docker", {"ps", "--format", "{{.Names}}"}, function(result)
  if result.exit_code == 0 then
    -- process result.stdout
  end
  panel:redraw()
end)

-- Without arguments:
sys.exec_async("uptime", function(result)
  panel:redraw()
end)

-- With stdin:
sys.exec_async("aspell", {"pipe"}, {stdin = text}, function(result)
  -- parse result.stdout
end)

-- Cancellable:
local query = sys.exec_async("psql", {"-c", sql}, {env = {PGPASSWORD = password}}, function(result)
  if result.cancelled then return end
  -- show result.stdout
end)
-- later, for example from a Cancel button:
query:cancel()
```

#### Streaming output

By default the whole output is collected and handed to the callback at the end, so a command that prints a lot (a large query result, a long log) holds all of it in memory first. Pass `on_stdout` and `on_stderr` to receive it as it arrives instead:

```lua
local rows, partial = {}, {}
local query = sys.exec_async("psql", {"-At", "-c", sql}, {
  env = {PGPASSWORD = password},
  max_output_bytes = 50 * 1024 * 1024,
  on_stdout = function(chunk)
    local start = 1
    for newline in chunk:gmatch("()\n") do
      partial[#partial + 1] = chunk:sub(start, newline - 1)
      rows[#rows + 1] = table.concat(partial)
      partial = {}
      start = newline + 1
    end
    partial[#partial + 1] = chunk:sub(start)
    panel:redraw()
  end,
}, function(result)
  local last = table.concat(partial)
  if last ~= "" then
    rows[#rows + 1] = last
  end
  if result.truncated then
    ttt.notify("Showing the first 50 MB of results")
  end
end)
```

- Chunks end at a newline, so a line up to 64 KiB is never split across two calls. A longer line arrives in pieces of at most 64 KiB, split at a UTF-8 character boundary, so carry the text after the last newline over to the next call, as above. The last chunk may lack a trailing newline. Output without a newline arrives when the line completes or the command ends.
- Callbacks run on the main thread, in order, and all of them before the final callback. Each stream is ordered on its own; how stdout and stderr chunks interleave is not defined.
- ttt reads more output only after the previous chunk's callback returns. A command that prints faster than the plugin handles it waits instead of filling memory, so keep the callback quick.
- A streamed stream is not collected: the result's `stdout` (or `stderr`) is empty. A stream without a callback is collected as usual.
- After `cancel()`, a timeout or the plugin unloading, no more chunks are delivered. `max_output_bytes` counts streamed bytes too, and the chunks stop at the limit.
- `sys.exec` raises an error for `on_stdout` and `on_stderr`: it blocks the main thread, so there is nowhere to deliver chunks.

### `sys.request_exec(path, callback)`

Ask the user to approve running one binary by absolute path. The `system.exec` allowlist matches exactly, so a plugin allowed `"psql"` runs `psql` from `PATH` but not `/opt/pg16/bin/psql`. Use this when the user points the plugin at a specific copy, for example in a setting.

| Parameter  | Type     | Required | Description |
|------------|----------|----------|-------------|
| `path`     | string   | yes      | Absolute, clean path. Its file name must match a `system.exec` entry the plugin was granted. |
| `callback` | function | yes      | Receives `true` if the path is granted, `false` if the user denied or dismissed the dialog. |

**Returns** `true` when the request was made, or `nil, err` when the path is invalid, its file name is not in the allowlist, or another dialog is open.

ttt shows its own approval dialog with the full path. Allowing it records the grant for this plugin in `plugins.ttt.json`, next to its other approvals, so it survives restarts and updates; denying records nothing. A path that is already granted calls back `true` without a dialog. The grant covers that exact path only, never other files with the same name, and stops applying if the manifest no longer lists the file name. Uninstalling the plugin removes it.

Call it in response to a user action, such as saving a setting, not on every run:

```lua
local function use_binary(path)
  sys.request_exec(path, function(granted)
    if granted then
      sys.exec_async(path, {"--version"}, function(result)
        ttt.notify(result.stdout)
      end)
    end
  end)
end
```

### `sys.spawn(binary, [opts])`

Spawn a long-lived child process with **raw piped stdio** — the missing
middle between one-shot `sys.exec` and PTY-hosted `terminal.spawn`. Use it
for interactive protocols: JSON-RPC agents over stdio, REPLs, and streaming
tools where you exchange a conversation with the child's pipes. Requires the
`system.exec` permission; the binary must be in the same allowlist.
Environment variables follow the same validation and restrictions as `sys.exec`;
invalid environments or non-function callbacks raise an error before spawning.

**Options** (all optional):

| Field | Type | Description |
|-------|------|-------------|
| `args` | table | Array of string arguments. |
| `cwd` | string | Working directory for the child. |
| `env` | table | Map of extra environment variables (`{NAME = "value"}`), merged onto the host environment. |
| `on_stdout` | function | Called with each stdout chunk (`string`) on the main thread. |
| `on_stderr` | function | Called with each stderr chunk (`string`) on the main thread. |
| `on_exit` | function | Called once with `(exit_code, err)` when the child exits. |

**Returns** a process handle on success, or `nil, error` on failure.

The handle has methods:

| Method | Description |
|--------|-------------|
| `proc:write(data)` | Queue `data` for the child's stdin. Returns `true`, or `nil, error` when the process is closed or the write queue (64 messages) is full. |
| `proc:close_stdin()` | Close the child's stdin after all queued writes flush, so it sees EOF. |
| `proc:kill()` | Terminate the child. |
| `proc:pid()` | The child's process id. |

Chunks arrive in arbitrary sizes — accumulate and split on your protocol's
framing (e.g. newline-delimited JSON). Both streams are always drained even
without callbacks, so a child can't stall on a full pipe. Spawned processes
are killed automatically when the plugin is reloaded or unloaded.

```lua
local sys = require("ttt.system")

local buf = ""
local proc, err = sys.spawn("devin", {
  args = {"acp"},
  cwd = ".",
  on_stdout = function(chunk)
    buf = buf .. chunk
    -- split buf on '\n' and json-decode complete lines
  end,
  on_exit = function(code) ttt.log("agent exited: " .. code) end,
})
if proc then
  proc:write('{"jsonrpc":"2.0","id":0,"method":"initialize","params":{}}\n')
end
```

### `sys.env(name)`

Read an environment variable. Requires `system.env` permission.

**Returns:** the value as a string (empty string if not set).

```lua
local home = sys.env("HOME")
```

## Network API

The `ttt.net` module provides HTTP request capabilities. Requires the `network.http` permission.

Only `http` and `https` URLs are allowed, requests go only where the permission allows (see below), requests time out after 30 seconds, and response bodies are capped at 10 MB.

```lua
local net = require("ttt.net")
```

### Network host scoping

The `network.http` permission can be a boolean or an array of destinations:

```json
"network.http": true                                       // any destination, local services included
"network.http": ["api.github.com", "127.0.0.1:4250", "192.168.1.50:8080"] // only these
```

Each entry is a hostname or IP, with an optional port; `[::1]:4250` for an IPv6 address with a port. An entry without a port allows any port on that host. Entries can be public, loopback or LAN addresses, so a plugin can talk to a companion process, a language tool or a dev server on the user's machine. An entry that can never match (`https://api.github.com`, `host:0`) is a manifest error.

When an array is declared, `ttt.net` requests anywhere else fail with a permission error in the response table (`status = 0`, `error` set) — the request never leaves the editor. Hostnames match exactly and case-insensitively (`api.github.com` does not cover `codeload.github.com`; list each host you need), and IPs match by value. Redirects are followed only to listed destinations, so list a host your endpoint redirects to as well; otherwise the request fails with a permission error. The approval dialog shows the exact entries, or says that `true` covers any destination, including local services, so users can see what a plugin talks to. Prefer an explicit list over `true` whenever your plugin knows its endpoints.

A `network.http` approved before it could reach local services, `true` or a list, is asked for again the next time ttt starts.

> This scopes the `ttt.net` client only. A plugin that also has `system.exec` for a network-capable binary (`curl`, `git`, `gh`, …) can still reach the network through that binary — `system.exec` is the permission that governs it.

### HTTP Response Table

All HTTP functions return (or pass to callbacks) a response table:

| Field     | Type   | Present      | Description                    |
|-----------|--------|--------------|--------------------------------|
| `status`  | number | always       | HTTP status code (`0` on error). |
| `body`    | string | always       | Response body (empty on error). |
| `headers` | table  | on success   | String-to-string map of response headers. |
| `error`   | string | on error only | Error message.                 |

### `net.get(url, [opts])`

Synchronous HTTP GET.

| Parameter | Type   | Required | Description                                |
|-----------|--------|----------|--------------------------------------------|
| `url`     | string | yes      | Request URL.                               |
| `opts`    | table  | no       | Options table with `headers` (string-to-string map). |

```lua
local resp = net.get("https://api.example.com/data")
if resp.error then
  ttt.log("error", resp.error)
elseif resp.status == 200 then
  -- process resp.body
end

-- With custom headers:
local resp = net.get("https://api.example.com/data", {
  headers = { ["Authorization"] = "Bearer token" },
})
```

### `net.post(url, [opts])`

Synchronous HTTP POST.

| Parameter | Type   | Required | Description                                |
|-----------|--------|----------|--------------------------------------------|
| `url`     | string | yes      | Request URL.                               |
| `opts`    | table  | no       | Options: `headers` (map) and `body` (string). |

```lua
local resp = net.post("https://api.example.com/data", {
  headers = { ["Content-Type"] = "application/json" },
  body = '{"key": "value"}',
})
```

### `net.get_async(url, [opts], callback)`

Asynchronous HTTP GET. The callback receives the response table. If `opts` is provided, callback is the third argument; otherwise it is the second.

```lua
-- Without options (callback is 2nd arg):
net.get_async("https://api.example.com/data", function(resp)
  if resp.status == 200 then
    -- process resp.body
    panel:redraw()
  end
end)

-- With options (callback is 3rd arg):
net.get_async("https://api.example.com/data", {
  headers = { ["Authorization"] = "Bearer token" },
}, function(resp)
  -- process response
  panel:redraw()
end)
```

### `net.post_async(url, opts, callback)`

Asynchronous HTTP POST. The `opts` table and callback are both required.

```lua
net.post_async("https://api.example.com/data", {
  headers = { ["Content-Type"] = "application/json" },
  body = '{"key": "value"}',
}, function(resp)
  if resp.status == 200 then
    -- process resp.body
    panel:redraw()
  end
end)
```

## RPC API

The `ttt.rpc` module opens a persistent JSON-RPC 2.0 connection to another process, framed with `Content-Length` headers like the Language Server Protocol. Either side can send requests and notifications, so a companion process can drive the editor through your plugin: open files, read the screen, type, or click. Requires the `network.rpc` permission.

```lua
local rpc = require("ttt.rpc")
```

The plugin always dials out; it cannot listen. The process on the other end is usually started by something else, such as an agent, a daemon, or a tool the user runs.

### RPC endpoint scoping

`network.rpc` lists the endpoints the plugin may connect to:

```json
"network.rpc": ["127.0.0.1:4250", "unix:~/.cache/my-hub.sock"]
```

An entry is a host or IP with a required port, or `unix:` followed by a socket path that is absolute or starts with `~` or `{config}`. `rpc.connect` must name a listed endpoint. The approval dialog shows each endpoint, because a process there can make the plugin act with every other permission it holds.

### `rpc.connect(endpoint, opts, callback)`

Connects in the background and calls `callback(conn, err)` on the main thread: `conn` on success, or `nil` and an error message.

| Option | Type | Description |
|--------|------|-------------|
| `on_request` | function | `(method, params)` for a request from the peer. Its return value is the result; raising an error sends an error reply. Without it, requests get method-not-found. |
| `on_notification` | function | `(method, params)` for a notification from the peer. |
| `on_close` | function | `(err)` when the connection ends: `nil` when either side closed it normally, otherwise the error. |

Params and results convert between JSON and Lua values as `ttt.json` does. Callbacks run on the main thread; peer request and notification handlers run in the order their messages arrived. Replies can arrive in a different order and are matched by request ID. Incoming message bodies are limited to 32 MiB and headers to 8 KiB; exceeding either limit closes the connection.

### Connection methods

| Method | Description |
|--------|-------------|
| `conn:request(method, params, [callback])` | Send a request. `callback(result, err)` receives the result, or `nil` and the peer's error message. |
| `conn:notify(method, params)` | Queue a notification without waiting for the peer to read it. Returns `true` when accepted, or `false` and an error message when closed or the queue is full. A full queue leaves the connection open so the plugin can retry later. |
| `conn:close()` | Close the connection. Connections also close when the plugin unloads. |

Outbound frames share an ordered queue capped at 64 frames and 32 MiB, including the frame being written. A full queue rejects a notification or outgoing request; requests report the error through their callback. A reply that cannot be queued, a failed write, or a write taking longer than 10 seconds closes the connection and reports the failure through `on_close`.

Incoming callbacks are limited to 256 pending messages and 32 MiB of retained message data per connection, including callbacks currently being delivered. Exceeding either limit closes the connection with an incoming-queue error. Closing a connection or unloading its plugin discards queued messages. The connect and close callbacks are delivered separately from this budget.

```lua
local rpc = require("ttt.rpc")

rpc.connect("unix:~/.cache/my-hub.sock", {
  on_request = function(method, params)
    if method == "editor/open" then
      ttt.open_file(params.path, params.line)
      return { ok = true }
    end
    error("unknown method " .. method)
  end,
  on_close = function(err)
    ttt.log("info", "hub disconnected " .. tostring(err))
  end,
}, function(conn, err)
  if not conn then
    ttt.log("error", "hub unavailable: " .. err)
    return
  end
  conn:notify("hello", { version = ttt.version() })
end)
```

## Automation API

`ttt.automation` provides acknowledged actions for companion processes, such as an agent driving the editor over [`ttt.rpc`](#rpc-api). Use it when you need to know an action has been applied before doing the next thing; for input that does not need confirmation, `ttt.key`, `ttt.type`, `ttt.click` and `ttt.drag` are simpler and send their events in one batch. Call `automation.run(action, args, callback)` on the UI thread. It returns a cancellation function; `callback(result, err)` runs on the main thread after the action has been handled and redrawn. Unloading the plugin cancels outstanding automation. Already-applied changes remain available to normal undo.

```lua
local automation = require("ttt.automation")
local cancel = automation.run("paste", "hello\nworld", function(result, err)
  if err then ttt.log("error", err) end
end)
```

| Action | Permission | Arguments / result |
|--------|------------|--------------------|
| `session` | `editor.read` | No arguments; returns PID, workspace paths, active file and ttt version. |
| `buffer` | `editor.read` | No arguments; returns path, complete text and one-based cursor. |
| `screenshot` | `screen.read` | No arguments; returns the screen text. |
| `debug` | `screen.read`, `editor.read`, `terminal.read` | No arguments; returns the structured debug state, which includes buffer text and terminal history. |
| `commands` | `commands` | No arguments; returns command IDs and titles. |
| `command`, `exec` | `commands` | Command ID or exact command title. |
| `open` | `commands` | JSON object string with `path`, optional one-based `line` and `readonly`. |
| `panel`, `copy` | `commands` | Bottom panel ID, or no arguments for copy. |
| `clipboard` | `clipboard.read` | No arguments; returns clipboard text. |
| `click`, `rclick`, `hover` | `input` | `x y`, in zero-based screen cells. |
| `drag` | `input` | `x1 y1 x2 y2`. |
| `scroll` | `input` | `x y signed-count`, positive down; maximum magnitude 1000. |
| `key` | `input` | Key combination or chord, as in keybindings. |
| `type`, `paste` | `input` | Text input. Type sends individual key presses, mapping LF, CRLF and CR to Enter (one Enter per CRLF); other control characters follow key handling. Paste inserts literal text through the editor's undoable paste path. |
| `wait` | `input` | Milliseconds, at most 30000. |
| `wait-for` | `screen.read` | Screen text and optional `timeout=MS`, as in `--exec`; at most 30000 ms, default 5000. |

The `type` action rejects input above 64 KiB of UTF-8 text through its callback, before applying any input. Use `paste` for larger text.

Call `cancel()` to stop waiting and prevent queued events from applying. Claimed events finish handling before cancellation returns through the callback. Actions fail while plugin permission approvals are pending; synthesized input cannot approve permissions. Commands may start external work that continues after their acknowledgment; use `wait-for` or inspect state to observe its completion.

## Events API

The `ttt.events` module lets plugins react to editor and command execution events.

```lua
local events = require("ttt.events")
```

### `events.on(event_name, callback)`

Register an event listener. Multiple listeners can be registered for the same event.

**File events** (require `events.file` permission):

| Event         | Description                 |
|---------------|-----------------------------|
| `file.open`   | A file was opened, including files opened by a plugin file handler. |
| `file.close`  | A file tab was closed, including file handler tabs. |
| `file.save`   | A file was saved.           |

**Editor events** (require `events.editor` permission):

| Event           | Description                 |
|-----------------|-----------------------------|
| `editor.change` | Buffer content changed.     |
| `cursor.change` | Cursor position changed (line or column). |
| `tab.change`    | The active editor tab changed, including to a plugin or terminal tab, or a file was opened from the CLI. Switching between two tabs for the same file does not fire it. |
| `terminal.change` | The active terminal changed. It is the selected terminal in the editor or the terminal panel, whichever had focus last. Focusing anything else, such as the sidebar, does not change that. |

`terminal.change` callbacks receive the terminal's ID, or `""` when no terminal is active. Other file and editor callbacks receive the file path of the affected file as their single argument. When the active tab is not a file, `tab.change` and `cursor.change` receive its key instead:

| Active tab | Value |
|------------|-------|
| File, including `ttt.open_file` read-only mode | The file path. |
| Plugin tab opened with an `id` | `plugin:<plugin name>:<id>` |
| Plugin tab opened without an `id` | The tab's title. |
| Read-only buffer (`ttt.open_readonly`) | The tab's title, or the optional file path when the title is empty. |
| Terminal | `terminal:<id>`, where `<id>` is what `term.spawn` returned. |

`tab.change` is not sent when both the title and file path are empty. Distinct read-only buffers still produce tab and cursor events when their payloads match another tab’s title or path.

Other tabs, such as untitled files and Settings, send values that may change, so do not rely on them. Check the value before using it as a file path. Terminals in the bottom panel are not editor tabs and do not fire `tab.change`; use `terminal.change` to follow those too.

```lua
local id = term.spawn{ shell = "htop", location = "editor" }

events.on("tab.change", function(value)
  if id and value == "terminal:" .. id then
    ttt.log("htop is active")
  end
end)
```

**Key events** (require `keybindings` permission):

| Event       | Description                                    |
|-------------|------------------------------------------------|
| `key.press` | A key was pressed while the editor has focus.  |

`key.press` is the hook for modal editing: it lets a plugin own the keyboard. The callback receives an event table and its return value decides what happens to the key.

| Field  | Type   | Description                                                                 |
|--------|--------|-----------------------------------------------------------------------------|
| `type` | string | Always `"key"`.                                                             |
| `key`  | string | For printable keys, the character itself (`"j"`, `":"`). Otherwise the key name (`"Enter"`, `"Escape"`, `"Ctrl-D"`). |
| `rune` | string | The character, present only for printable keys.                             |
| `mod`  | string | Active modifiers joined by `+` (`"ctrl"`, `"ctrl+shift"`, `"alt"`). Absent when there are none. |

**Returning `true` consumes the key** — the editor never sees it. Returning `false` (or nothing) lets it through to normal handling.

Note that control keys set **both** fields: `ctrl+d` arrives as `{ key = "Ctrl-D", mod = "ctrl" }`. Match on `key`, and check `mod` only when you need to distinguish (for example `"j"` from `alt+j`).

In `super` and `control+super` keyboard modes, Super+D produces the same Ctrl-D event. This conversion also applies to panel `on_event` and command-line `on_key` callbacks; see [Focus and Keyboard Navigation](#focus-and-keyboard-navigation) for the modifier rules.

```lua
local events = require("ttt.events")

events.on("key.press", function(ev)
  if ev.key == "u" and not ev.mod then
    ttt.exec_command("editor.undo")
    return true    -- consumed
  end
  if ev.key == "Ctrl-D" then
    ttt.exec_command("editor.deleteLine")
    return true
  end
  return false     -- passed through
end)
```

`key.press` fires only when the editor itself has focus, and it is bypassed entirely while an overlay is open — a dialog, the command palette, or `ttt.command_line`. Force keys (such as the terminal toggle) and any chord already in flight also outrank it, so a plugin can never trap the user.

**Command events** (require `events.command` permission):

| Event              | Description                                  |
|--------------------|----------------------------------------------|
| `command.execute` | A registered command finished executing.    |

The callback receives a table containing `id` (the resolved command ID), `source` (`"key"`, `"palette"`, `"menu"`, `"plugin"`, `"script"`, or `"internal"`), and `binding` (the registered display shortcut, or `""` when unbound). It does not include command arguments, raw key text, or file information.

```lua
events.on("command.execute", function(ev)
  ttt.log(ev.source .. ": " .. ev.id .. " (" .. ev.binding .. ")")
end)
```

**Example:**

```lua
local events = require("ttt.events")

events.on("file.save", function(path)
  -- auto-format or run linter after save
end)

events.on("file.open", function(path)
  -- load file-specific config
end)

events.on("cursor.change", function(path)
  -- update status display
  panel:redraw()
end)
```

Registering an unknown event name raises a Lua error.

### `ttt.settings` Module

The `ttt.settings` module provides scoped read/write access to editor settings. Requires the `settings` permission and `settings_keys` to specify which keys the plugin can access.

```lua
local settings = require("ttt.settings")
```

#### `settings.get(key)`

Read a setting value. Returns the value (string, number, boolean, or table depending on the setting), or `nil` if not set.

```lua
local formatter = settings.get("formatters.go")  -- "gofmt" or nil
local debounce = settings.get("autocomplete.debounce")  -- 150
```

#### `settings.set_default(key, value)`

To install a debugger configuration, declare the exact key (for example, `debug.adapters.gdb`) in `settings_keys` and call `settings.set_default` from `on_install`. The approval dialog identifies this as installing a debugger command. Uninstall preserves entries the user has edited.

Call this during `ttt.on_install` to supply an absent user setting. It uses the same scoped settings permission as `settings.set`. Existing entries are preserved. On uninstall, the host removes each default it wrote only if the current value still matches the installed value. Cleanup also works for disabled plugins and after restarting ttt.

```lua
ttt.on_install(function()
  settings.set_default("formatters.go", "gofmt")
end)
```

#### `settings.set(key, value)`

Write a setting value. Persists to `settings.json` immediately. Any JSON-serializable value is accepted (string, number, boolean, table). Setting a key to `nil` deletes it.

```lua
settings.set("formatters.go", "gofmt")
settings.set("formatters.go", nil)  -- removes the key
```

**Key format:** Settings keys use dot notation (`group.name`, e.g. `formatters.go`, `lsp.servers.gopls`). Intermediate objects are created as needed when setting nested keys.

**Permission scoping:** The `settings_keys` manifest field controls which keys a plugin can access:

- `"formatters.*"` — wildcard, allows all keys under `formatters.`
- `"formatters.go"` — exact match, only allows `formatters.go`

```json
{
  "permissions": {
    "settings": true,
    "settings_keys": ["formatters.*"]
  }
}
```

**Example — formatter plugin:**

```lua
local settings = require("ttt.settings")
settings.set("formatters.go", "gofmt")
```

### `ttt.storage` Module

Persistent key-value storage private to the plugin. Requires the `storage` permission.

```lua
local storage = require("ttt.storage")

storage.set("bookmarks", { ["/home/me/app/main.go"] = { 12, 40 } })
local marks = storage.get("bookmarks")  -- the stored value, or nil
storage.remove("bookmarks")
local keys = storage.keys()             -- sorted array of key names
```

| Function | Description |
|----------|-------------|
| `storage.get(key)` | Returns the value stored under `key`, or `nil`. |
| `storage.set(key, value)` | Stores `value` under `key`. Setting `nil` removes the key. |
| `storage.remove(key)` | Removes `key`. |
| `storage.keys()` | Returns the stored keys, sorted. |

Values can be anything `ttt.json` can encode: strings, numbers, booleans, and tables of those.

Each plugin's data lives in its own file, `<config dir>/state/plugins/<name>.json`, and no other plugin can read it. Every `set` and `remove` writes to disk right away, so data survives a crash. A plugin can store at most 1 MB; a `set` that would go over the limit raises an error and leaves the stored data unchanged. Uninstalling the plugin deletes its file.

Storage works at load time, so a plugin can restore its state while it initializes.

Several ttt windows can share a plugin's storage. Each `set` re-reads the file if another window changed it, so windows writing different keys keep each other's data, while two writes to the same key keep the last one. Prefer one key per item (for example, one key per file path) over a single key holding everything, so windows don't overwrite each other's changes.

## Styles

Named styles available for both widget and raw cell rendering. Actual colors depend on the user's theme.

| Name       | Typical Usage                  |
|------------|--------------------------------|
| `default`  | Normal text                    |
| `muted`    | Dimmed, secondary text         |
| `border`   | Panel borders, separators      |
| `success`  | Green, positive status         |
| `danger`   | Red, errors                    |
| `warning`  | Yellow, caution                |
| `selected` | Highlighted/selected item      |
| `item`     | List/palette item              |
| `line`     | Line numbers                   |
| `input`    | Input field text               |
| `bold`     | Bold/emphasized text           |
| `italic`   | Italic text                    |
| `code`     | Code/monospace text            |
| `bookmark` | Gutter bookmark icon           |
| `highlight` | Background for decorated lines |
| `highlight_strong` | Background for highlighted text |
| `reverse`  | Reverse video: swaps the text and background colors |
| `hide`     | Conceal text against its background without changing layout |
| `note` | Notes drawn between lines |
| `syntax_comment`   | Syntax: comments       |
| `syntax_string`    | Syntax: string literals |
| `syntax_keyword`   | Syntax: keywords       |
| `syntax_number`    | Syntax: numeric literals |
| `syntax_operator`  | Syntax: operators      |
| `syntax_function`  | Syntax: function names |
| `syntax_type`      | Syntax: type names     |
| `syntax_builtin`   | Syntax: built-in identifiers |
| `syntax_variable`  | Syntax: variables      |
| `syntax_tag`       | Syntax: HTML/XML tags  |
| `syntax_attribute` | Syntax: HTML/XML attributes |
| `syntax_regexp` | Syntax: regular expression literals |
| `syntax_heading` | Syntax: markdown headings |
| `syntax_bold` | Syntax: bold markup |
| `syntax_italic` | Syntax: italic markup |
| `syntax_quote` | Syntax: block quotes |
| `syntax_inserted` | Syntax: inserted lines in diffs |
| `syntax_deleted` | Syntax: deleted lines in diffs |
| `syntax_invalid` | Syntax: invalid or illegal code, as marked by the grammar |
| `syntax_control` | Syntax: control-flow keywords: `if`, `for`, `return` |
| `syntax_storage` | Syntax: declaration keywords and modifiers: `const`, `class`, `public` |
| `syntax_constant` | Syntax: language constants: `true`, `null` |
| `syntax_escape` | Syntax: escape sequences in strings: `\n`, `\t` |
| `syntax_parameter` | Syntax: function parameters |
| `syntax_property` | Syntax: object properties |
| `syntax_self` | Syntax: `this`, `self` |
| `syntax_namespace` | Syntax: namespaces and modules |
| `syntax_decorator` | Syntax: decorators and annotations |
| `syntax_link` | Syntax: links in markup |
| `syntax_code` | Syntax: inline code in markup |
| `syntax_interpolation` | Syntax: template interpolation delimiters: `${` `}` |
| `syntax_selector` | Syntax: CSS, SCSS, and LESS selectors |
| `syntax_readonly_variable` | Syntax: constant and enum member names |

Styles can be passed as a string or a table:

```lua
panel:text(0, 0, "OK", "success")                -- string form
panel:cell(0, 0, "X", { style = "danger" })       -- table form
panel:label({ text = "Note", style = "muted" })   -- in widget config
```

If an unrecognized style name is used, it falls back to `default`.

## Logging

Plugins can write messages to the **OUTPUT** bottom panel using `ttt.log()`. No permission is required.

```lua
local ttt = require("ttt")

-- Single argument defaults to "info" level
ttt.log("plugin loaded successfully")

-- Two arguments: level and message
ttt.log("warn", "config file not found, using defaults")
ttt.log("error", "failed to connect to service")
```

| Level   | Display                          |
|---------|----------------------------------|
| `info`  | Default text color               |
| `warn`  | Warning color (yellow)           |
| `error` | Danger color (red)               |

Messages appear in the OUTPUT panel with a timestamp and source prefix: `15:04:05 [my-plugin] message`. Open the OUTPUT panel via the bottom panel tabs or **Output: Show Panel** from the command palette.

The OUTPUT panel is shared with the editor itself, so your plugin's lines are interleaved with core sources — language servers log as `[lsp:<server>]` and status bar notifications as `[notice]`.

Plugin errors (init failures, render crashes, callback errors) are automatically routed to the OUTPUT panel as error-level messages, so you don't need to wrap everything in `pcall` for visibility.

Use **Output: Clear** from the command palette to clear the OUTPUT panel, and **Output: Copy Selected Line** (or `Ctrl+C` while the panel is focused) to copy a line.

## Error Handling and Debugging

### Render Errors

If your `render` function throws a Lua error, the plugin panel displays the error message in red (`danger` style) instead of the normal content. Render errors are logged without requesting another frame; rendering retries when another event redraws the editor. After 10 plugin errors, ttt disables the plugin, stops calling its render functions, and closes its toast. A panel keeps showing the last error. Fix the error in your Lua file and reload the plugin to recover.

### Callback Errors

If a callback function (`on_select`, `on_click`, etc.) throws an error, it is caught and logged. The error is stored on the plugin's `LastError` field and displayed in the plugin list (accessible via the command palette: **Plugins: List Installed**).

### Debugging Tips

- **Start simple.** Begin with a single `panel:label()` to verify your plugin loads, then add complexity.
- **Use `ttt.log()` for debugging.** Write diagnostic messages to the OUTPUT panel: `ttt.log("value is: " .. tostring(x))`.
- **Check the OUTPUT panel.** Plugin errors automatically appear here. Open it from the bottom panel tabs.
- **Check the plugin list.** Open the command palette and run **Plugins: List Installed** to see status (enabled/disabled/error) and version for each plugin.
- **Use reload for fast iteration.** Run **Plugins: Reload** from the command palette to reload your plugin without restarting ttt.
- **Watch stderr.** Run ttt from a terminal to see error logs: `ttt 2>plugin-errors.log`.

## Permissions Reference

Permissions are declared in the manifest's `permissions` object. Boolean permissions are set to `true`; array permissions list specific values.

| Permission       | Type     | Gates                                             |
|------------------|----------|---------------------------------------------------|
| `panel.sidebar`  | boolean  | Register a sidebar panel.                         |
| `panel.bottom`   | boolean  | Register a bottom panel.                          |
| `panel.drawer`   | boolean  | Open drawer panels via `ttt.open_drawer()`.         |
| `panel.editor`   | boolean  | Open editor tabs via `ttt.open_tab()`.              |
| `commands`       | boolean  | Register commands in the command palette.         |
| `keybindings`    | boolean  | Bind keyboard shortcuts.                          |
| `editor.read`    | boolean  | Read the contents of editor buffers (`ttt.editor` read functions). |
| `editor.write`   | boolean  | Modify editor buffers (`ttt.editor` write functions). |
| `editor.diagnostics` | boolean | Publish editor diagnostics/squiggles via `ttt.diagnostics`. |
| `editor.bookmarks` | boolean | Manage gutter bookmarks via `ttt.bookmarks`, and listen for the `bookmark.change` and `gutter.click` events. |
| `editor.decorations` | boolean | Tint lines and highlight text via `ttt.decorations`. |
| `editor.file_handlers` | boolean | Present binary file types in editor tabs via `file_handlers` in `ttt.register()`. |
| `fs.read`        | boolean \| string[] | Read files and list directories (`ttt.fs` read functions). `true` allows the workspace; an array lists the allowed paths. See [Path scoping](#path-scoping). |
| `fs.write`       | boolean \| string[] | Write files (`ttt.fs.write`). Scoped like `fs.read`. |
| `system.exec`    | string[] | Execute specific system commands. List each allowed binary name. Other copies of a listed binary need [`sys.request_exec`](#sysrequest_execpath-callback). |
| `system.env`     | boolean  | Read environment variables (`ttt.system.env`).    |
| `terminal.control` | boolean | Spawn terminal tabs, send text, focus tabs, and close tabs (`ttt.terminal`). Not constrained by `system.exec` or `fs.*`. |
| `terminal.read`  | boolean  | Read raw PTY output and visible screen text, and list open terminals (`ttt.terminal`). Accesses any tab, including user tabs. |
| `terminal.palette` | boolean | Request and read captured terminal color values (`ttt.terminal.request_palette`, `ttt.terminal.palette`); does not grant access to terminal tabs or PTY output. |
| `network.rpc`    | string[] | Open RPC connections to the listed endpoints (`ttt.rpc`). See [RPC endpoint scoping](#rpc-endpoint-scoping). |
| `network.http`   | boolean \| string[] | Make outbound HTTP requests (`ttt.net`). `true` allows any destination, local services included; an array (`["api.github.com", "127.0.0.1:4250"]`) restricts requests to those hosts or IPs, each with an optional port. See [Network host scoping](#network-host-scoping). |
| `events.file`    | boolean  | Listen for file events: `file.open`, `file.close`, `file.save`. |
| `events.editor`  | boolean  | Listen for editor events: `editor.change`, `cursor.change`, `tab.change`, `terminal.change`. |
| `events.command` | boolean  | Listen for command execution events: `command.execute`. |
| `settings`       | boolean  | Read/write editor settings (`ttt.settings`).      |
| `settings_keys`  | string[] | Allowed settings key patterns. Use `group.*` for prefix match or exact key. |
| `storage`        | boolean  | Persist private plugin data (`ttt.storage`).      |
| `clipboard.read` | boolean  | Read the system clipboard (`ttt.clipboard_read`). |
| `input`          | boolean  | Simulate mouse and keyboard input (`ttt.click`, `ttt.drag`, `ttt.key`, `ttt.type`). |
| `screen.read`    | boolean  | Capture the rendered screen (`ttt.screenshot`) and, with `editor.read` and `terminal.read`, the editor state (`ttt.debug`). |

**Example with multiple permissions:**

```json
{
  "name": "docker-manager",
  "description": "Manage Docker containers, images and volumes",
  "version": "0.1.0",
  "author": "eugenioenko",
  "entry": "init.lua",
  "permissions": {
    "panel.sidebar": true,
    "commands": true,
    "keybindings": true,
    "system.exec": ["docker"]
  }
}
```

**How permissions work at runtime:** If a permission is not granted, the corresponding functions are simply not available on the module. For example, without `editor.read`, the `ttt.editor` module will not have `buffer_text`, `cursor`, etc. Calling a function that requires a non-granted permission raises a Lua error.

## Lua Sandbox

Plugins run in a sandboxed Lua 5.1 environment. Only safe standard library modules are available:

| Module      | Available | Notes                        |
|-------------|-----------|------------------------------|
| `base`      | yes       | `type`, `tostring`, `tonumber`, `pairs`, `ipairs`, `select`, `unpack`, `error`, `pcall`, `xpcall`, `assert`, `rawequal`, `setmetatable`, `getmetatable` |
| `string`    | yes       | Full string library (`format`, `find`, `gsub`, `match`, `sub`, `rep`, `upper`, `lower`, `byte`, `char`, `len`, `reverse`) |
| `table`     | yes       | Full table library (`insert`, `remove`, `sort`, `concat`, `maxn`) |
| `math`      | yes       | Full math library (`floor`, `ceil`, `sqrt`, `sin`, `cos`, `random`, `pi`, etc.) |
| `coroutine` | yes       | Full coroutine library (`create`, `resume`, `yield`, `status`, `wrap`) |
| `os`        | partial   | Safe subset only: `os.time()`, `os.clock()`, `os.date()`. Dangerous functions (`execute`, `remove`, `rename`, `exit`) are not available. |
| `crypto`    | yes       | `crypto.random_bytes(n)` returns `n` cryptographically secure random bytes as a hex string (max 1024). `crypto.uuid()` returns a random UUID v4. |
| `io`        | **no**    | Blocked entirely. Use `ttt.fs` instead. |
| `debug`     | **no**    | Not loaded.                  |

### `os` Module (safe subset)

| Function     | Returns | Description |
|--------------|---------|-------------|
| `os.time()`  | number  | Current Unix timestamp (seconds since epoch). |
| `os.clock()` | number  | Seconds elapsed since the editor started (wall-clock, fractional). |
| `os.date([format])` | string | Format current time. Supports `%Y`, `%m`, `%d`, `%H`, `%M`, `%S`, `%c`, `%A`, `%a`, `%B`, `%b`, `%p`, `%I`, `%Z`, `%%`. Default format is `%c`. |

```lua
local now = os.time()           -- 1719532800
local elapsed = os.clock()      -- 12.345
local date = os.date("%Y-%m-%d") -- "2026-06-28"
```

### `crypto` Module

| Function | Returns | Description |
|----------|---------|-------------|
| `crypto.random_bytes(n)` | string | `n` cryptographically secure random bytes as a hex string. `n` must be 1–1024. |
| `crypto.uuid()` | string | Random UUID v4 (e.g. `"550e8400-e29b-41d4-a716-446655440000"`). |
| `crypto.base64_encode(s)` | string | Standard base64 of the string `s`. |
| `crypto.base64_decode(s)` | string, or `nil` and an error | Decodes standard base64, padded or not. Surrounding whitespace is ignored. |

```lua
local bytes = crypto.random_bytes(16)  -- "a1b2c3d4e5f6..."  (32 hex chars)
local id = crypto.uuid()               -- "550e8400-e29b-41d4-a716-446655440000"
```

**Removed globals:** `dofile`, `loadfile`, `load`, `loadstring`, `getfenv`, `setfenv`, `rawset`, `rawget`, `print` are removed from the sandbox.

**Module loading:** `require()` only allows these modules:

| Module         | Description                    |
|----------------|--------------------------------|
| `ttt`          | Core module: `register`, `log`, `confirm`, `show_info`, `notify`, `set_status_item`, `remove_status_item`, `exec_command`, `list_commands`, `open_drawer`, `close_drawer`, `show_panel`, `focus_panel`, `open_tab`, `focus_tab`, `close_tab`, `open_dialog`, `close_dialog`, `open_changes`, `refresh_changes`, `open_file`, `plugin_dir`, `platform`, `arch`, `version`, `set_timeout`, `set_interval`, `clear_timeout`, `clear_interval`, `debounce`, `on_install`, `on_uninstall`, `markdown`, `screenshot`, `debug`, `click`, `drag`, `quit` |
| `ttt.json`     | JSON encode/decode             |
| `ttt.regex`    | RE2 regular expressions        |
| `ttt.text`     | Text width in terminal columns |
| `ttt.editor`   | Editor buffer read/write       |
| `ttt.diagnostics` | Publish editor diagnostics (squiggles) |
| `ttt.bookmarks` | Manage gutter bookmarks        |
| `ttt.fs`       | Filesystem access              |
| `ttt.system`   | Command execution, env vars    |
| `ttt.net`      | HTTP requests                  |
| `ttt.events`   | Event listeners                |
| `ttt.settings` | Read/write editor settings     |
| `ttt.storage`  | Persistent plugin data         |
| `ttt.terminal` | Control and inspect terminal tabs |

Any other module name passed to `require()` raises an error.

## Managing Plugins

### Plugins Panel

Open the **Plugins** tab in the sidebar (`Plugins: Show Panel` from the command palette) to see installed and available plugins. The panel has two sections:

- **INSTALLED** -- Lists all installed plugins with their status and version. Action buttons let you update or remove plugins.
- **AVAILABLE** -- Fetched from the vetted plugin registry. Click to install.

### Installing

**From the command palette:**

1. Run **Plugins: Install from URL**
2. Enter a git repository URL (e.g. `https://github.com/author/ttt-docker`)
3. The plugin is cloned into `~/.config/ttt/plugins/<name>/`
4. An approval dialog shows the requested permissions
5. Click **Allow** to load the plugin immediately

**Manual installation:**

Copy or clone the plugin directory into `~/.config/ttt/plugins/`:

```sh
git clone https://github.com/author/ttt-my-plugin ~/.config/ttt/plugins/my-plugin
```

Restart ttt. If the plugin is new, you'll see an approval dialog.

### Plugin List

Open the command palette and run **Plugins: List Installed** to see all installed plugins with their status and version.

### Updating

Run **Plugins: Update** from the command palette and select a plugin. This runs `git pull` in the plugin directory. If the updated manifest requests new permissions, the plugin is disabled and you'll be prompted to re-approve.

### Removing

Run **Plugins: Uninstall** from the command palette and select a plugin. This removes the plugin directory and its registry entry.

Manual removal:

```sh
rm -rf ~/.config/ttt/plugins/my-plugin
```

### Enabling / Disabling

In the **Plugins** panel, open a plugin's row menu and choose **Enable** or **Disable** to toggle it without removing it. Disabled plugins retain their permissions in the registry.

## Examples

### File Tree Browser

A sidebar panel that shows a static file tree:

`plugin.ttt.json`:
```json
{
  "name": "file-tree",
  "entry": "init.lua",
  "permissions": { "panel.sidebar": true }
}
```

`init.lua`:
```lua
local ttt = require("ttt")

local tree = {
  {
    id = "src", label = "src/", icon = ">", expandable = true, expanded = true,
    children = {
      { id = "src/main.go", label = "main.go", icon = " " },
      { id = "src/server.go", label = "server.go", icon = " " },
      {
        id = "src/handlers", label = "handlers/", icon = ">", expandable = true,
        children = {
          { id = "src/handlers/auth.go", label = "auth.go", icon = " " },
          { id = "src/handlers/api.go", label = "api.go", icon = " " },
        },
      },
    },
  },
  { id = "go.mod", label = "go.mod", icon = " ", muted = true },
  { id = "README.md", label = "README.md", icon = " ", muted = true },
}

local selected_file = nil

ttt.register({
  sidebar = {
    title = "Files",
    render = function(panel)
      if selected_file then
        panel:label({ text = "Selected: " .. selected_file, style = "muted" })
      end
      panel:tree({
        items = tree,
        indent = 2,
        on_select = function(node)
          selected_file = node.label
          panel:redraw()
        end,
      })
    end,
  },
})
```

### Search Panel with Input

A bottom panel with a search input and results list:

`plugin.ttt.json`:
```json
{
  "name": "search-panel",
  "entry": "init.lua",
  "permissions": { "panel.bottom": true }
}
```

`init.lua`:
```lua
local ttt = require("ttt")

local results = {}
local query = ""

local function do_search(text)
  query = text
  results = {}
  if #text > 0 then
    for i = 1, 5 do
      table.insert(results, {
        id = tostring(i),
        label = "Result " .. i .. " for '" .. text .. "'",
        badge = "line " .. (i * 10),
      })
    end
  end
end

ttt.register({
  bottom = {
    title = "Search",
    render = function(panel)
      panel:input({
        placeholder = "Search...",
        prefix = "# ",
        on_change = function(text)
          do_search(text)
          panel:redraw()
        end,
        on_submit = function(text)
          do_search(text)
          panel:redraw()
        end,
      })
      if #results > 0 then
        panel:label({ text = #results .. " results for '" .. query .. "'", style = "muted" })
        panel:list({
          items = results,
          on_select = function(node)
            -- open the file at the matching line
          end,
        })
      elseif #query > 0 then
        panel:label({ text = "No results", style = "warning" })
      end
    end,
  },
})
```

### Context Menu with Tree

A sidebar panel demonstrating context menus on tree items:

```json
{
  "name": "context-menu-demo",
  "entry": "init.lua",
  "permissions": { "panel.sidebar": true }
}
```

```lua
local ttt = require("ttt")

local items = {
  { id = "item1", label = "First item" },
  { id = "item2", label = "Second item" },
  { id = "item3", label = "Third item" },
}

ttt.register({
  sidebar = {
    title = "Context Menu",
    render = function(panel)
      panel:list({
        items = items,
        on_select = function(node)
          ttt.log("Selected: " .. node.label)
        end,
        on_command = function(command, node)
          if command == "delete" then
            ttt.confirm("Delete '" .. node.label .. "'?", function()
              for i, item in ipairs(items) do
                if item.id == node.id then
                  table.remove(items, i)
                  break
                end
              end
              panel:redraw()
            end)
          elseif command == "rename" then
            ttt.log("Rename " .. node.label)
          end
        end,
        node_menu = {
          { label = "Rename", command = "rename" },
          { separator = true },
          { label = "Delete", command = "delete" },
        },
      })
    end,
  },
})
```

### Layout with VStack and Box

Demonstrates using VStack and Box for structured layouts:

```json
{
  "name": "layout-demo",
  "entry": "init.lua",
  "permissions": { "panel.sidebar": true }
}
```

```lua
local ttt = require("ttt")

local containers = {
  { id = "web", label = "web-app", badge = "nginx:latest" },
  { id = "db", label = "postgres", badge = "postgres:15" },
}

ttt.register({
  sidebar = {
    title = "Layout",
    render = function(panel)
      -- Section 1: Containers
      panel:vstack({
        render = function(p)
          p:label({ text = "Containers", badge = tostring(#containers), padding_left = 1 })
          p:box({
            border = true,
            render = function(bp)
              bp:list({
                items = containers,
                on_select = function(node)
                  ttt.log("Selected: " .. node.label)
                end,
              })
            end,
          })
        end,
      })

      -- Section 2: Info
      panel:vstack({
        render = function(p)
          p:label({ text = "Details", padding_left = 1, margin_top = 1 })
          p:box({
            border = true,
            render = function(bp)
              bp:keyvalue({
                { key = "Status", value = "Running" },
                { key = "Uptime", value = "2h 30m" },
              })
            end,
          })
        end,
      })
    end,
  },
})
```

### Raw Cell Drawing

A sidebar panel using only the raw cell API. (For an actual progress bar, prefer the built-in [`panel:progress`](#progress) widget — this example just demonstrates raw drawing.)

```json
{
  "name": "progress",
  "entry": "init.lua",
  "permissions": { "panel.sidebar": true }
}
```

```lua
local ttt = require("ttt")

local progress = 0.65  -- 65%

ttt.register({
  sidebar = {
    title = "Progress",
    render = function(panel)
      local w, h = panel:size()

      panel:text(0, 0, "Build Progress", "muted")

      local bar_w = w - 2
      local filled = math.floor(bar_w * progress)

      for x = 0, bar_w - 1 do
        if x < filled then
          panel:cell(x + 1, 2, "#", "success")
        else
          panel:cell(x + 1, 2, ".", "muted")
        end
      end

      local pct = math.floor(progress * 100) .. "%"
      panel:text(1, 4, pct, "default")
    end,
  },
})
```

### Git Status Panel (Editor + System + Events)

A sidebar panel that shows `git status` output and refreshes on file save:

`plugin.ttt.json`:
```json
{
  "name": "git-status",
  "entry": "init.lua",
  "version": "0.1.0",
  "permissions": {
    "panel.sidebar": true,
    "system.exec": ["git"],
    "events.file": true
  }
}
```

`init.lua`:
```lua
local ttt = require("ttt")
local sys = require("ttt.system")
local events = require("ttt.events")

local files = {}
local error_msg = nil

local function refresh(panel)
  local result = sys.exec("git", {"status", "--porcelain"})
  if result.exit_code ~= 0 then
    error_msg = result.stderr
    files = {}
  else
    error_msg = nil
    files = {}
    for line in result.stdout:gmatch("[^\n]+") do
      local status = line:sub(1, 2):match("%S+") or "?"
      local path = line:sub(4)
      table.insert(files, {
        id = path,
        label = path,
        badge = status,
        muted = status == "?",
      })
    end
  end
  if panel then panel:redraw() end
end

ttt.register({
  sidebar = {
    title = "Git",
    render = function(panel)
      if error_msg then
        panel:label({ text = error_msg, style = "danger" })
        return
      end
      if #files == 0 then
        panel:label({ text = "Working tree clean", style = "muted" })
        return
      end
      panel:label({ text = #files .. " changed files", style = "muted" })
      panel:list({
        items = files,
        on_select = function(node)
          -- could open the file here with editor API
        end,
      })
      panel:button({
        label = "&Refresh",
        on_click = function()
          refresh(panel)
        end,
      })
    end,
  },
})

-- Refresh on startup
refresh(nil)

-- Auto-refresh after file saves
events.on("file.save", function(path)
  sys.exec_async("git", {"status", "--porcelain"}, function(result)
    if result.exit_code == 0 then
      error_msg = nil
      files = {}
      for line in result.stdout:gmatch("[^\n]+") do
        local status = line:sub(1, 2):match("%S+") or "?"
        local fpath = line:sub(4)
        table.insert(files, {
          id = fpath,
          label = fpath,
          badge = status,
          muted = status == "?",
        })
      end
    end
  end)
end)
```

### Diagnostics (Linter)

A minimal linter: it flags a few words, shows them as squiggles in the editor
and in the **Diagnostics** panel, and offers a right-click fix. It re-scans the
active file whenever it changes — including tab switches and files opened from
the CLI, via the `tab.change` event.

Manifest permissions:

```json
"permissions": {
  "editor.read": true,
  "editor.write": true,
  "editor.diagnostics": true,
  "events.editor": true
}
```

```lua
local editor = require("ttt.editor")
local diag = require("ttt.diagnostics")
local events = require("ttt.events")

-- word -> preferred replacement
local RULES = { utilise = "use", recieve = "receive", teh = "the" }

local function scan()
  local path = editor.file_path()
  if path == "" then return end
  local items = {}
  for i, line in ipairs(editor.buffer_lines()) do
    local init = 1
    while true do
      local s, e, word = string.find(line, "(%a+)", init)
      if not s then break end
      local fix = RULES[string.lower(word)]
      if fix then
        items[#items + 1] = {
          line = i,
          col = editor.byte_to_col(line, s),         -- byte offset -> rune column
          end_line = i,
          end_col = editor.byte_to_col(line, e + 1),
          severity = "warning",
          style = "warning",                          -- squiggle colour
          message = "Prefer '" .. fix .. "'",
          source = "my-linter",
        }
      end
      init = e + 1
    end
  end
  diag.publish(path, items)   -- replaces this plugin's diagnostics for the file
end

-- Right-click a flagged word to fix it.
editor.register_context_menu(function(line, col, word)
  local fix = RULES[string.lower(word or "")]
  if not fix then return {} end
  return {
    { label = "Replace with '" .. fix .. "'", on_select = function()
        local text = editor.buffer_lines()[line] or ""
        local init = 1
        while true do
          local s, e = string.find(text, "(%a+)", init)
          if not s then break end
          local sc, ec = editor.byte_to_col(text, s), editor.byte_to_col(text, e + 1)
          if col >= sc and col < ec then
            editor.replace(line, sc, line, ec, fix)   -- single undo
            scan()
            return
          end
          init = e + 1
        end
    end },
  }
end)

events.on("editor.change", scan)   -- re-scan on every edit
events.on("tab.change", scan)      -- re-scan when the active file changes
scan()                             -- initial scan
```

Diagnostics you publish coexist with the language server's, show up in the
**Diagnostics** panel, and are cleared automatically when your plugin is
disabled, reloaded, or uninstalled. Remember that `col`/`end_col` are **rune
columns** — always convert byte offsets from `string.find` with
`editor.byte_to_col`, or squiggles drift on lines with multi-byte characters.

### Reference Plugin

For a complete, production-quality example, see the [Docker Manager plugin](https://github.com/eugenioenko/ttt-plugins/tree/main/docker-manager) in the community plugins repository. It demonstrates:

- Sidebar panel with multiple sections using VStack and Box
- Header actions menu with `actions` and `on_action`
- Async system commands with `exec_async`
- Context menus on list items with `node_menu` and `on_command`
- Confirmation dialogs with `ttt.confirm`
- Command palette commands and keybindings
- Reactive state management with `panel:redraw()`
- Fallback key handling with `on_event`
