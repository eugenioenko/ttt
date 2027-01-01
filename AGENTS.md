# AGENTS.md

This file provides guidance to AI coding agents (Claude Code, Codex, Cursor, and others) when working with code in this repository.

## Project Overview

ttt is a terminal text editor written in Go, using tcell for terminal rendering. The Go module is `github.com/eugenioenko/ttt/v2`.

## Build & Test Commands

```sh
make build        # builds to bin/ttt
make run          # build + run
make test         # go test ./...
make fmt          # gofmt -w . (pinned Go version)
make lint         # fmt-check + golangci-lint run
make bench-editor # editor benchmarks per language (BENCH_LANG=ts, BENCH_TIME=5s)
make bench-diff   # diff view benchmarks (BENCH_LANG=go or commit_detail)
make bench-log    # open real 1, 128, and 256 MiB logs in the built binary, wrap off and on, plus a dirty edit in a repo: time and peak RSS
make bench-log BENCH_LOG_SIZE=1024MiB # manual 1 GiB log benchmark
make bench-code   # open, type, and press Enter in a 64 MiB Go file in the built binary: time and peak RSS
make contributors # regenerate the About dialog's contributor and issue reporter lists from GitHub (needs gh, jq)
go test ./internal/core/buffer/   # run tests for a single package

# Open a multi-folder workspace
bin/ttt --workspace project.ttt

# Open specific folders or files
bin/ttt ~/projectA ~/projectB file.go
```

`make lint` downloads and caches the official golangci-lint binary pinned in `.golangci-version`; both CI lint passes read the same file. The first local run needs `curl` and network access. Use `GOOS=windows make lint` to check Windows-only code from another host.

## Architecture

[`ARCHITECTURE.md`](ARCHITECTURE.md) is the source of truth for package ownership and known boundary violations. The codebase uses dependency zones rather than a strict linear layer chain: domain, shared foundations, services, presentation kernel, product presentation, application, plugin host, and platform.

Known boundary violations and explicit boundary decisions are documented there. Highlighting is presentation-owned at `internal/highlight`; grammar selection, caching, and TextMate scope to `term.Style` mapping stay together there. tcell events are intentionally used across `term`, `widgets`, `ui`, and narrow application/platform wiring. Do not create cosmetic wrappers merely to satisfy the old layer diagram.

### Packages

Packages are grouped by the dependency zones in [`ARCHITECTURE.md`](ARCHITECTURE.md), which is the source of truth for zone membership and dependency direction.

**Domain** (`internal/core/`): UI-agnostic editor engine. Domain code must not start processes, access terminal state, render widgets, or coordinate application lifecycle.

- **`core/buffer/`**: line-based text storage (`[]string`), rune-level insert/delete, file I/O (load/save).
- **`core/cursor/`**: visual column cursor with goal-column preservation for vertical movement.
- **`core/undo/`**: command-pattern undo/redo via the `EditCommand` interface; `BatchCommand` groups edits into one undo step.
- **`core/selection/`**: selection ranges and text extraction.
- **`core/multicursor/`**: multi-cursor state (add, dedupe, collapse).
- **`core/fold/`**: indentation-based fold ranges and fold state.
- **`core/diff/`**: line diffing, unified diff generation and parsing, and git gutter change kinds.
- **`core/clipboard/`**: clipboard with system, OSC 52, and process-local backends. It starts processes, which the Domain rules forbid; treat it as an existing exception, not a pattern for new domain code.

**Services**: external-process and external-state integration, exposing typed operations and results without owning widgets.

