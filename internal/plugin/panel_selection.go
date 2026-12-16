package plugin

import (
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func isCopyKey(ev *tcell.EventKey, p *Plugin) bool {
	var modifiers *tcell.ModMask
	if p != nil {
		modifiers = p.ControlModifiers
	}
	return term.ControlKeyMatches(ev, tcell.KeyCtrlC, modifiers)
}
