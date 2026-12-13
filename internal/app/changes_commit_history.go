package app

import (
	"strings"

	"github.com/eugenioenko/ttt/internal/scm"
	"github.com/gdamore/tcell/v3"
)

// Earlier commit messages are recalled with Up/Down in the commit box, like
// shell history. The messages are the subjects of the history pages the panel
// already loads, kept per repository; nothing is stored beyond the session.

func commitMessageSubject(message string) string {
	subject, _, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(subject)
}

func commitMessagesFrom(existing []string, entries []scm.HistoryEntry) []string {
	messages := existing
	for _, entry := range entries {
		subject := commitMessageSubject(entry.Message)
		if subject == "" {
			continue
		}
		if len(messages) > 0 && messages[len(messages)-1] == subject {
			continue
		}
		messages = append(messages, subject)
	}
	return messages
}

type commitHistoryPageState struct {
	anchor  string
	offset  int
	hasMore bool
	refs    map[string]struct{}
}

func cloneCommitHistoryRefs(refs map[string]struct{}) map[string]struct{} {
	if len(refs) == 0 {
		return nil
	}
	cloned := make(map[string]struct{}, len(refs))
	for ref := range refs {
		cloned[ref] = struct{}{}
	}
	return cloned
}

func commitHistoryRefsFrom(entries []scm.HistoryEntry) map[string]struct{} {
	if len(entries) == 0 {
		return nil
	}
	refs := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if entry.Ref != "" {
			refs[entry.Ref] = struct{}{}
		}
	}
	return refs
}

func (cp *ChangesPanel) snapshotCommitHistory(dir string) {
	old := cp.commitMessages[dir]
	cp.commitHistoryMessages = append([]string(nil), old...)
	state := cp.commitPaging[dir]
	cp.commitHistoryAnchor = state.anchor
	cp.commitHistoryOffset = state.offset
	cp.commitHistoryHasMore = state.hasMore
	cp.commitHistoryRefs = cloneCommitHistoryRefs(state.refs)
}