- **`internal/scm/`**: source-control provider contracts (status, staging, baselines, history, revisions) implemented by `git` and `jj`.
- **`internal/git/`**: git CLI wrapper (status, staging, commit, repo discovery).
- **`internal/jj/`**: Jujutsu CLI adapter for the `internal/scm` provider contracts. `scm.Providers` tries jj before git, so colocated workspaces use jj.
- **`internal/github/`**: `gh` CLI wrapper for pull requests.
- **`internal/jsonrpc/`**: JSON-RPC 2.0 with Content-Length framing: `Codec` and a bidirectional `Conn` (calls, notifications, and peer requests). Transport-agnostic; used by LSP and the plugin `ttt.rpc` module.
- **`internal/lsp/`**: language server client (see LSP Integration).
- **`internal/search/`**: ripgrep argument building and JSON result parsing for global search and replace.
- **`internal/terminal/`**: integrated terminal emulator. Wraps `eugenioenko/xterm-go` for VT parsing and `aymanbagabas/go-pty` for PTY lifecycle.
- **`internal/watcher/`**: fsnotify-based reporting of on-disk changes to open files and watched directories.
- **`internal/workspace/`**: multi-folder workspaces. `Folder` and `Workspace` track project roots, with `IsRepo` git detection, `FolderForFile` lookup (longest-prefix match), and JSON `.ttt` workspace files. Falls back to `cwd` when no folders are given.

**Presentation kernel**: screen cells, styles, width measurement, rendering, layout, and reusable interaction primitives.

