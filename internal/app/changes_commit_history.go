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

func (cp *ChangesPanel) storeCommitMessages(dir string, entries []scm.HistoryEntry) {
	if cp.commitMessages == nil {
		cp.commitMessages = make(map[string][]string)
	}
	// A refresh replacing the list must not move an in-progress recall: the
	// index would then name a different message in the new list. Snapshot the
	// list being recalled from so navigation keeps its position and draft.
	if cp.commitHistoryActive && cp.commitHistoryDir == dir && len(cp.commitHistoryMessages) == 0 {
		if old := cp.commitMessages[dir]; len(old) > 0 {
			cp.commitHistoryMessages = append([]string(nil), old...)
		}
	}
	cp.commitMessages[dir] = commitMessagesFrom(nil, entries)
}

func (cp *ChangesPanel) appendCommitMessages(dir string, entries []scm.HistoryEntry) {
	if cp.commitMessages == nil {
		cp.commitMessages = make(map[string][]string)
	}
	old := cp.commitMessages[dir]
	cp.commitMessages[dir] = commitMessagesFrom(old, entries)
	if cp.commitHistoryActive && cp.commitHistoryDir == dir {
		if len(cp.commitHistoryMessages) == 0 && len(old) > 0 {
			cp.commitHistoryMessages = append([]string(nil), old...)
		}
		if len(cp.commitHistoryMessages) > 0 {
			cp.commitHistoryMessages = commitMessagesFrom(cp.commitHistoryMessages, entries)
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
	cp.commitHistoryActive = false
	cp.commitHistoryMessages = nil
	cp.commitHistoryDir = ""
	cp.commitHistoryDraft = ""
	cp.commitHistoryIndex = 0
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
		cp.commitHistoryMessages = append([]string(nil), messages...)
	}
	if cp.commitHistoryActive && cp.commitHistoryIndex >= len(messages) {
		cp.commitHistoryIndex = len(messages) - 1
	}
	if up {
		if !cp.commitHistoryActive {
			cp.commitHistoryDraft = cp.Input.Text()
			cp.commitHistoryDir = dir
			cp.commitHistoryMessages = append([]string(nil), messages...)
			cp.commitHistoryIndex = 0
			cp.commitHistoryActive = true
		} else if cp.commitHistoryIndex < len(messages)-1 {
			cp.commitHistoryIndex++
		} else {
			if dir == cp.logDir {
				cp.loadOlderHistory()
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
