---
title: Search
description: Searching across files with ripgrep.
---

## Workspace Search

The sidebar search panel (**Ctrl+K F**) is powered by [ripgrep](https://github.com/BurntSushi/ripgrep). Results are grouped by file with match counts.

Invoking **Ctrl+K F** or **Ctrl+K R** prefills the search query from the active editor's single-line selection. Repeating the command with a new selection updates the query. Empty or multiline selections preserve the current query, as does switching sidebar panels. Prefilled queries use the configured search debounce.

- Case-insensitive by default; toggle **Aa** (Alt+C) for case-sensitive matching.
- **Include/Exclude glob filters**: click the toggle arrow to reveal filter inputs (e.g. `*.go`, `vendor/**`)
- Tab between search, include, and exclude inputs
- Searches across all workspace folders simultaneously
- Click a result to jump to the file and line
- Search debounce is configurable (default 350ms, setting: `search.debounce`)

### Search and Replace Across Files

Use **Ctrl+K R** to open the sidebar search and replace panel. This lets you find and replace text across all files in the workspace.

## Find in File

- **Ctrl+F** opens the inline find bar
- **Ctrl+R** opens find and replace
- Both commands prefill the search field from a single-line selection; empty or multiline selections preserve an existing query
- **F3 / Shift+F3** to jump to next/previous match
- Case-insensitive by default; **Aa** (**Alt+C**) toggles case-sensitive matching
- **Alt+R** / **Alt+X** toggles regex matching
- Replace-one and replace-all support

In text files, Find and Replace scan in the background. Matches appear in batches and you can navigate them as soon as they appear. A count such as `1/50+` means 50 matches have been found and more may exist in the unsearched part of the file. After 350 ms, a stop button appears just before **Aa**. Click it to stop at the current count and keep those matches. Editing the query starts a new scan, and closing the bar stops the current one. F3 and Shift+F3 then move through the matches found before it closed. If none were found, the next F3 or Shift+F3 starts a new scan. While a scan is running, navigation waits for more results instead of wrapping early; repeated presses are kept until their matches arrive or the scan finishes. Clicking Stop or editing the buffer or query to start a new scan discards pending presses.

The preview keeps up to 999,999 matches. If another match exists, the scan stops and shows `1/999999+`. A scan that reaches the end of the file shows the exact count. **Replace All** applies to every match in the file.
