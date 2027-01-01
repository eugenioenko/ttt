---
title: LSP
description: Language Server Protocol support in TTT.
---

TTT has built-in LSP support for language-aware editing features. Language servers run as external processes and communicate over JSON-RPC 2.0 via stdio.

## Language Tools

Open **View > Language Tools** or **Options > Code Assist > Language Tools**, or run **Language Tools** from the command palette. The **Language Tools** tab lists the language servers, debug adapters, and external formatters TTT knows how to configure. The settings editor has the same list on its **Tooling** tab. To copy text, such as the name of a tool to install, drag across it or double-click a cell to select its full value, then press `Ctrl+C`.

- Check a tool to add it to `lsp.servers`, `debug.adapters`, or `formatters`. TTT then looks for its executable and shows **Installed** or **Not found**. A missing tool stays configured and starts once you install it. Below the count of missing tools, the tab links each one's official install page; click a link to open it in your browser.
- Type in the search field above the table to filter by language, tool name, or type (for example, `python formatter`). Clear it to show all tools. Auto-detect still scans the whole catalog.
- Formatter choices include gofmt, Black, Ruff, clang-format, shfmt, StyLua, and Prettier. Checking one configures its listed language’s extensions; unchecking it removes only commands for that formatter. Settings changes take effect on **Apply**.
- Language Tools selects one primary server per language. Use [additional completion providers](#additional-completion-providers) for extra suggestions and diagnostics.
- **Auto-detect** looks up every tool and configures available tools only where their settings are unconfigured. If multiple formatters claim an extension, the first available catalog choice wins. It never replaces a server, debug adapter, or formatter command you already configured.
- TTT only looks tools up while this list is open, starting with the tools you already checked. A progress bar shows while lookups run. Tools found by an earlier lookup but not checked show as **Available**.
- If a server failed to start because its executable was missing, opening the list after you install it restarts the server.

The commands below install each server.

## Built-in Language Support

When you open a file with a language server available in the catalog but none configured, TTT shows a toast with **Don’t show again** and **Language Tools** actions. **Don’t show again** saves `lsp.notifyAvailability: false` for all setup suggestions. The **×** dismisses only the current toast.

If a configured server's executable is missing (including after uninstalling it), TTT shows a separate warning toast with **Don’t show again** and **Language Tools** actions. This is controlled independently by `lsp.notifyMissingServer` (default `true`); its **Don’t show again** action saves `lsp.notifyMissingServer: false`. Notices appear once per server per session; detecting the executable again resets the missing-server warning so a later removal can be reported. TTT checks when opening a matching file, rather than watching installed binaries. Previously, `lsp.notifyAvailability` controlled the missing-binary notice; use `lsp.notifyMissingServer` to suppress that warning now. Toasts dismiss automatically after 15 seconds.

To disable LSP entirely, set `lsp.enabled` to `false` in your settings:

```json
{
  "lsp": {
    "enabled": false
  }
}
```

### Go {#go}

```sh
go install golang.org/x/tools/gopls@latest
```

### TypeScript / JavaScript {#typescript}

```sh
npm install -g typescript-language-server typescript@6
```

Handles `.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.mts`, `.cjs`, and `.cts` files.

`typescript-language-server` doesn't work with TypeScript 7, which dropped `tsserver`. For TypeScript 7, use its built-in server instead:

```sh
npm install -g typescript@7
```

Then add this to `settings.json`:

```json
{
  "lsp": {
    "servers": {
      "typescript": {
        "command": ["tsc", "--lsp", "--stdio"],
        "languages": {
          ".ts": "typescript",
          ".tsx": "typescriptreact",
          ".js": "javascript",
          ".jsx": "javascriptreact",
          ".mjs": "javascript",
          ".mts": "typescript",
          ".cjs": "javascript",
          ".cts": "typescript"
        }
      }
    }
  }
}
```

### Python {#python}

```sh
pip install pyright
# or
npm install -g pyright
```

### C / C++ {#c}

```sh
# Ubuntu/Debian
sudo apt install clangd

# macOS
brew install llvm

# Arch
sudo pacman -S clang
```

Handles `.c`, `.h`, `.cpp`, `.hpp`, `.cc`, and `.cxx` files.

### C# {#csharp}

```sh
dotnet tool install --global roslyn-language-server --prerelease
```

Install the [.NET SDK](https://dotnet.microsoft.com/download) first, and make sure the .NET tools directory (`~/.dotnet/tools`) is on your `PATH`.

TTT opens the solution (`.sln` or `.slnx`) it finds for your folder, or its `.csproj` projects when there is no single solution. The first results can take a while on a large solution, because the server loads it first.

The server sends telemetry to Microsoft by default. To turn it off, add `"--telemetryLevel", "off"` to its `command` in `settings.json`.

### Vue {#vue}

```sh
npm install -g @vue/language-server@3 typescript-language-server typescript@6
```

For TypeScript in `.vue` files, select **typescript-language-server** on the Vue row in Language Tools. It runs `typescript-language-server` with the plugin bundled inside the npm installation of `@vue/language-server`. Auto-detect prefers this combination for an unconfigured Vue setup. If you previously enabled `vue-language-server`, switch manually. The standalone 3.x server expects a separate tsserver bridge and can leave requests unanswered.

The plugin handles type diagnostics, hover and navigation. Template definitions need Vue's types in the project. This setup does not include the standalone server's HTML and CSS services. If the plugin is installed elsewhere, configure its location explicitly in **settings.json**. Use the absolute path to the package directory containing `node_modules/@vue/typescript-plugin`.

```json
{
  "lsp": {
    "servers": {
      "vue": {
        "command": ["typescript-language-server", "--stdio"],
        "languages": {".vue": "vue"},
        "initializationOptions": {
          "plugins": [{
            "name": "@vue/typescript-plugin",
            "location": "/path/to/@vue/language-server",
            "languages": ["vue"]
          }]
        }
      }
    }
  }
}
```

### Rust {#rust}

```sh
rustup component add rust-analyzer
```

### Lua {#lua}

Install from [LuaLS releases](https://github.com/LuaLS/lua-language-server/releases) or via your package manager:

```sh
# macOS
brew install lua-language-server

# Arch
sudo pacman -S lua-language-server
```

### Svelte {#svelte}

```sh
npm install -g svelte-language-server
```

### CSS / SCSS / Less {#css}

```sh
npm install -g vscode-langservers-extracted
```

Handles `.css`, `.scss`, and `.less` files.

### HTML {#html}

```sh
npm install -g vscode-langservers-extracted
```

### JSON {#json}

```sh
npm install -g vscode-langservers-extracted
```

Handles `.json` and `.jsonc` files.

### YAML {#yaml}

```sh
npm install -g yaml-language-server
```

### Bash {#bash}

```sh
npm install -g bash-language-server
```

Handles `.sh` and `.bash` files.

### Docker {#docker}

```sh
npm install -g dockerfile-language-server-nodejs
```

### Tailwind CSS {#tailwindcss}

```sh
npm install -g @tailwindcss/language-server
```

### Kotlin {#kotlin}

See [kotlin-language-server releases](https://github.com/fwcd/kotlin-language-server/releases).

### Java {#java}

See [Eclipse JDT Language Server](https://github.com/eclipse-jdtls/eclipse.jdt.ls).

### Ruby {#ruby}

```sh
gem install ruby-lsp
```

### Dart {#dart}

Included with the [Dart SDK](https://dart.dev/get-dart):

```sh
dart language-server --protocol=lsp
```

### Elixir {#elixir}

See [elixir-ls releases](https://github.com/elixir-lsp/elixir-ls/releases).

### PHP {#php}

```sh
composer global require phpactor/phpactor
```

### Terraform {#terraform}

```sh
# See https://github.com/hashicorp/terraform-ls
```

Handles `.tf` and `.tfvars` files.

### Markdown {#markdown}

```sh
# See https://github.com/artempyanykh/marksman/releases
```

### Zig {#zig}

```sh
# See https://github.com/zigtools/zls
```

### Haskell {#haskell}

```sh
ghcup install ghc --set recommended
ghcup install hls --set recommended
```

Install [GHCup](https://www.haskell.org/ghcup/) first. HLS needs a matching GHC on your `PATH`.

## Custom Language Servers

Add or override language servers in `~/.config/ttt/settings.json` under the `lsp.servers` key. Each entry maps a server key to a config object with a `command` array:

```json
{
  "lsp": {
    "servers": {
      "ocaml": { "command": ["ocamllsp"] }
    }
  }
}
```

For simple cases, the server key is used as the language ID and files are matched via the syntax highlighter name. No extra configuration is needed.

### Overriding built-in configs

To override a built-in server, use the same key. For example, to use `tsserver` instead of the default `typescript-language-server`:

```json
{
  "lsp": {
    "servers": {
      "typescript": {
        "command": ["tsserver", "--stdio"],
        "languages": {
          ".ts": "typescript",
          ".tsx": "typescriptreact",
          ".js": "javascript",
          ".jsx": "javascriptreact"
        }
      }
    }
  }
}
```

To add file extensions to an existing server, override the full entry with the additional extensions included. For example, to add `.svelte` support to the TypeScript server:

```json
{
  "lsp": {
    "servers": {
      "typescript": {
        "command": ["typescript-language-server", "--stdio"],
        "languages": {
          ".ts": "typescript",
          ".tsx": "typescriptreact",
          ".js": "javascript",
          ".jsx": "javascriptreact",
          ".mjs": "javascript",
          ".svelte": "typescript"
        }
      }
    }
  }
}
```

### The `languages` field

The optional `languages` field is for servers that handle multiple file types requiring different `languageId` values. It maps file extensions to language IDs. Without either language mapping, the server key is used as the language ID and files are matched by their syntax highlighter name.

Matching by highlighter name depends on which grammar highlights the file, and that can change: `.el` files show as `Common Lisp` unless the `lang-emacs-lisp` grammar plugin is installed. List the server's file extensions in `languages` so it starts regardless of the grammar:

```json
{
  "lsp": {
    "servers": {
      "elisp": {
        "command": ["your-elisp-server"],
        "languages": { ".el": "elisp" }
      }
    }
  }
}
```

### Ignoring files: the `ignore` field

A server skips files whose path matches a glob in its `ignore` list: ttt doesn't open them on that server or show its diagnostics for them. Renames and code actions started in other files can still edit them, so references stay in sync. For example, the YAML server doesn't understand Helm templates:

```json
{
  "lsp": {
    "servers": {
      "yaml": {
        "command": ["yaml-language-server", "--stdio"],
        "ignore": ["charts/**", "**/templates/*.{yaml,yml}"]
      }
    }
  }
}
```

The top-level `lsp.ignore` list applies to every server:

```json
{
  "lsp": {
    "ignore": ["**/vendor/**", "**/generated/**"]
  }
}
```

Patterns use `/` on every platform. A pattern that starts with `/` or a drive letter such as `C:/` matches the absolute path; any other pattern matches the path relative to the workspace folder that contains the file, and does nothing for files outside a workspace folder.

| Pattern | Matches |
| --- | --- |
| `*`, `?` | Any characters, or one character, within a folder or file name |
| `**` | Any number of folders, including none |
| `{a,b}` | `a` or `b` |
| `[ab]`, `[!ab]` | One character that is, or isn't, in the set |

Changing a server's `ignore` list restarts that server, and changing `lsp.ignore` restarts all of them. After you add or remove a workspace folder, reopen files that are already open to apply patterns that now match differently.

### Additional completion providers

Keep your primary server configured in Language Tools. To add Tailwind CSS suggestions alongside TypeScript, install both servers and add this entry under `lsp.servers` in `settings.json`.

```json
{
  "tailwind": {
    "command": ["tailwindcss-language-server", "--stdio"],
    "languages": { ".tsx": "typescriptreact", ".jsx": "javascriptreact" },
    "order": 1,
    "rootMarkers": ["tailwind.config.js", "package.json"]
  }
}
```

Every server whose `languages` lists a file's extension attaches to that file, and so does a server whose key matches the file's syntax highlighter name. Each opens the document under its own project root. Servers are ranked by `order` (default `0`, lower first), then by server key. The first server is the primary. All matching servers contribute completions, diagnostics, navigation targets, references, document symbols, hover information and interactive code actions. Without `"order": 1` above, `tailwind` would sort before `typescript` and become the primary for TSX files.

Try **Ctrl+U** inside a TSX `className` string. Results appear as servers respond. For identical labels and insertions, the higher-ranked server wins.

The originating server resolves the selected item. If you keep typing or resolution takes over 500 ms, TTT uses the original item, which may lack extra edits such as an import. The primary handles formatting and workspace edits. **LSP: Show Server Log** lists each server's status.

**Go to Definition**, **Go to Implementation** and **Go to Type Definition** ask all matching servers in parallel. A primary result takes effect immediately. If another server finds a target first, TTT waits up to `lsp.providerGracePeriod` milliseconds (default `100`) for the primary. This global setting applies only to these three commands. Set it to `0` to skip the wait. An empty, unavailable or failed primary ends the wait early.

TTT combines the answers received so far in server order and removes duplicate destinations. A single destination opens directly. For multiple destinations, use Up and Down in the dropdown and press Enter, or click a row. Escape cancels the jump. Late replies never change the list or move the cursor again.

**Find All References** and **Outline** ask every matching server that supports the command. They wait for all replies or a shared 10-second deadline, keeping successful results if another server fails or times out. References appear in server order with each destination listed once. Outline combines symbols with the same name, kind and selection position, keeps their children and sorts siblings in source order.

**Show Hover** displays debugger values and diagnostics first, then adds distinct answers as servers respond. When diagnostics overlap, the most severe one wins. Ties follow source name and then the order sent by that source. The popup keeps the servers in priority order even when a lower-ranked server answers first. Mouse hover uses the same popup after the usual `lsp.hoverDelay`.

**Code Actions** sends each server only its own diagnostics for the selected range. When several servers match, the picker prefixes actions with the server name. The selected server resolves the action and runs its command. TTT checks edit ownership before listing actions and again after resolution. For files with configured providers, only the primary for each edited file can change it. If a command asks TTT to apply an edit that its server does not own, TTT rejects the edit and warns you even if the command reports success. Organize Imports, Fix All and actions on save still use the primary.

**Signature Help** asks one server at a time in priority order. A server must support signature help and recognize the typed character. If it lists no triggers, TTT uses `(` and `,`. When a request fails or returns no usable signature, TTT tries the next eligible server. The first usable signature appears immediately. The navigation grace period has no effect on signature help.

### Inlay hints

Inlay hints are **off by default**: TTT sends no hint requests until you opt in, even if the server advertises support. Enable them for a whole server with `inlayHints`, or choose individual LSP language IDs with `inlayHintsByLanguage`:

```json
{
  "lsp": {
    "servers": {
      "rust": {
        "command": ["rust-analyzer"],
        "inlayHints": true
      },
      "typescript": {
        "command": ["typescript-language-server", "--stdio"],
        "languages": {
          ".ts": "typescript",
          ".tsx": "typescriptreact",
          ".js": "javascript",
          ".jsx": "javascriptreact"
        },
        "inlayHintsByLanguage": {
          "typescript": true,
          "typescriptreact": true
        }
      }
    }
  }
}
```

This enables Rust and TypeScript hints while leaving JavaScript and other languages off. Server entries replace the built-in entry, so preserve its command and extension mappings when customizing one.

Precedence, from highest to lowest:

1. An explicit global `lsp.inlayHints` value (`true` or `false`).
2. The matching server's `inlayHintsByLanguage` entry for the file's LSP language ID.
3. The server's `inlayHints` value.
4. Off.

A language-specific `false` disables hints even if its server has `inlayHints: true`. **Options → Code Assist → Inlay Hints** and **Toggle Inlay Hints** in the command palette show/toggle the active file's effective setting and save an explicit **global** override. Global off immediately clears hints from all files and cancels pending requests; late replies cannot restore them. Existing saved global values keep their meaning.

To return to per-language behavior, remove the top-level `inlayHints` field inside `lsp` from `settings.json` (or set it to `null`), then save the file and run **Reload Settings**. Keep the fields inside `lsp.servers`.

These settings control TTT's requests and display. The server's own hint preferences still determine which annotations it returns.

TTT requests hints for the whole document after the active file settles, so hints appear without scrolling. When the server advertises `resolveProvider`, hovering a hint shows its tooltip (or the tooltip of the label part under the pointer), resolving it on first hover when the tooltip was left out. TTT advertises `tooltip` and `label.tooltip` as resolvable, so a hint keeps its label parts and their tooltips when it is sent back to the server; a part's `location` and `command` are preserved but not used, as hints have no click target. A hint's `textEdits` are not applied, and a server asking for a refresh with `workspace/inlayHint/refresh` re-requests hints for every open file it serves.

### Code lens

Code lenses are **off by default**. Enable them from **Options → Code Assist → Code Lens**, use **Toggle Code Lens** in the command palette, or set `lsp.codeLens` to `true`.

For servers that advertise `codeLensProvider`, TTT requests lenses for the active document after edits settle and when you switch tabs. TTT requests lenses only from the primary server for the document, so secondary servers that advertise `codeLensProvider` do not contribute lenses. To keep both servers enabled, set `order` in each entry under `lsp.servers` so the desired lens provider sorts first; lower values have higher priority.

Lenses on the same line share one horizontal row above it when they fit; otherwise, they wrap onto additional rows. A single title that is too long also wraps onto additional rows rather than being skipped. Click an individual title to run its command. TTT handles `editor.action.showReferences` locally: one location becomes a jump, while multiple locations open the references panel. `roslyn.client.peekReferences` sends a `textDocument/references` request using the document and position in the lens arguments, then shows the returned locations. Other commands are sent through `workspace/executeCommand`. When the server advertises `resolveProvider`, TTT resolves lenses that arrive without a command with `codeLens/resolve` before drawing them.

Commandless lenses and lenses whose line is outside the document are skipped. A server asking for a refresh with `workspace/codeLens/refresh` re-requests lenses for every open file it serves. Turning the feature off clears displayed lenses and stops new requests.

### Semantic tokens

Semantic highlighting is **off by default**. Turn it on in **Settings → LSP → Semantic Highlighting** and select **Apply**, or use **Options → Code Assist → Semantic Highlighting**. The command palette also offers **Toggle Semantic Highlighting**. Changes take effect across open files without restarting.

With semantic highlighting enabled, TTT requests the active document's full token list from servers that advertise `semanticTokensProvider`. It refreshes the list after edits settle and when you switch tabs. The server can identify variables, parameters and properties that the grammar treats as plain text, so TTT can color them by role.

TTT maps identifiers to the active theme's TextMate scopes, in the same order as VS Code. It treats `readonly` variables and properties as constants and uses built-in scopes for `defaultLibrary` types, classes, interfaces, functions, methods and properties. There are two exceptions: built-in variables, such as `console` or Go's `nil`, keep the grammar's color, and decorators use the theme's decorator color if it has one. The grammar keeps control of lexical details such as operators, control keywords, quotes and format verbs. A token type the theme leaves at the plain foreground without a font style, or one TTT does not map, keeps the grammar's color. TTT advertises full-document requests in the `relative` format and asks for standard token types only; it does not request multiline or overlapping tokens.

To enable semantic highlighting for all supported languages in `settings.json`, set `lsp.semanticTokens` to `true`.

```json
{
  "lsp": {
    "semanticTokens": true
  }
}
```

gopls sends semantic tokens only when its `semanticTokens` option is on. Enabling Go in Language Tools adds the option to `settings.json`. If you enabled Go before TTT added it, add it to your existing `go` entry and keep the other fields:

```json
{
  "lsp": {
    "servers": {
      "go": {
        "command": ["gopls"],
        "initializationOptions": { "semanticTokens": true }
      }
    }
  }
}
```

Turning semantic highlighting off clears the colors it added and stops semantic token requests. Tokens are also dropped when a file closes or its server stops, and requested again on the next edit or tab switch. TTT combines repeated `workspace/semanticTokens/refresh` requests from the same server and refreshes all of its open documents after 400 ms of quiet or at most two seconds of continuous requests. If a token request is still running, TTT queues one follow-up for that file. Existing colors stay visible until the replacements arrive. Plain Text mode hides semantic colors while keeping other decorations visible.

#### Mapping a server's own token types

Some servers send token types of their own, such as rust-analyzer's `typeAlias`. TTT maps the common ones for the servers in Language Tools, and leaves the rest to the grammar. Use `semanticTokenTypes` to map more, or to override a default:

```json
{
  "lsp": {
    "servers": {
      "rust": {
        "command": ["rust-analyzer"],
        "semanticTokenTypes": {
          "lifetime": "typeParameter",
          "const": "variable.readonly",
          "namespace": ""
        }
      }
    }
  }
}
```

- The value is a standard identifier type: `namespace`, `type`, `class`, `enum`, `interface`, `struct`, `typeParameter`, `parameter`, `variable`, `property`, `enumMember`, `event`, `function`, `method`, `macro` or `decorator`.
- Add `.readonly` or `.defaultLibrary` to color it as a constant or a built-in.
- An empty value leaves that type to the grammar. This works for standard types too.

With semantic highlighting on, the Output panel lists the types a server announces that have no mapping. The defaults are matched by the name of the server's executable, so a server started through a wrapper such as `npx` needs its own entries.

### Project roots: the `rootMarkers` field

One server per language handles everything you have open, whether you open folders or single files, so it sees unsaved changes in all of it. References and renames across folders also depend on how the projects are set up: Go, for example, needs a `go.work` that lists both modules. The server starts in the first folder, or in the project of the first file, and stays the same when you switch folders. It stops 5 minutes after its last file closes, or when you restart it. A server with a non-empty `rootMarkers` in your settings runs one process per project instead.

| Open | Default | `lsp.shareServers: false` | Non-empty `rootMarkers` |
| --- | --- | --- | --- |
| One folder, any number of projects | 1 server | 1 server | 1 per project |
| Several folders | 1 server | 1 per folder | 1 per project |
| Files without a folder | 1 server | 1 per project | 1 per project |

Set `lsp.shareServers` to `false`, or turn off **Settings → LSP → Share language servers**, when a server handles several folders badly or to keep unrelated projects apart. Two cases to know:

- **TypeScript:** the first folder or project decides the TypeScript version for all of them. If yours use different versions, or only a later one has TypeScript installed, turn sharing off. After switching to a project with another version, restarting the server is enough.
- **Python:** Pyright analyzes each folder or project on its own, so changes and renames in one do not reach the others.

The Roslyn C# server opens one solution, so it always gets its own process per folder.

When you open a file without a folder, TTT searches upward from it for these project markers and uses the directory it finds as the project. If it finds none, the server starts in the file's directory but gets no workspace folder. Set `"rootMarkers": []` to turn this off for a server.

| Executable | Markers in priority order |
| --- | --- |
| `dart` | `pubspec.yaml` |
| `elixir-ls` | `mix.exs` |
| `gopls` | `go.work`, `go.mod` |
| `haskell-language-server-wrapper` | `hie.yaml`, `cabal.project`, `stack.yaml`, `*.cabal` |
| `jdtls` | `settings.gradle`, `settings.gradle.kts`, `pom.xml`, `build.gradle`, `build.gradle.kts` |
| `kotlin-language-server` | `settings.gradle.kts`, `settings.gradle`, `build.gradle.kts`, `build.gradle`, `pom.xml` |
| `lathe-launcher.sh` | `.lathe` |
| `lua-language-server` | `.luarc.json`, `.luarc.jsonc` |
| `phpactor` | `composer.json` |
| `pyright-langserver` | `pyrightconfig.json`, `pyproject.toml` |
| `roslyn-language-server` | `*.slnx`, `*.sln`, `*.csproj` |
| `ruby-lsp` | `Gemfile`, `*.gemspec` |
| `ruff` | `.ruff.toml`, `ruff.toml`, `pyproject.toml` |
| `rust-analyzer` | `Cargo.toml`, `rust-project.json` |
| `svelteserver`, `tsc`, `typescript-language-server` | `tsconfig.json`, `jsconfig.json` |
| `vue-language-server` | `tsconfig.json`, `jsconfig.json`, `package.json` |
| `zls` | `build.zig`, `build.zig.zon` |

Some servers need to start in the project's own directory even when a folder is open, for example when that folder holds several projects. Add `rootMarkers` to replace the built-in list and apply it to open folders too. It lists the files or directories that mark a project root. Glob patterns like `*.sln` work too. TTT walks up from the opened file and starts one server per root it finds:

```json
{
  "lsp": {
    "servers": {
      "go": {
        "command": ["gopls"],
        "languages": { ".go": "go" },
        "rootMarkers": ["go.work", "go.mod"]
      }
    }
  }
}
```

Markers are tried in order. An earlier marker anywhere above the file wins over a later marker in a nearer directory. Here a `go.work` workspace uses one server for all its modules, and a standalone module uses its own `go.mod`. If no marker is found, the server starts in the workspace folder that contains the file.

An open file stays on the server it was opened with. A marker added or removed later applies when the file is reopened, or to all files after **LSP: Server Restart**.

### Server options: `initializationOptions` and `settings`

Many servers take their options in one of two ways: as `initializationOptions` in the `initialize` request, or as `settings` that the client sends with `workspace/didChangeConfiguration` and answers in `workspace/configuration` requests. Each `lsp.servers` entry accepts both fields; their contents are passed to that server as is, so use the shape the server's own documentation describes. Entries without them behave as before.

This turns on parameter-name inlay hints in `typescript-language-server`, which reads them from `settings` (the `preferences` block goes through `initializationOptions`):

```json
{
  "lsp": {
    "servers": {
      "typescript": {
        "command": ["typescript-language-server", "--stdio"],
        "inlayHints": true,
        "languages": {
          ".ts": "typescript",
          ".tsx": "typescriptreact",
          ".js": "javascript",
          ".jsx": "javascriptreact",
          ".mjs": "javascript",
          ".mts": "typescript",
          ".cjs": "javascript",
          ".cts": "typescript"
        },
        "initializationOptions": {
          "preferences": { "includeInlayParameterNameHints": "all" }
        },
        "settings": {
          "typescript": {
            "inlayHints": { "includeInlayParameterNameHints": "all" }
          },
          "javascript": {
            "inlayHints": { "includeInlayParameterNameHints": "all" }
          }
        }
      }
    }
  }
}
```

A `workspace/configuration` request for a section such as `typescript.inlayHints` is answered with that part of `settings`; a section that is not configured is answered with `null`, so the server keeps its own default. Both fields are read when the server starts. After editing `settings.json`, save the file and run **Reload Settings** to apply it and restart affected servers. Saving the file alone does not apply the changes.

`vscode-css-language-server` stops reporting errors when a section is `null`, so without `settings` it gets an empty `css`, `scss` and `less` section. If you write your own `settings` for it, include all three.

The server is started lazily on first use. It shuts down when the editor exits, or five minutes after the last open file it handles in its folder or project closes, which also clears its diagnostics. A server can keep a different grace period with the `idleTimeout` field in milliseconds under `lsp.servers.<name>`, following the same pattern as `initializationTimeout`. Initialization runs in the background without blocking typing. While a server is starting, save-time LSP formatting and code actions are skipped. A failed server stays failed until you explicitly restart it, so each keystroke does not trigger another startup attempt. Run **LSP: Server Restart** from the command palette to restart the server for the current file, for example after it hangs or after installing a dependency it caches. Its diagnostics are cleared and every open file it handles is reopened in the new server.

## Initialization timeout

A server has 30 seconds to answer its `initialize` request; ordinary requests
time out after 10 seconds. Each server can set `initializationTimeout` in
milliseconds to change its own `initialize` timeout; other requests and other
servers are unaffected. Omitted, zero, negative, or unrepresentable durations use
the 30-second default. After editing `settings.json`, run **Reload Settings** to apply
the change and restart affected servers.

For example, give Eclipse JDT LS 60 seconds to initialize a large project:

```json
{
  "lsp": {
    "servers": {
      "java": {
        "command": ["jdtls"],
        "initializationTimeout": 60000
      }
    }
  }
}
```

## Server Status

The language segment on the right of the status bar shows the state of the server for the current file:

| Indicator | Meaning |
|-----------|---------|
| `Go ◉` | Connected and initialized |
| `Go ◌` | Starting, or not launched yet — servers start on first use |
| `Go ⚠` | Failed to start, exited, or the binary is not installed |
| `Go` | No server configured for this language |

Click the segment to open the OUTPUT panel, where each server logs its startup command, its own stderr, initialization failures and unexpected exits under the `lsp:<server>` prefix. That is the place to look when a feature silently does nothing.

You can also run **LSP: Show Server Log** from the command palette. It opens the OUTPUT panel and shows the state of the server for the current file in the status bar: `running`, `starting`, `failed`, `not started` or `not installed`. If no server is configured for the file, it says so and leaves the panel closed.

## Supported Features

| Feature | Keybinding | Description |
|---------|-----------|-------------|
| Autocomplete | Ctrl+Space or Ctrl+U | Trigger completion at cursor position |
| Signature Help | *(automatic)* | Parameter hints on server trigger characters such as `(` and `,` |
| Go to Definition | F12 | Jump to the definition of the symbol under the cursor |
| Go to Implementation | Shift+F12 | Jump to the implementation |
| Go to Type Definition | Ctrl+L T | Jump to the type definition |
| Find References | Ctrl+L R | Find all references (results in bottom panel) |
| Rename Symbol | F2 | Rename across all files in the workspace |
| Hover | Ctrl+K I | Show type information and documentation |
| Format Document | Ctrl+L E | Format the entire document |
| Format Selection | Ctrl+L S | Format the selected range |
| Organize Imports | Ctrl+L O | Organize imports via code action |
| Fix All | Ctrl+L X | Apply all available fixes |
| Server Restart | *(palette only)* | Restart the language server for the current file |
| Show Server Log | *(palette only)* | Open the OUTPUT panel and show the server state for the current file |
| Diagnostics | *(automatic)* | Error/warning squiggles, status bar summary, hover popup |
| Code Lens | *(click)* | Click an action row above a line to run the server's command |

## Auto-Completion

Completions trigger automatically as you type with a configurable debounce (default 150ms). The completion list filters live as you continue typing, and supports `completionItem/resolve` for additional details and auto-imports.

**Ctrl+Space** (or **Ctrl+U**) also works as a manual trigger.

Snippet completions keep their placeholders active after acceptance. Press **Tab** to move to the next placeholder and **Shift+Tab** to move to the previous one. The snippet ends at `$0` or after the last placeholder, on **Escape**, or when the cursor moves outside it.

### Configuration

```json
{
  "autocomplete": {
    "enabled": true,
    "autoSuggest": true,
    "debounce": 150,
    "signatureHelp": true
  }
}
```

## Diagnostics

Diagnostics (errors, warnings, hints) show up as:

- **Inline squiggles** on the affected range, colored by severity
- **Diagnostics panel** in the bottom panel listing all diagnostics grouped by file
- **Hover popup** over a squiggle to see the diagnostic message
- **Status bar** error/warning counts

When several servers match a file, the editor and Diagnostics panel show their reports together. Each server updates its own results independently. Restarting one server or losing its connection clears only its reports. Closing a file clears its current reports. Servers can still publish workspace diagnostics for unopened files.

Some servers, such as TypeScript 7, send diagnostics only when asked. TTT asks for the current file when you open or switch to it, when you stop typing, and when you save, and then asks for the other open files that server handles. When a server says diagnostics are out of date, TTT asks again for every open file.

## Formatting

Formatting support depends on the language server. Once the server initializes, the editor right-click menu hides document and selection formatting independently when the server does not support them. Before initialization, these actions remain available to start the configured server.

For `vscode-json-language-server`, `vscode-css-language-server`, and `vscode-html-language-server`, set `initializationOptions.provideFormatter` to `true` so the server advertises formatting during initialization. Language Tools includes this option when enabling these servers. For an existing or hand-written `lsp.servers` entry, add it yourself, keeping any other initialization options:

```json
{
  "lsp": {
    "servers": {
      "json": {
        "command": ["vscode-json-language-server", "--stdio"],
        "languages": {".json": "json", ".jsonc": "jsonc"},
        "initializationOptions": {"provideFormatter": true}
      }
    }
  }
}
```

Run **Reload Settings** after editing `settings.json` to apply the change. The same option applies to CSS and HTML server entries.

- **Format Document** (Ctrl+L E) formats the entire file
- **Format Selection** (Ctrl+L S) formats only the selected range
- **Format on Save** can be enabled in settings

```json
{
  "editor": {
    "formatOnSave": true
  }
}
```

## References and Rename

- **Find All References** (Ctrl+L R) shows all usages in the bottom panel REFERENCES tab
- **Rename Symbol** (F2) renames across all files in the workspace, applying multi-file workspace edits automatically

Enable `lsp.saveOnRename` to auto-save files affected by a rename. If a file has changed on disk, ttt warns you and leaves the renamed buffer unsaved so you can review it:

```json
{
  "lsp": {
    "saveOnRename": true
  }
}
```

## Code Actions on Save

Configure automatic code actions that run before each save:

```json
{
  "lsp": {
    "codeActionsOnSave": [
      "source.organizeImports",
      "source.fixAll"
    ]
  }
}
```

To save once without formatting or code actions, run **Save Without Formatting** from the command palette. It has no default shortcut; bind `file.saveWithoutFormatting` to add one.

ttt requests each kind in the listed order, using the text left by the previous action. For each request it applies the first enabled text edit of the requested kind or a more specific kind, such as `source.fixAll.eslint` for `source.fixAll`.

## LSP Settings Reference

All LSP settings are nested under `lsp.*` in `settings.json`. Autocomplete settings are separate, under `autocomplete.*`.

| Setting | Type | Default | Description |
|---------|------|---------|-------------|
| `lsp.enabled` | boolean | `true` | Enable or disable LSP support entirely |
| `lsp.hover` | boolean | `true` | Show hover information when the mouse rests over code (toggle from **Options > Code Assist > Hover Information**). Ctrl+K I works either way |
| `lsp.providerGracePeriod` | int | `100` | Milliseconds to wait for the primary after another server finds a navigation target. Set to `0` to use the first useful reply immediately. |
| `lsp.hoverDelay` | number | `500` | Delay in milliseconds before showing hover info |
| `lsp.inlayHints` | boolean or null | `null` | Global override for inlay hints. `true` or `false` overrides per-server and per-language settings; omitted or `null` uses those settings, with hints off when none enable them. See [Inlay hints](#inlay-hints). |
| `lsp.codeLens` | boolean | `false` | Show and request code lenses from language servers. See [Code lens](#code-lens). |
| `lsp.semanticTokens` | boolean | `false` | Color identifiers from the language server's semantic tokens. A `false` value sends no requests and clears tokens already shown. See [Semantic tokens](#semantic-tokens). |
| `lsp.shareServers` | boolean | `true` | Use one language server for all open folders and files. `false` starts one per folder, or one per project for files opened without a folder. Servers with a non-empty `rootMarkers` start one per project either way. See [Project roots](#project-roots-the-rootmarkers-field). |
| `lsp.saveOnRename` | boolean | `false` | Auto-save files affected by a rename |
| `lsp.codeActionsOnSave` | string[] | `[]` | Code actions to run before each save |
| `lsp.notifyAvailability` | boolean | `true` | Suggest setting up a language server when one is available |
| `lsp.notifyMissingServer` | boolean | `true` | Warn when a configured language server executable is missing |
| `lsp.ignore` | string[] | `[]` | Glob patterns of files no language server should process. See [Ignoring files](#ignoring-files-the-ignore-field). |
| `lsp.servers` | object | `{}` | Configured language servers. The built-in Language Tools catalog provides configurations to enable; it does not enable servers by default. |
| `lsp.servers.<key>.semanticTokenTypes` | object | `{}` | Maps the server's own semantic token types to standard ones. See [Mapping a server's own token types](#mapping-a-servers-own-token-types). |
| `lsp.servers.<key>.ignore` | string[] | `[]` | Glob patterns of files this server should skip. See [Ignoring files](#ignoring-files-the-ignore-field). |
