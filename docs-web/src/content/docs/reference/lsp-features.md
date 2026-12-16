---
title: LSP Protocol Support
description: Supported Language Server Protocol methods.
sidebar:
  order: 3
---

TTT implements a subset of the Language Server Protocol. The LSP client uses JSON-RPC 2.0 over stdio with Content-Length framing.

## Implemented

| Method | Description |
|--------|-------------|
| `initialize` / `initialized` / `shutdown` / `exit` | Server lifecycle |
| `textDocument/didOpen` | Notify server when a file is opened |
| `textDocument/didChange` | Notify server of file changes (full document sync) |
| `textDocument/didClose` | Notify server when a file is closed |
| `textDocument/didSave` | Save notifications to trigger server re-analysis |
| `textDocument/publishDiagnostics` | Error/warning squiggles, problems panel, hover popup, status bar |
| `textDocument/completion` | Auto-completion with live filtering and debounce |
| `completionItem/resolve` | Additional details and auto-import via `additionalTextEdits` |
| `textDocument/signatureHelp` | Parameter hints on `(` and `,` |
| `textDocument/hover` | Type information and documentation popup |
| `textDocument/definition` | Jump to definition |
| `textDocument/implementation` | Jump to implementation |
| `textDocument/typeDefinition` | Jump to type definition |
| `textDocument/references` | Find all references (results in bottom panel) |
| `textDocument/rename` | Rename symbol across files via workspace edits |
| `textDocument/formatting` | Format entire document |
| `textDocument/rangeFormatting` | Format selected range |
| `textDocument/codeAction` | Source actions (organize imports, fix all) on save and via command palette |
| `textDocument/documentSymbol` | List symbols in the active file in the **Outline** panel |
| `workspace/symbol` | Search symbols across the workspace with **Go to Workspace Symbol** in the command palette |
| `textDocument/inlayHint` | Inline type and parameter annotations |
| `inlayHint/resolve` | Fills in tooltips (hint or label part) the server leaves unresolved |
| `workspace/inlayHint/refresh` | Re-requests hints when the server asks |

**Go to Workspace Symbol** queries the servers configured for the active file
that support `workspace/symbol`. If no file is open, it queries the configured
servers for each open folder. Type to search, then press Enter to open the
highlighted result.
Results from servers with a lower `order` appear first and take precedence
over duplicates from other servers. An empty or failed reply leaves existing
results available.

## Not Implemented

### Medium Impact

| Method | Description |
|--------|-------------|
| `textDocument/documentHighlight` | Highlight other occurrences of symbol under cursor |
| `textDocument/foldingRange` | Code folding |

### Low Impact

| Method | Description |
|--------|-------------|
| `textDocument/selectionRange` | Smart expand/shrink selection |
| `textDocument/codeLens` | Inline actions above functions |
| `textDocument/linkedEditingRange` | Linked editing (e.g. rename HTML tag pairs) |
