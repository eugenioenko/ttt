---
title: Git Integration
description: Source control features built into TTT.
---

The changes panel in the sidebar (**Ctrl+K C**) provides a full staging workflow.

TTT refreshes repository status after editor and source-control mutations. It also watches Git metadata (`index`, `HEAD`, reflogs, and branch refs), so commits, staging, checkouts, and fetches made by external tools or the integrated terminal show up within a moment. While the Changes panel is visible it keeps polling the working tree and `HEAD` as a fallback. Status-only refreshes reload commit history when `HEAD` changes; a manual refresh forces both.

## Staging & Unstaging

- **Spacebar** toggles stage/unstage on the selected file, or on the selected folder and every file under it
- **`a`** stages all unstaged files
- **`u`** unstages all staged files
- **`+` button** on each unstaged file stages that file
- **`−` button** on each staged file unstages that file
- **`+` / `−` button** on a folder row stages or unstages every file under it, untracked files included; folder rows exist in tree view only
- **`+` button** on the "Changes" section header stages all files
- **`−` button** on the "Staged" section header unstages all files

## Discarding Changes

- **`d`** discards changes to the selected unstaged file, or to every file under the selected folder (with confirmation)
- Right-clicking a folder row offers **Stage Folder**, **Unstage Folder** and **Discard Folder Changes**
- **`D`** discards all unstaged changes in the current group (with confirmation)
- **`✕` button** on the "Changes" section header discards all unstaged changes
- Untracked files are deleted; modified files are restored to HEAD

## Committing

- Inline commit message input at the top of each group
- Type a message and press Enter to commit all staged files
- With the commit box focused, **Up** and **Down** cycle through that repository's earlier commit messages, newest first, like shell history. Down past the newest message restores what was in the box before the first **Up** (usually empty, since a commit clears it). Reaching the oldest loaded message loads the next history page, so cycling continues into older commits. Editing a recalled message ends the cycle; the box keeps the edited text.

## Switching Branches

- Click the branch name in the status bar, run **Git: Checkout Branch** from the command palette, or use **Checkout Branch** in the Changes panel menu to open the branch picker for the active file's repository; create a new branch with **Git: New Branch** as before
- Type to filter the list by branch name; limit it to local or remote branches with the **All**/**Local**/**Remote** buttons in the picker's bottom row (prefixing the filter with `local:`, `remote:`, or `all:` does the same). The active filter and sort stay highlighted independently — sorting never clears the filter. Rows are aligned columns: branch name, local/remote, ahead/behind vs the upstream (`↓` behind, `↑` ahead), worktree status for branches checked out in a linked worktree (`dirty`/`clean`, or `unknown` when the worktree can't be read), last commit date, on-disk size, and the last commit's subject. Size is the worktree directory's on-disk size (excluding `.git`) for checked-out branches, or the objects reachable only from that branch otherwise; both are computed in the background after the picker opens. The list is sorted by last commit date, newest first; the bottom-row **D**/**N**/**S** buttons sort by date, name, or size, and clicking the active sort button again reverses the order (the hint line shows the current direction, e.g. `Sort: date ascending`). Remote-tracking branches with no local counterpart are listed too; checking one out creates a local tracking branch
- Switching runs `git switch` in the background, so a checkout that conflicts with uncommitted changes reports an error instead of switching; on success the Changes panel, gutter, and status bar refresh to the new branch
- Branch switching is a git operation and is not available in jj workspaces, matching **Git: New Branch**

## Remote Operations

- **Pull**, **Push**, **Sync** (pull then push) from the sidebar actions button
- Per-repo actions via the group header menu button in multi-root workspaces

## Diff View

Select a changed file in the changes panel to open a diff. Syntax highlighting is layered on top of diff background colors so you can read the code naturally while seeing what changed. Added and removed line numbers use `+` and `−` markers with semantic green and red styling.

Which entry you select decides what the diff compares:

- **Changes:** the staged version (the index) against the working tree, so only the changes you have not staged yet. It opens in the file's own editor tab in diff mode, with the tab title ending in `(diff)`. You can edit and save there as in any editor tab. The diff updates as you type and recomputes shortly after you stop, on save, when the file reloads from disk, and when you stage, unstage, or commit. In the unified layout, removed lines appear above the lines that replaced them and cannot be edited. In the split layout, the staged version is shown read-only on the left and the file on the right, scrolling together; click the left side to move around and select in it, and click the file side to go back to editing. Find (`Ctrl+F`) searches both sides. In the changes-only context, typing or pasting on a `⋯ N lines ⋯` row expands it first. Code folds are not shown in diff mode and come back when you leave it.
- **Staged Changes:** `HEAD` against the staged version, so only what the next commit will contain. The tab title ends in `(staged)`, so a file's staged and unstaged diffs can be open at the same time.

## Resolve merge conflicts

Open a conflicted Git text file from Changes to compare **Incoming** and **Current** above an editable **Results**. Opening the file directly shows its inline conflict markers. When the column layouts are available, use the floating **View** dropdown to choose **Two Column** or **Three Column**. If Undo restores markers after Finish, you can still use **Accept Current** or **Accept Incoming** inline.

Git lists each unmerged file once under **Changes**. **Discard All** skips these files. Staging a selection that contains a conflicted file with markers on disk asks for confirmation before staging any selected files.

The Results header shows how many conflicts you have explicitly reviewed (for example, `2/12 reviewed`). The counter beside ▲ and ▼ shows which conflict you are viewing. Use the arrows to move to the previous or next conflict.

Two Column is the default. Drag the horizontal divider above **Results** to give it more or less height. Drag a vertical divider to resize the panes on either side. Each layout remembers its proportions while the merge tab is open.

Click the gutter checkbox at the start of a conflict to include that side. The checkbox beside **Incoming** or **Current** accepts that side for every conflict in the file. It shows a check when all conflicts use that side. The same actions are in the **⋮** menu. The undo-arrow button beside **Finish**, also called **Reset** in the menu, restores all conflict blocks to their state when the merge editor opened. A single Undo reverses either bulk acceptance or Reset. Selecting both sides of a single conflict inserts Incoming first. Use **⋮ > Swap Order** to reverse them, or **Keep Neither** to remove the block. The arrows navigate between conflicts. F6 moves through the panes in screen order, then to the next editor group or visible panel. Shift+F6 goes back. Press Space on a source block to toggle its checkbox. These actions are also available from the command palette.

Edit **Results** to write a custom resolution. **Mark Resolved** counts that block as reviewed. Ordinary Save keeps conflict markers on disk for pending blocks. A manually edited block stores its Results in a section labeled `ttt:edited-result`. Reopening the file restores that draft, and Accept Current and Accept Incoming still use the original sides. Choose **Finish** at any review count to save and stage the displayed Results, including manual edits. Untouched blocks keep the Current text shown in Results. In Text view, **Finish** appears in the floating toolbar after you remove the conflict markers. You can also use **⋮ > Complete Merge**.

The toolbar’s layout dropdown also switches back to **Text** for inline conflict actions. Hover over a button for its label. Use **⋮ > Toolbar Position** to place the toolbar in any corner of the editor. ttt remembers this choice across sessions. Find and Replace temporarily hide the toolbar. To set the default for future files, use **Settings > Diff > Merge Conflict View**. Files with missing source versions, binary conflicts, and jj conflicts retain their existing workflow.

Run **Git: Toggle Inline Diff** from the command palette to turn diff mode on or off for any tracked file.

## Explorer Git Status Colors

The file explorer sidebar colors files and folders by their git status: modified files are colored with the theme's `warning` color, new/untracked files with `success`, deleted files with `danger`, and merge-conflicted files with `conflict`. Staged and pending changes share one color by default, since the Changes panel is where staged work is easiest to read. Turning on `explorer.dimStagedGitColors` renders staged changes in a dimmed version of their color, telling the two apart at the cost of a busier sidebar. A folder takes the color of the most attention-worthy change among its descendants, which is how a deletion usually shows: the file itself is gone from disk and has no row, but its folder still carries the `danger` color. This is on by default and can be turned off via `explorer.gitStatusColors` in Settings.

The shared diff reader has two independent presentation choices:

- **Split** places old and new content side by side; **Unified** stacks removals before additions.
- **Changes Only** shows changed hunks and surrounding context; quiet disclosure rows expand omitted context in place. **Full File** shows the complete file with changes highlighted inline.

Diffs read like the editor: the cursor, selection, copy and find work the same way, Ctrl+Home and Ctrl+End jump to the top and bottom, and each side is highlighted as a whole file, so a line inside a multi-line comment or string keeps its colors. In **Changes Only**, gap rows also cover the unchanged lines above the first change and below the last one.

Set global defaults for layout, context, line wrapping, and high contrast from the **Diff Views** submenu under **Options**. The same submenu controls the diff gutter: **Gutter Highlight** colors the line numbers of changed rows and tints their gutter, **Gutter Signs** adds `+` and `−` marks (off by default, since the highlight already shows the change), and **Colored Gutter Signs** draws those marks in the added and removed colors. The adjacent **Git Files** submenu chooses a persisted full-path List (the default) or compact Tree and exposes bulk expansion controls. The Changes panel menu exposes the same choices contextually. Commands applied directly to an open diff override that surface without changing the saved defaults.

Commit History initially shows the 10 most recent commits. Activate **Load older commits…** to append the next bounded page; selecting or scrolling to that row does not load anything by itself.

In commit details and **Git: Open Current Changes**, use **Tab** and **Shift+Tab** to select **Collapse all / Expand all**, file headings, and collapsed context gaps. The selected control is highlighted while the view has focus; **Enter** or **Space** activates it. Arrow keys and Page Up/Down still scroll, and selecting a control keeps your text selection available for copying. **Escape** clears the control selection. When an expanded gap disappears, selection returns to its file heading.

Untracked files open directly in the editor instead of showing a diff.

## Multi-Root Support

When working with multiple folders:

- Changes are grouped by repository, each with its own collapsible Staged/Changes sections
- Each group has a commit input and a menu button for pull/push/sync on that specific repo
- File status badges: **M** (modified), **A** (added), **D** (deleted), **R** (renamed), **U** (untracked)

## Pull Request Review

You can review GitHub pull requests directly in TTT without cloning the branch or switching contexts. Pass a PR URL on the command line:

```sh
ttt https://github.com/owner/repo/pull/123
```

This opens the PR's changed files in the changes panel. Select any file to see its diff with full syntax highlighting.

To review a PR alongside your local repository, pass both:

```sh
ttt . https://github.com/owner/repo/pull/123
```

This gives you the local file tree in the explorer and the PR's changed files in the changes panel, so you can cross-reference the PR against the existing codebase.

## Git Gutter

The line number area displays diff indicators that show which lines have been added, modified, or deleted compared to the staged version of the file (the git index), the same base the **Changes** diff uses. Once you stage a file its markers clear, so the gutter shows only the work you have not staged yet. A file that is not in the index yet marks every line as added, and a file with unresolved merge conflicts is compared against the last commit instead. In files taller than the editor, the changes are also marked on the vertical scrollbar; click a mark to jump there.

## Git Blame

The status bar shows inline blame info for the current line: author, relative time, and commit summary.

## Jujutsu (jj)

TTT also works with [Jujutsu](https://jj-vcs.github.io/jj/) repositories. When a folder is inside a jj workspace and the `jj` binary is on your `PATH`, the changes panel, diffs, commit history, explorer colors, and gutter use jj instead of git. A colocated workspace, which has both `.jj` and `.git`, uses jj. No jj configuration is required.

In a non-colocated jj repository, Explorer doesn't mute ignored files.

jj has no staging area, so the panel shows a single **Changes** section:

- The working-copy commit's changes are listed, including files with recorded conflicts
- The commit input runs `jj commit`, which records every change and starts a new empty change on top
- **`d`**, **`D`**, and **Discard** run `jj restore`, which you can revert with `jj undo`
- Commit history lists the ancestors of the working-copy commit, labeled with their change IDs
- The gutter and diffs compare against the working-copy parent
- The status bar shows the working-copy commit's bookmarks, or its change ID when it has none

Staging, pull, push, sync, and new branch are git operations and are not available in jj workspaces.

Symbolic links in past commits show as empty files in history diffs, because the jj CLI cannot print a link's target. Links in the working copy show their target.