func (cp *ChangesPanel) filterNewRecallEntries(entries []scm.HistoryEntry) []scm.HistoryEntry {
	if len(entries) == 0 {
		return nil
	}
	if cp.commitHistoryRefs == nil {
		cp.commitHistoryRefs = make(map[string]struct{}, len(entries))
	}
	filtered := make([]scm.HistoryEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Ref != "" {
			if _, seen := cp.commitHistoryRefs[entry.Ref]; seen {
				continue
			}
			cp.commitHistoryRefs[entry.Ref] = struct{}{}
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func (cp *ChangesPanel) storeCommitMessages(dir string, entries []scm.HistoryEntry) {
	cp.storeCommitPage(dir, "", entries, false)
}

func (cp *ChangesPanel) storeCommitPage(dir, anchor string, entries []scm.HistoryEntry, hasMore bool) {
	if cp.commitMessages == nil {
		cp.commitMessages = make(map[string][]string)
	}
	if cp.commitPaging == nil {
		cp.commitPaging = make(map[string]commitHistoryPageState)
	}
	// A refresh replacing the list must not move an in-progress recall: the
	// index would then name a different message in the new list. Snapshot the
	// list being recalled from so navigation keeps its position and draft.
	if cp.commitHistoryActive && cp.commitHistoryDir == dir && len(cp.commitHistoryMessages) == 0 {
		if len(cp.commitMessages[dir]) > 0 {
			cp.snapshotCommitHistory(dir)
		}
	}
	cp.commitMessages[dir] = commitMessagesFrom(nil, entries)
	cp.commitPaging[dir] = commitHistoryPageState{
		anchor:  anchor,
		offset:  len(entries),
		hasMore: hasMore,
		refs:    commitHistoryRefsFrom(entries),
	}
}

func (cp *ChangesPanel) appendCommitMessages(dir string, entries []scm.HistoryEntry) {
	state := cp.commitPaging[dir]
	cp.appendCommitPage(dir, state.anchor, state.offset, entries, state.hasMore)
}

func (cp *ChangesPanel) appendCommitPage(dir, anchor string, offset int, entries []scm.HistoryEntry, hasMore bool) {
	if cp.commitMessages == nil {
		cp.commitMessages = make(map[string][]string)
	}
	if cp.commitPaging == nil {
		cp.commitPaging = make(map[string]commitHistoryPageState)
	}
	old := cp.commitMessages[dir]
	cp.commitMessages[dir] = commitMessagesFrom(old, entries)
	state := cp.commitPaging[dir]
	if state.refs == nil {
		state.refs = make(map[string]struct{}, len(entries))
	}
	for _, entry := range entries {
		if entry.Ref != "" {
			state.refs[entry.Ref] = struct{}{}
		}
	}
	state.anchor = anchor
	state.offset = offset + len(entries)
	state.hasMore = hasMore
	cp.commitPaging[dir] = state

	if cp.commitHistoryActive && cp.commitHistoryDir == dir {
		if len(cp.commitHistoryMessages) == 0 && len(old) > 0 {
			cp.snapshotCommitHistory(dir)
		}
		if len(cp.commitHistoryMessages) > 0 && cp.commitHistoryAnchor == anchor && cp.commitHistoryOffset == offset {
			filtered := cp.filterNewRecallEntries(entries)
			cp.commitHistoryMessages = commitMessagesFrom(cp.commitHistoryMessages, filtered)
			cp.commitHistoryOffset = offset + len(entries)
			cp.commitHistoryHasMore = hasMore
		}
	}
}

// commitHistoryTargetDir is the single repository both recall and committing
// from the box target: the selection, else the displayed log, else the first
// group with changes.
func (cp *ChangesPanel) commitHistoryTargetDir() string {
	if dir := cp.selectedGroupDir(); dir != "" {
		return dir
	}
	if cp.logDir != "" {
		return cp.logDir
	}
	for _, g := range cp.groups {
		if len(g.Changes) > 0 {
			return g.Dir
		}
	}
	if len(cp.groups) > 0 {
		return cp.groups[0].Dir
	}
	return ""
}

func (cp *ChangesPanel) resetCommitHistoryNavigation() {
	cp.cancelRecallHistoryRead()
	cp.commitHistoryActive = false
	cp.commitHistoryMessages = nil
	cp.commitHistoryDir = ""
	cp.commitHistoryDraft = ""
	cp.commitHistoryIndex = 0
	cp.commitHistoryAnchor = ""
	cp.commitHistoryOffset = 0
	cp.commitHistoryHasMore = false
	cp.commitHistoryPagePending = false
	cp.commitHistoryRefs = nil
}

func (cp *ChangesPanel) showCommitHistoryEntry(text string) {
	cp.replacingCommitHistory = true
	cp.Input.ReplaceText(text)
	cp.replacingCommitHistory = false
}

// handleCommitHistoryKey walks the target repository's earlier messages. The
// first Up stashes the box's current text (usually empty, straight after a
// commit cleared it) as the draft that Down past the newest message restores.
// Plain arrows only: modified ones stay available for bindings.
func (cp *ChangesPanel) handleCommitHistoryKey(ev *tcell.EventKey) bool {
	var up bool
	switch ev.Key() {
	case tcell.KeyUp:
		up = true
	case tcell.KeyDown:
	default:
		return false
	}
	if ev.Modifiers() != tcell.ModNone {
		return false
	}
	dir := cp.commitHistoryTargetDir()
	if cp.commitHistoryActive && cp.commitHistoryDir != dir {
		cp.resetCommitHistoryNavigation()
	}
	messages := cp.commitMessages[dir]
	if cp.commitHistoryActive && len(cp.commitHistoryMessages) > 0 {
		messages = cp.commitHistoryMessages
	}
	if len(messages) == 0 {
		return true
	}
	if cp.commitHistoryActive && len(cp.commitHistoryMessages) == 0 {
		cp.snapshotCommitHistory(dir)
	}
	if cp.commitHistoryActive && cp.commitHistoryIndex >= len(messages) {
		cp.commitHistoryIndex = len(messages) - 1
	}
	if up {
		if !cp.commitHistoryActive {
			cp.commitHistoryDraft = cp.Input.Text()
			cp.commitHistoryDir = dir
			cp.snapshotCommitHistory(dir)
			cp.commitHistoryIndex = 0
			cp.commitHistoryActive = true
		} else if cp.commitHistoryIndex < len(messages)-1 {
			cp.commitHistoryIndex++
		} else {
			if dir == cp.logDir && cp.commitHistoryAnchor == cp.logAnchor && cp.commitHistoryOffset == cp.logOffset {
				cp.loadOlderHistory()
			} else if cp.commitHistoryDir == dir && cp.commitHistoryHasMore && cp.commitHistoryAnchor != "" {
				cp.loadOlderRecallHistory()
			}
			return true
		}
		cp.showCommitHistoryEntry(messages[cp.commitHistoryIndex])
		return true
	}
	if !cp.commitHistoryActive {
		return true
	}
	cp.commitHistoryIndex--
	if cp.commitHistoryIndex < 0 {
		draft := cp.commitHistoryDraft
		cp.resetCommitHistoryNavigation()
		cp.showCommitHistoryEntry(draft)
		return true
	}
	cp.showCommitHistoryEntry(messages[cp.commitHistoryIndex])
	return true
}