- **`internal/term/`**: `Screen` interface. `TcellScreen` is the real implementation; `MockScreen` supports unit-level `Screen` and renderer tests; `SimScreen` implements tcell's screen contract for composed E2E and chaos tests. Also defines `DirectColor` and `CellAttr` for direct RGB rendering (used by the integrated terminal to bypass the style map for 256-color output).
- **`internal/render/`**: diff-based renderer that compares prev/curr cell grids and emits minimal updates.
- **`internal/anim/`**: tweening engine. `Engine` runs `Animation`s from a `Spec` (from/to, duration, delay, easing, repeat, alternate) on an injected clock; named easings (`EasingByName`) and `CubicBezier`/`Steps` are the vocabulary the plugin API will expose. UI goroutine only.
- **`internal/textwidth/`**: display-width measurement (`Rune`, `String`, `Runes`), the single source of truth for how many terminal columns text occupies. Wraps `clipperhouse/displaywidth` with the same options tcell v3 uses internally, including the `RUNEWIDTH_EASTASIAN` toggle, so layout always matches what tcell draws.
- **`internal/highlight/`**: presentation-owned syntax highlighting via [textmate-go](https://github.com/eugenioenko/textmate-go) (VS Code's TextMate engine, 125 embedded grammars). Owns grammar selection, the incremental document, caching, and mapping TextMate scopes to `term.Style` (the engine's token category, refined by the token's innermost scope). Full-buffer re-tokenizing is a known performance trap; the engine's `Document` avoids it. Lines far below what is tokenized are deferred: `HighlightLineAt` draws them with their last spans, or on their own, and the event loop runs `highlight.Step` between events until they catch up. Highlighters run only on the UI goroutine; there is no background worker.
- **`internal/view/`**: viewport (scrolling, cursor-to-screen mapping) and the segment-based status bar.
- **`internal/widgets/`**: reusable widget primitives backing both the Plugin Widget API and core panels (tree, table, list, input, dialog, dropdown, tabs, stacks, scrollview, markdown, and so on). `surface.go`/`virtual_surface.go`/`window_surface.go` provide the drawing surface abstraction; `focus.go` handles focus traversal. Scroll view children draw onto a window surface that drops writes outside the viewport; a widget whose content can be long should draw only the rows in `VisibleRect()` (see `MarkdownWidget.Render`).
- **`internal/markdown/`**: goldmark-based markdown to styled lines.
- **`internal/image/`**: image decoding and Kitty graphics protocol placement.
- **`internal/icons/`**: named UI glyphs in Nerd Font or plain form. **`internal/fileicons/`**: file name to Nerd Font glyph mapping (generated from nvim-web-devicons).

**Product presentation**:

- **`internal/ui/`**: editor and panel widgets: `EditorGroupWidget`/`EditorPaneWidget` (tabs and editing), sidebar, bottom panel, search, diffs (`DiffEditorWidget` for every diff tab and for each file in Commit Details, with the `editor_diff.go` overlay), menus, dialogs. Notable files: `root.go` (`Root`, overlays, key matching, force keys, and the `RawKeyConsumer` interface), `terminal_widget.go` (renders the terminal grid as direct-color cells, translates keys to VT sequences), `content_split.go` (focus routing between editor and bottom panel).

**Application**:

- **`internal/app/`**: application orchestration, the largest package. `App` (`app.go`) wires everything together. `commands*.go` implement command handlers by domain. `eventloop.go` and `keys.go` run the main event loop and key dispatch. Also: explorer and changes panel, git gutter and PR views, the output panel (`output.go`), plugin host UI, menus, formatter, LSP document symbols.
- **`internal/command/`**: command `Registry` (register, look up, execute by ID).

**Plugin host**:

- **`internal/plugin/`**: Lua plugin engine (gopher-lua). `manager.go`/`registry*.go` handle discovery, loading, and the community registry; `permissions.go`/`sandbox.go` enforce the permission model; `lua_*.go` bind the `ttt` Lua module by domain.

**Platform**:

- **`cmd/ttt/main.go`**: entry point. Parses flags (`--workspace`, `--exec`, `--size`, and so on), sets up the screen, logging, and panic handling, constructs `App`, and wires the plugin host APIs.

**Shared foundations**:

- **`internal/config/`**: settings, keybindings (`DefaultKeybindings()`), themes (`theme.go`), and `.editorconfig` support.
- **`internal/filewrite/`**: atomic file replacement shared by buffer and config saves.

### Design Principles

1. **UX comes first for user-facing work.** Implement the intended interaction and presentation before optimizing implementation shortcuts. Architecture refactors start with characterization tests and preserve existing UX unless the PR explicitly declares a behavior change.
2. **Single source of truth for layout.** When Render computes layout values (positions, offsets), store them on the struct so event handlers reuse them directly instead of recalculating — divergent calculations cause click offset bugs.

### Key Design Constraints

- Cursor `Col` is a rune index, not a byte index — all line-length calculations use `[]rune()`. It is **not** a terminal column: a fullwidth rune advances `Col` by 1 and the screen by 2.
- **Never compute display width by hand.** No `len([]rune(s))`, `visCol++`, or `x++` as a stand-in for terminal columns — use `textwidth.String`/`textwidth.Rune`. Fullwidth East Asian runes occupy two columns, and tcell advances the terminal cursor by the rune's width when it draws: a layout that assumes one column per rune writes the next character into a cell the terminal never displays, so it vanishes (issue #434). Three distinct quantities must not be conflated:
  - **byte offset** ↔ **rune index** — `editor.byte_to_col`/`col_to_byte` in the Lua API (`internal/plugin/lua_editor.go`); no width involved.
  - **rune index** ↔ **terminal column** — `bufColToVisualCol`/`visualColToBufCol` (`internal/ui/editor_widget_utils.go`); width-aware.
  - A widget that draws left to right should take its width from what `DrawText` returns rather than measuring the same string a second time.
- A fullwidth rune must never be drawn in the last column of a clip region: the terminal paints it across two columns regardless of clipping, so it bleeds over the border or scrollbar to its right. `DrawText` substitutes a space in that case.
- The renderer uses double-buffering (prev/curr cell grids) to minimize terminal writes.
- `Screen` isolates terminal drawing and screen lifecycle. tcell events remain the shared presentation event model in `term`, `widgets`, `ui`, and narrow application/platform routing. Domain and service packages must not import tcell.
- **Never hardcode colors.** All colors must go through the theme system (`internal/config/theme.go` → `StyleDef` → `term.Style` constants → `BuildStyleMap()` in `internal/app/theme.go`). Add a new `StyleDef` field to `ThemeConfig`, a `term.Style` constant, and wire it in `BuildStyleMap()`. Widgets reference `term.Style*` constants, never color values. The one exception is the integrated terminal, which uses direct RGB color rendering via `DirectColor`/`CellAttr` to support 256-color output.
- **User-facing copy belongs in `internal/i18n/en.json`.** Use flat `area.name` keys with one dot and `general.` for labels shared with the same meaning. Read copy through `i18n.Text`, or `i18n.Format` with named placeholders (`{filename}`, `{count}`) and `i18n.Args`. Keep complete messages together so translators can reorder them; do not concatenate translated sentence fragments or use positional printf placeholders in the catalog. Preserve existing keys when changing wording. Keep icons and decorative glyphs in `internal/icons` and compose them with translated text in UI code; use named placeholders when a glyph appears inside a translated hint. Native language names, command IDs, config keys, protocol values, key notation, logs, and external error text are not translation keys. Run `go test ./internal/i18n` to validate catalog keys, references, and placeholders when changing copy.
- **Terminal colors** are configured via the `terminal` field in `ThemeConfig` (`TerminalColors`), which holds 16 ANSI colors plus foreground/background defaults.
- Diff tabs and each file in Commit Details use `DiffEditorWidget` (`internal/ui/diff_editor_widget.go`): editor panes over read-only buffers, with a `DiffOverlay` that tints changed lines and adds deleted, filler and gap rows. Syntax highlighting stays on top of the diff tint through `BgStyle` layering; a search match replaces the tint.
- Editable diffs ("Open Changes" on a working-tree file) bind the same widget to the file tab's own editor pane (`editor_group_diff.go`, `diff_editor_live.go`). Deleted lines are non-buffer rows the cursor skips; in changes-only context unchanged runs hide behind a gap line (`DiffOverlay.Hidden`), separate from the user's folds, which diff panes never apply. Edits replay through `Buffer.ChangesSince` so the overlay, gaps and split alignment move with the text until the debounced recompute in `internal/app/gitgutter.go` replaces them.
- **RawKeyConsumer interface**: with the integrated terminal focused, reserved TTT shortcuts and global chords take priority unless `terminal.forwardShortcuts` is true. Editor-scoped chords are excluded from raw-key dispatch. `terminal.sendNextKey` (Ctrl+K by default) forwards the next modified key directly to the PTY; plain and Shift-only continuations still match global TTT chords. Other keys retain terminal-local handling and PTY routing.
- Async PTY output wakes the event loop via `PostEvent`/`EventInterrupt`.
- **Output panel** (`internal/app/output.go`) is a core surface, not a plugin console. Producers are plugin `ttt.log`, language servers (`lsp:<server>`), and every status bar notification (`notice`). Append via `App.LogOutput` on the main thread, or `App.LogOutputAsync` from a background goroutine — it routes through `OutputLineResult` on the event loop, because widget state must not be mutated off the main thread. `LogOutput` also mirrors to `slog`, so `ttt.log` (debug builds) stays a superset of the panel. The panel is capped at `outputMaxLines` and trims in chunks; append with `TreeWidget.AppendItem`, never by rebuilding the slice for `SetItems`.
- **Global search** (`search_widget.go`) shells out to `rg` (ripgrep) with debounced input (`search.debounce` setting). Uses a generation counter and mutex to prevent concurrent searches from racing. Editor search highlights are tied to the search panel lifecycle — cleared when switching away, re-applied from existing results when switching back.

### Keybinding System & tcell Key Mapping

Keybindings are defined in `internal/config/keybindings.go` (`DefaultKeybindings()`) and converted to tcell key constants via `comboToTcell()` in `internal/app/keys.go`. The matching happens in `matchKey()` in `internal/ui/root.go`.

**Critical: tcell control key behavior.** For Ctrl+letter, tcell v3 (legacy mode, which ttt uses) delivers events with **both** the `KeyCtrlA..Z` constant **and** `ModCtrl` set. When registering control key bindings in `comboToTcell`, do NOT strip `ModCtrl` — the registered modifier must match what tcell delivers, otherwise `matchKey()` will fail silently. Ctrl+punctuation control chars (space, backtick, `/`, `\`, `]`, `^`, `_`) have no `KeyCtrl*` constant in v3 — they arrive as `KeyRune` + `ModCtrl` + a printable string (the exact string differs between legacy terminals and kitty-protocol terminals). `foldCtrlEvent()` in `internal/ui/root.go` folds both encodings to the canonical registered form: ctrl+space and ctrl+backtick → `KeyNUL`+`ModCtrl`, ctrl+/ → `KeyUS`+`ModCtrl`. New ctrl+punctuation bindings need a fold entry there.

**Ctrl+Backtick (`` ctrl+` ``):** On legacy terminals Ctrl+` sends NUL (0x00), same as Ctrl+Space — they are indistinguishable, and both fold to `KeyNUL`+`ModCtrl`. Kitty-protocol terminals (Ghostty, Kitty, WezTerm) do report them distinctly under tcell v3, but ttt currently folds both to the same canonical key, so they remain one binding.

**Force keys:** Bindings for commands in the `config.ForceKeyCommands` map (`internal/config/keybindings.go`, registered via `root.AddForceKey()` in `internal/app/commands.go`) are checked even when a `RawKeyConsumer` (like the integrated terminal) has focus. `terminal.toggle` must remain a force key.

**Keymap source of truth:** `DefaultKeybindings()` in `internal/config/keybindings.go` is canonical. `config/keybindings.json` is a generated mirror of it (for docs and as a user reference) — when changing defaults, update both, plus the README and docs-web keybinding tables.

### LSP Integration

Language server support lives in `internal/lsp/`: a client over stdio built on `internal/jsonrpc`, with no external dependencies, one client per language, lazy-started on first use. Servers are configured under `lsp.servers` in settings (`LSPSettings` in `internal/config/settings.go`); application integration is grouped by feature in `internal/app/lsp_*.go`, with shared helpers and diagnostic application in `app_lsp.go` and outline handling in `symbols.go`.

Async LSP results (completions, signature help, hover, and so on) wake the event loop with the same `PostEvent(EventInterrupt)` pattern as git blame. Document sync is full-document, not incremental.

### Plugin API

The plugin API reference (Widget API, raw cell API, box model, named styles, status bar items, and every `ttt.*` function) lives in `docs-web/src/content/docs/guides/plugin-authoring.md`, with `plugins.md` and `plugin-testing.md` alongside it. Read it before re-deriving the API from source, and update it in the same PR as any API change.

Implementation: Lua bindings in `internal/plugin/lua_panel.go`, descriptors in `widget_desc.go`, Go widget construction in `widget_builder.go`, named styles in `styles.go` (`StyleByName()`), widget types in `internal/widgets/`.

Things the docs do not cover:

- Plugins must `local ttt = require("ttt")`; the module is preloaded, not global.
- `ttt.*` callbacks (`notify`, `set_status_item`, `exec_command`, ...) only work after `WirePlugin`, which runs after `InitFromSource`. Call them from command handlers or event callbacks, not at plugin load time.
- Status bar segments (`view.StatusBar`, `StatusSegment`) are shared by core and plugins. Lower priority sits closer to the edge. Core segments use priorities below 1000 (grep `StatusSegment{` for the current values); plugin segments default to 1000 and are ID-scoped as `pluginName:id`.

### Testing

Use these four test layers for targeted coverage. Run `make build` before the functional and integration suites.

**Unit tests** (`internal/*/`) — Standard Go tests for individual packages. Core algorithms are testable without presentation dependencies; syntax-highlighting characterization and performance tests live with `internal/highlight`. Run with `go test ./internal/core/buffer/` or `make test` for all.

**E2E tests** (`tests/e2e/`) — Go tests that wire up the full `App` with a `term.SimScreen` (an in-memory `tcell.Screen`). The `testHarness` (`harness_test.go`) creates a temp directory with sample files, builds the complete app (config, commands, keybindings, renderer), and provides helpers: `pressKey()`, `pressRune()`, `click()`, `exec()`, `screenText()`, `assertContains()`. These tests run single-threaded (no event loop goroutine) — the test drives events and redraws manually. Run with `go test ./tests/e2e/`.

**Functional tests** (`tests/functional/`) — JavaScript tests using vitest that drive the real compiled `bin/ttt` binary via the `--exec` debug harness. The `tui.js` wrapper accumulates commands (type, press, exec, snapshot) and runs them in a single batch via `execFileSync`. No external dependencies beyond vitest. Run with `cd tests/functional && pnpm install && pnpm test`.

Scripted key, mouse, and command actions are acknowledged after main-thread handling and redraw, so do not add sleeps between synchronous actions. For genuinely asynchronous work, wait for a unique post-transition screen state that proves the result was applied. Use raw elapsed waits only when timing or delayed lifecycle behavior is itself the invariant.

The batch pattern: `tui.start(file)` resets state, commands accumulate, `tui.snapshot()` returns an index, `tui.run()` executes all commands and returns `{ snapshots: string[] }`. Assertions happen after `run()`:
```js
tui.start(file);
tui.type("hello");
const s0 = tui.snapshot();
const { snapshots } = tui.run();
expect(snapshots[s0]).toContain("hello");
```

**Integration tests** (`tests/integration/`) — JavaScript tests using vitest + the locally pinned `tui-use` CLI to drive the binary via a real PTY. Used for tests that need live PTY interaction: LSP, external file changes, settings roundtrip, bracketed paste. Run with `cd tests/integration && pnpm install && pnpm test`.

For pinned LSP integration tests, select the pushed branch under **Actions → LSP Tests → Run workflow**. From that branch, run `gh workflow run lsp-tests.yml --ref "$(git branch --show-current)" -f language=go` for the CLI equivalent. Choose `all`, `c`, `go`, or `typescript`.

**LSP Latest Canary** runs the latest version of real language servers every day, one job per language, and can be started by hand (`gh workflow run lsp-canary.yml --ref "$(git branch --show-current)" -f language=css`). Run it before a release. Each folder in `tests/integration/lsp/` with a `cases.json` is one language: `at` is where the cursor starts, `type` what is typed, and `expect` the text that must appear on screen (for `definition`, the position reached; for `import`, the text that must be in the saved file after accepting `accept`). To add a server, add a folder with `cases.json`, `settings.json`, `install.sh`, and sample files, and list it in the workflow's `language` options. Locally: `make build && cd tests/integration && LSP_LANGUAGE=css pnpm test:lsp`.

For randomized input, run `make chaos` in Docker (50 iterations of 500 events). Use `make chaos-docker-build && make chaos-docker` for continuous testing. Replay a crash with `CHAOS_REPLAY=chaos-output/crash-123-4.json make chaos-replay`, substituting the saved filename. The harness blocks unsandboxed runs by default because random commands can write files, change settings, and open browser tabs.

### Test expectations for changes

Choose the smallest deterministic layer that proves the intended invariant, then add broader coverage only when it proves a distinct boundary:

1. **Unit tests** — pure algorithms, state models, parsers, and lifecycle helpers.
2. **E2E tests** — composed editor and App behavior on `term.SimScreen`.
3. **Functional tests** — real-binary behavior that depends on startup, command dispatch, file effects, or visible composition. Use `tui.exec("Command Name")`, `tui.pressChord("ctrl+k", "x")`, and `tui.snapshot()`.
4. **Integration tests** — only behavior that genuinely requires a live PTY or external process boundary, such as terminal byte encoding, terminal modes, or real language-server compatibility.

The functional suite is a compact real-binary contract, not a mandatory duplicate of lower-layer coverage. An invariant proved at a lower deterministic boundary does not also require a functional test; add a higher-boundary test only for behavior unique to that boundary. During implementation, run focused tests for the affected contract. CI remains the broad regression gate before merge.

### Debug harness (`--exec`, `--listen`, `--size`, `--plugin`)

Use it to reproduce bugs, try out features, and verify changes in the real binary. It is faster than TUI tests and exposes internal state.

```bash
session=$(mktemp -d)
TTT_CONFIG_DIR="$session/config" bin/ttt --size 120x40 --exec "wait-for Explore; screenshot $session/screen.txt; debug $session/state.json; quit"
```

- **`--exec "commands"`** runs semicolon-separated actions after startup: `click`, `rclick`, `hover`, `drag`, `key`, `type`, `paste`, `copy`, `exec "Command Name"`, `screenshot`, `debug`, `wait`, `wait-for TEXT`, `panel ID`, `quit`. `bin/ttt --help` (`ExecScriptUsage()` in `internal/app/exec_script.go`) is the reference. Each action is acknowledged after the event loop handles and redraws it; any failure stops the script with a nonzero exit.
- **`wait-for TEXT [timeout=MS]`** waits up to 5000 ms by default. Quote text to preserve leading or trailing whitespace and escapes, e.g. `wait-for "Indexing complete" timeout=10000`.
- **`--debug`** enables debug mode regardless of settings. **`debug PATH`** dumps screen, cursor, buffer, focus, panels, tabs, selection, output log, terminal PTY tails, and the widget tree. `focus` is where keys go (`editor`, `terminal`, `sidebar`, `bottom_panel`, `search`, `overlay` while a modal dialog or drawer is open, else `other`); `active_terminal` is the selected terminal tab as `{id, index}` with a 0-based index.
- **`--listen`** accepts the same script over `POST http://127.0.0.1:4242/exec` (loopback only), e.g. `curl -fsS --data "type hi; screenshot /tmp/s.txt" http://127.0.0.1:4242/exec`. Failures stop the script and return a non-2xx response with the error. `shutdown` is an alias for `quit` and closes the running editor.
- **`--size WxH`** makes layout and click coordinates deterministic.
- **`--plugin FILE`** loads a Lua plugin without approval. A `plugin.ttt.json` next to the file sets its name and exact permissions (including `system.exec`); without one it is named after the file and gets every permission except `system.exec` (see the Plugin API caveats).
- **`TTT_CONFIG_DIR`** overrides the config directory. Set it for scripted sessions so the real `~/.config/ttt` is not read or mutated. Headless `--exec` uses a process-local clipboard. Interactive sessions with `--listen` use the system clipboard.

### Implementation patterns

- **Display language**: load the selected catalog before constructing the app. Initialize translated tables once in the startup text initialization (`initText` in app, `InitText` in ui); keep their normal string and widget types. Selection changes require a restart. Language packs contribute flat JSON catalogs through `languages` in the plugin manifest. Compare the shared English snapshot by message value; `sourceCommit` references the English catalog used by a pack so ttt can reject stale messages. The local incremental Codex CLI generator and common-language packs live in `eugenioenko/ttt-plugins` (`i18n/` for maintenance, `ttt-i18n-*` for packs); preserve translations whose English values have not changed.

- **Undo contract**: all buffer mutations must go through the undo system via an `EditCommand` (in `internal/core/undo/`). Never modify `Buf.Lines` directly — create or reuse a command struct so undo/redo works.
- **Command naming**: use `domain.verbNoun` — e.g. `editor.joinLines`, `fold.toggle`, `multicursor.selectAll`.
- **Selection operations**: check `Selection.Active` first. Use `Selection.Range(cursor.Line, cursor.Col)` for bounds. Convention: if no selection, operate on all lines (for line-based commands) or no-op (for text transforms).
- **Keybindings**: `ctrl+shift` combos are unreliable in terminals — avoid them. Use `ctrl+k <key>` chords for new commands. Check `DefaultKeybindings()` in `internal/config/keybindings.go` before assigning to avoid collisions. If no obvious binding exists, leave the command as command palette only — not every command needs a keybinding.
- **Overlay stacking**: dialog-opening commands that guard against stacking must use `if a.Root.HasModalOverlay() { return }`. Find and Replace are non-modal bars and must not block dialogs. Reserve `HasOverlay()` for checks that need to see the full overlay stack, such as rendering and search-bar lifecycle handling. `ShowDialog`/`ShowConfirmDialog` themselves have no guard so legitimate stacking (e.g. quit confirm) still works.
- **Dialog button order**: when creating dialogs, place the negative or dismissive action on the left and the affirmative action on the right (e.g. `Cancel | Update`, `Cancel | Save`, `No | Yes`).
- **Command handlers**: define handlers as named methods on `App` (e.g. `app.ExplorerRename`) and reference them in `reg.Register(...)`. Do not use inline closures for non-trivial handlers.
- **Comments: only critical ones.** Add a comment only when missing it would cause a bug or misuse: a hidden constraint, a non-obvious invariant, or a workaround for a specific bug (the `textwidth`/fullwidth-rune notes above show the bar to clear). Never comment what the code does, restate an identifier, narrate the change, or add docstrings for coverage; well-named identifiers already do that.

### Opening a pull request

- Features link an accepted issue (`Closes #123`).
- One concern, under ~600 changed lines.
- `make test` and `make lint` pass.
- Title: `type(scope): description`. Body: why, which tests cover it, and before/after [screenshots](#screenshots) for visible changes.

#### Screenshots

- **Text:** `bin/ttt --exec '...; screenshot after.txt; quit'`.
- **Image:** `--exec` is headless, so run a terminal in Xephyr, drive ttt with `--listen`, and grab with `ffmpeg -f x11grab`. VHS with `--listen` also works.

### Following up on a pull request

Until CodeRabbit has reviewed the latest commit and required CI passes, check every five minutes. Fix each finding or reply with why it does not apply. Merging needs the user's approval.
