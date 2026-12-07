---
title: Plugins
description: Install, manage, and configure plugins in TTT.
---

TTT supports Lua plugins that add panels, commands, and keybindings to the editor. Plugins run in a sandboxed Lua VM with a permission system — no plugin can access your filesystem, run commands, or make network requests without your explicit approval.

## Vim Mode

If you prefer modal editing, the [Vim Mode](https://github.com/eugenioenko/ttt-vim) plugin adds a Vim compatibility layer on top of TTT: Normal, Insert and Visual modes, the operator/motion/text-object grammar, registers, marks, macros, dot-repeat, a `:` command line and `/` search. It is a single Lua plugin written against the public plugin API (key interception, status bar segments, multi cursor, undo grouping).

Because it depends on plugin API additions from ttt 1.1.0 (the key interceptor's precedence over Escape, needed to leave Insert mode, and the command-line API for `:` and `/`), it requires ttt 1.1.0 or newer. Its manifest declares `api: 2`, so an older editor declines to load it instead of running it half-broken.

Install it from the **Plugins** sidebar tab by searching for "vim", or run **Plugins: Install from URL** with `https://github.com/eugenioenko/ttt-vim`. Once loaded it starts in Normal mode and shows the current mode in the status bar.

## Language Packs

Language packs translate TTT's menus, commands, settings, and dialogs. Open **Settings → Languages** to download a pack, choose **Use language**, then restart TTT. See [Languages](/guides/languages/) for available packs and update behavior.

## Installing Plugins

### From the Plugins Panel

1. Open the sidebar and click the **Plugins** tab (or run **Plugins: Show Panel** from the command palette)
2. Browse or search available plugins in the top section
3. Click a plugin to see its details, then click **Install**
4. An approval dialog shows the requested permissions — click **Allow** to load the plugin

### From URL

1. Open the command palette (**Ctrl+P**) and run **Plugins: Install from URL**
2. Enter a git repository URL (e.g. `https://github.com/eugenioenko/ttt-plugins`)
3. The plugin is cloned and an approval dialog appears

### Manual Installation

Clone or copy the plugin directory into `~/.config/ttt/plugins/`:

```sh
git clone https://github.com/author/my-plugin ~/.config/ttt/plugins/my-plugin
```

Restart TTT. If the plugin is new, you'll see an approval dialog.

## Managing Plugins

### Plugins Panel

The **Plugins** sidebar tab has three separate sections, each with its own scrollable list:

- **Search** — browse available plugins from the community registry, including featured plugins, or type a query to filter them. An empty query shows all available plugins.
- **Featured** — a small selection curated by the ttt maintainers. This list stays visible while you search. Click a plugin to view its details or install it; featured plugins also show a Featured label in their details.
- **Installed** — your installed plugins with status icons. Click to toggle enabled/disabled. Action buttons for update (↑) and uninstall (×).

Installed plugins are omitted from Search and Featured; use the Installed section to open their details or manage them.

The **⋮** menu in the Plugins panel header provides:

- **Install from URL** — install a plugin from a git repository
- **Refresh** — refresh the list of available plugins from the registry
- **Help** — information about the plugin system

### Enabling / Disabling

Click an installed plugin in the Plugins panel to toggle it. A green **●** means enabled, an empty **○** means disabled. The state persists across restarts. Disabled plugins retain their permissions and can be re-enabled without re-approval.

### Updating

Click the **↑** button next to an installed plugin, or run **Plugins: Update** from the command palette. TTT prepares the update in a temporary directory and asks for approval if the new version requests additional permissions.

- **Standalone Git clone.** TTT copies the checkout, including local changes, and pulls into that copy. If it detects changes to the installed checkout while preparing the update, it asks you to retry. To recover edits saved through an old open file, look in `plugins.backups/<plugin>/previous` under your TTT configuration directory. If your plugins directory is a symbolic link, the backup is beside its target, with `.backups` appended to the target directory name. TTT keeps this copy until the next successful update. If archiving was interrupted, check the adjacent `pending` directory for the latest copy.
- **Plugin from a repository subdirectory.** TTT replaces the installed directory with a fresh copy of that subdirectory. Save your local changes elsewhere before updating.
- **Linked Git worktree or shared Git storage.** Update the checkout directly with Git and restart TTT. TTT asks you to approve additional permissions when it loads the updated plugin. For a disabled plugin, this happens the next time you enable it.

After a power loss or forced exit, you may find a `.ttt-plugin-update-*` directory under `plugins/`, or a `.retired-*` directory inside a plugin's backup directory. Close all TTT instances and check these copies for files you need before removing them. A `previous` directory inside a staging folder can contain the original files from a failed rollback.

### Uninstalling

Click the **×** button next to an installed plugin, or run **Plugins: Uninstall** from the command palette. This removes the plugin directory and its registry entry.

### Reloading

Run **Plugins: Reload** from the command palette to reload a plugin without restarting TTT. This is useful during plugin development — edit your Lua file, reload, and see the changes immediately.

## Plugin Locations

Plugins can live in three locations:

- **User:** `~/.config/ttt/plugins/<plugin-name>/` — available in all sessions for that user
- **Workspace-local:** `<workspace-root>/plugins/<plugin-name>/` — scoped to a specific project

- **System:** `<plugins.systemDir>/<plugin-name>/` — shared across users, when configured

For duplicate names, the order is user, workspace, then system. The first copy wins, including when that plugin is disabled for the user.

### System-wide Installation and Approval

Set an absolute directory in `settings.json`, then restart TTT:

```json
{
  "plugins": {
    "systemDir": "/usr/share/ttt/plugins"
  }
}
```

The default is empty, so system discovery is opt-in. Missing or unreadable configured directories, invalid manifests, and invalid shared approval files produce a status message and an entry in Output.

Administrators can approve shared plugins once so users do not see permission prompts:

1. Start TTT with a separate staging configuration, for example `TTT_CONFIG_DIR=/path/to/staging ttt`.
2. Install the intended plugins there and approve their permissions through the normal dialogs.
3. Deploy the contents of `/path/to/staging/plugins/` to the system plugin directory, and copy `/path/to/staging/plugins.ttt.json` into that same system plugin directory.
4. Make the deployed plugins and approval file readable by users and writable only by administrators. Include symlink targets in those protections.

TTT reads this shared registry without modifying it. An enabled admin approval covers only a plugin loaded from the system directory; a same-named user or workspace copy must have its own approval. Without a matching approval, or when permissions expand beyond it, the usual user approval dialog appears. Updating the shared registry allows administrators to approve new permissions for everyone. Shared approval changes take effect when TTT restarts; inherited grants are not copied into personal approvals.

Users can disable and re-enable shared plugins independently. Explicit user approvals remain personal, and plugin storage stays in each user's configuration directory. System plugin updates and removal are managed by the administrator; TTT directs users to disable them instead.

## Permissions

Plugins declare their required permissions in their manifest file. When you install a plugin, TTT shows a dialog listing each permission. Once approved, the permissions are saved and the plugin won't ask again unless it requests new ones.

Available permissions include:

| Permission | Description |
|------------|-------------|
| `panel.sidebar` | Add a panel to the sidebar |
| `panel.bottom` | Add a tab to the bottom panel |
| `panel.drawer` | Open drawer panels |
| `panel.editor` | Open custom editor tabs |
| `commands` | Register commands in the command palette |
| `keybindings` | Bind keyboard shortcuts |
| `editor.read` | Read editor buffer contents |
| `editor.write` | Modify editor buffers |
| `fs.read` | Read files and directories (`true` for the workspace, or a list of allowed paths) |
| `fs.write` | Write files (`true` for the workspace, or a list of allowed paths) |
| `system.exec` | Execute specific system commands |
| `system.env` | Read environment variables |
| `terminal.control` | Spawn terminal tabs, send text to them, close them, and focus them |
| `terminal.read` | Read terminal output (raw tail), visible screen text, and list open terminals |
| `terminal.palette` | Request and read the hosting terminal's color palette without access to terminal output |
| `network.http` | Make HTTP requests (`true` for any destination, local services included, or a list of hosts or IPs with optional ports) |
| `network.rpc` | Open two-way RPC connections to the listed endpoints, so the process there can drive the editor through the plugin |
| `events.file` | Listen for file open/close/save events |
| `events.editor` | Listen for buffer and cursor changes |
| `settings` | Read/write editor settings |
| `settings_keys` | Which settings keys the plugin can access (e.g. `formatters.*`) |
| `storage` | Persist private plugin data |
| `clipboard.read` | Read the system clipboard |
| `input` | Simulate mouse and keyboard input |
| `screen.read` | Read the rendered screen and editor state |

## Disabling the Plugin System

To completely disable the plugin system, add this to your `settings.json`:

```json
{
  "plugins": {
    "enabled": false
  }
}
```

When disabled, no plugins are loaded, the Plugins sidebar tab is hidden, and plugin commands are not registered. The `--plugin` debug flag still works regardless of this setting.

## Available Plugins

Community plugins are maintained in the [ttt-plugins](https://github.com/eugenioenko/ttt-plugins) repository:

| Plugin | Description |
|--------|-------------|
| color-picker | Color picker with hex/RGB swatches |
| docker-manager | Docker container, image, and volume management |
| go-test-runner | Run Go tests and view results |
| http-client | HTTP request client for testing APIs |
| json-viewer | Interactive JSON tree viewer |
| markdown-preview | Markdown preview panel |
| notepad | Persistent scratchpad for quick notes |
| todo-scanner | Scan workspace for TODO/FIXME/HACK/NOTE comments |

## Creating Plugins

See the [Plugin Authoring Guide](/guides/plugin-authoring/) for the full API reference covering the widget system, editor API, filesystem API, system commands, networking, events, and more.

### Adding to the Community Registry

To list your plugin in TTT's built-in plugin browser:

1. Create a git repository for your plugin (or add it to an existing plugins repo with a `path` field)
2. Ensure your plugin has a valid `plugin.ttt.json` manifest
3. Open a pull request to [eugenioenko/ttt](https://github.com/eugenioenko/ttt) adding an entry to `community-plugins.json`:

```json
{
  "name": "my-plugin",
  "author": "your-name",
  "description": "Short description of what it does",
  "repo": "https://github.com/your-name/ttt-my-plugin",
  "version": "0.1.0",
  "tags": ["relevant", "search", "tags"]
}
```

If your plugin lives in a subdirectory of a monorepo, add a `path` field:

```json
{
  "name": "my-plugin",
  "repo": "https://github.com/your-name/ttt-plugins",
  "path": "my-plugin",
  ...
}
```

Registry fields:

| Field | Required | Description |
|-------|----------|-------------|
| `name` | yes | Plugin name (must match the directory name and manifest name) |
| `author` | yes | Author name |
| `description` | yes | Short description shown in the plugin browser |
| `repo` | yes | Git repository URL |
| `version` | no | Current version string |
| `tags` | no | Array of search tags for discoverability |
| `path` | no | Subdirectory path within the repo (for monorepos) |
| `featured` | no | Boolean, default `false`. Maintainer-curated placement in the Featured group of the Plugins tab. Set in the community registry, not the plugin manifest. |
| `community` | no | Boolean, default `true`. Community plugins show a notice on their detail page and approval dialog asking users to review permissions and source. Repos under `github.com/eugenioenko/` never show it. The maintainer sets `false` only for repos they trust; it is ignored for **Plugins: Install from URL**. |
