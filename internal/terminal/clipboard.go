package terminal

import (
	"encoding/base64"
	"strings"

	xterm "github.com/eugenioenko/xterm-go"
)

// OSC 52 runs on the PTY read goroutine with t.mu held; the copy is only
// recorded here and applied by the UI thread through TakeClipboard.
func (t *Terminal) watchClipboard() {
	t.term.RegisterOscHandler(52, xterm.NewOscStringHandler(func(data string) bool {
		targets, payload, ok := strings.Cut(data, ";")
		if !ok || payload == "?" || targets != "" && !strings.ContainsAny(targets, "cs") {
			return true
		}
		text, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(text) == 0 {
			return true
		}
		t.clipboard = string(text)
		t.hasClipboard = true
		return true
	}))
}

// TakeClipboard returns the latest text a program copied with OSC 52 since the last call.
func (t *Terminal) TakeClipboard() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	text, ok := t.clipboard, t.hasClipboard
	t.clipboard, t.hasClipboard = "", false
	return text, ok
}
