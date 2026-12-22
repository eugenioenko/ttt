package ui

import (
	"fmt"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

type ReferenceItem struct {
	File string
	Line int
	Col  int
	Text string
}

type ReferencesWidget struct {
	BaseWidget
	Items      []ReferenceItem
	selected   int
	scrollTop  int
	OnNavigate func(file string, line, col int)
}

func NewReferencesWidget() *ReferencesWidget {
	return &ReferencesWidget{}
}

func (r *ReferencesWidget) Focusable() bool { return true }

func (r *ReferencesWidget) SetItems(items []ReferenceItem) {
	r.Items = items
	r.selected = 0
	r.scrollTop = 0
}

// UpdateItems replaces the items for the same search, preserving the
// selected destination (by file/line/col) and viewport where possible.
func (r *ReferencesWidget) UpdateItems(items []ReferenceItem) {
	selected := -1
	if r.selected >= 0 && r.selected < len(r.Items) {
		dest := r.Items[r.selected]
		for i, item := range items {
			if item.File == dest.File && item.Line == dest.Line && item.Col == dest.Col {
				selected = i
				break
			}
		}
	}
	r.Items = items
	if len(items) == 0 {
		r.selected = 0
		r.scrollTop = 0
		return
	}
	if selected >= 0 {
		r.selected = selected
	} else if r.selected >= len(items) {
		r.selected = len(items) - 1
	}
	if r.selected < 0 {
		r.selected = 0
	}
	if r.scrollTop >= len(items) {
		r.scrollTop = len(items) - 1
	}
	if r.scrollTop < 0 {
		r.scrollTop = 0
	}
}

func (r *ReferencesWidget) Render(surface Surface) {
	w, h := surface.Size()

	if len(r.Items) == 0 {
		msg := i18n.Text("references.noReferences")
		surface.DrawText(1, 0, msg, w, term.StyleMuted)
		return
	}

	if r.scrollTop > r.selected {
		r.scrollTop = r.selected
	}
	if r.selected >= r.scrollTop+h {
		r.scrollTop = r.selected - h + 1
	}

	for y := 0; y < h; y++ {
		idx := r.scrollTop + y
		if idx >= len(r.Items) {
			break
		}
		item := r.Items[idx]

		style := term.StyleDefault
		if idx == r.selected {
			style = term.StyleSidebarSelected
		}

		for x := 0; x < w; x++ {
			surface.SetCell(x, y, term.Cell{Ch: ' ', Style: style})
		}

		x := 1

		loc := fmt.Sprintf("%s:%d:%d", filepath.Base(item.File), item.Line+1, item.Col+1)
		x = surface.DrawText(x, y, loc, w, style) + 1

		textStyle := style
		if idx != r.selected {
			textStyle = term.StyleMuted
		}
		if x < w-1 {
			surface.DrawText(x, y, item.Text, w-1, textStyle)
		}
	}
}

func (r *ReferencesWidget) HandleEvent(ev tcell.Event) EventResult {
	switch tev := ev.(type) {
	case *tcell.EventKey:
		switch tev.Key() {
		case tcell.KeyUp:
			if r.selected > 0 {
				r.selected--
			}
			return EventConsumed
		case tcell.KeyDown:
			if r.selected < len(r.Items)-1 {
				r.selected++
			}
			return EventConsumed
		case tcell.KeyEnter:
			if r.selected < len(r.Items) && r.OnNavigate != nil {
				item := r.Items[r.selected]
				r.OnNavigate(item.File, item.Line, item.Col)
			}
			return EventConsumed
		}
	case *tcell.EventMouse:
		btn := tev.Buttons()
		_, my := tev.Position()
		rect := r.GetRect()
		row := my - rect.Y
		idx := r.scrollTop + row
		if btn&tcell.Button1 != 0 && idx >= 0 && idx < len(r.Items) {
			r.selected = idx
			if r.OnNavigate != nil {
				item := r.Items[r.selected]
				r.OnNavigate(item.File, item.Line, item.Col)
			}
			return EventConsumed
		}
		if btn&tcell.WheelUp != 0 {
			if r.scrollTop > 0 {
				r.scrollTop--
			}
			return EventConsumed
		}
		if btn&tcell.WheelDown != 0 {
			if r.scrollTop < len(r.Items)-1 {
				r.scrollTop++
			}
			return EventConsumed
		}
	}
	return EventIgnored
}
