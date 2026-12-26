package ui

import (
	"sort"
	"strings"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"

	"github.com/gdamore/tcell/v3"
)

type CompletionKind int

const (
	CompletionFunction CompletionKind = iota
	CompletionMethod
	CompletionVariable
	CompletionConstant
	CompletionType
	CompletionField
	CompletionKeyword
	CompletionSnippet
	CompletionModule
)

func (k CompletionKind) iconName() icons.Name {
	switch k {
	case CompletionFunction, CompletionMethod:
		return icons.Function
	case CompletionConstant:
		return icons.Constant
	case CompletionType:
		return icons.Class
	case CompletionField:
		return icons.Field
	case CompletionKeyword:
		return icons.Keyword
	case CompletionSnippet:
		return icons.Snippet
	case CompletionModule:
		return icons.Module
	default:
		return icons.Variable
	}
}

func (k CompletionKind) Symbol(mode string) rune {
	if !icons.IsNerd(mode) {
		return '■'
	}
	return []rune(icons.Get(mode, k.iconName()))[0]
}

func (k CompletionKind) Style() term.Style {
	switch k {
	case CompletionFunction:
		return term.StyleSyntaxFunction
	case CompletionMethod:
		return term.StyleSyntaxBuiltin
	case CompletionVariable:
		return term.StyleSyntaxVariable
	case CompletionConstant:
		return term.StyleSyntaxNumber
	case CompletionType:
		return term.StyleSyntaxType
	case CompletionField:
		return term.StyleSyntaxTag
	case CompletionKeyword:
		return term.StyleSyntaxKeyword
	case CompletionSnippet:
		return term.StyleSyntaxString
	case CompletionModule:
		return term.StyleSyntaxComment
	default:
		return term.StyleSyntaxVariable
	}
}

type AdditionalEdit struct {
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
	NewText   string
}

type CompletionItem struct {
	SourceIndex      int
	Label            string
	Detail           string
	InsertText       string
	InsertTextFormat int
	InsertTextMode   int
	FilterText       string
	FilterPrefix     string
	FilterPrefixOpt  bool
	SortText         string
	Kind             CompletionKind
	AdditionalEdits  []AdditionalEdit
}

func FilterCompletions(items []CompletionItem, prefix string) []CompletionItem {
	filtered := make([]CompletionItem, 0, len(items))
	for _, it := range items {
		if completionMatches(strings.ToLower(completionFilterText(it)), strings.ToLower(it.FilterPrefix), strings.ToLower(prefix), it.FilterPrefixOpt) {
			filtered = append(filtered, it)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return completionLess(filtered[i], filtered[j], prefix)
	})
	return filtered
}

func completionMatches(text, fixed, typed string, fixedOptional bool) bool {
	if fixed == "" && typed != "" {
		// JSON servers name a key "\"color\"" even before its quote is typed.
		text = strings.TrimLeft(text, "\"'")
	}
	return strings.HasPrefix(text, fixed+typed) || fixedOptional && strings.HasPrefix(text, typed)
}

func completionFilterText(it CompletionItem) string {
	if it.FilterText != "" {
		return it.FilterText
	}
	return it.Label
}

func completionSortKey(it CompletionItem) string {
	if it.SortText != "" {
		return it.SortText
	}
	return it.Label
}

// completionRank puts items that match more than the identifier, such as all of
// "on:cli", first, and then the exact name, so that accepting a finished word
// does not replace it with a longer one. A name that only filters like the word,
// such as "le(as PartialOrd)", keeps the server's order.
func completionRank(it CompletionItem, prefix string) int {
	if prefix == "" {
		return 0
	}
	wholeWord := strings.ContainsFunc(it.FilterPrefix, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	exact := it.Label == it.FilterPrefix+prefix || it.FilterPrefixOpt && it.Label == prefix
	switch {
	case wholeWord && exact:
		return 0
	case wholeWord:
		return 1
	case exact:
		return 2
	}
	return 3
}

// completionLess keeps the server's sortText ranking within a rank and breaks
// ties by how well each item matches what was typed.
func completionLess(a, b CompletionItem, prefix string) bool {
	if ra, rb := completionRank(a, prefix), completionRank(b, prefix); ra != rb {
		return ra < rb
	}
	ka, kb := completionSortKey(a), completionSortKey(b)
	if a.SortText == "" && b.SortText == "" {
		// Label fallback: compare without case so "String" and "string" tie
		// and fall through to the tie-breaks below.
		ka, kb = strings.ToLower(ka), strings.ToLower(kb)
	}
	if ka != kb {
		return ka < kb
	}
	if prefix != "" {
		ca := completionMatches(completionFilterText(a), a.FilterPrefix, prefix, a.FilterPrefixOpt)
		cb := completionMatches(completionFilterText(b), b.FilterPrefix, prefix, b.FilterPrefixOpt)
		if ca != cb {
			return ca
		}
	}
	if la, lb := len(a.Label), len(b.Label); la != lb {
		return la < lb
	}
	if la, lb := strings.ToLower(a.Label), strings.ToLower(b.Label); la != lb {
		return la < lb
	}
	return a.Label < b.Label
}

type AutocompleteWidget struct {
	BaseWidget
	Items       []CompletionItem
	Selected    int
	scrollTop   int
	AnchorX     int
	AnchorY     int
	MaxVisible  int
	Borders     *term.BorderSet
	Icons       string
	OnSelect    func(item CompletionItem)
	OnDismiss   func()
	OnAutoEnter func(CompletionItem, *tcell.EventKey) EventResult
	firstEvent  bool
	scrollbar   Scrollbar
}

const defaultMaxVisible = 10

func NewAutocompleteWidget(items []CompletionItem, x, y int) *AutocompleteWidget {
	return &AutocompleteWidget{
		Items:      items,
		AnchorX:    x,
		AnchorY:    y,
		MaxVisible: defaultMaxVisible,
		firstEvent: true,
	}
}

func (a *AutocompleteWidget) Focusable() bool { return false }

func (a *AutocompleteWidget) SetItems(items []CompletionItem) {
	a.Items = items
	if a.Selected >= len(items) {
		a.Selected = 0
	}
	a.scrollTop = 0
	a.ensureVisible()
}

func (a *AutocompleteWidget) visibleCount() int {
	if len(a.Items) < a.MaxVisible {
		return len(a.Items)
	}
	return a.MaxVisible
}

func (a *AutocompleteWidget) menuWidth() int {
	maxW, maxLabelW := 0, 0
	for _, it := range a.Items {
		w := textwidth.String(it.Label) + 5
		maxLabelW = max(maxLabelW, w)
		if it.Detail != "" {
			w += textwidth.String(it.Detail) + 2
		}
		if w > maxW {
			maxW = w
		}
	}
	if maxW < 12 {
		maxW = 12
	}
	return min(maxW, max(60, maxLabelW))
}

func (a *AutocompleteWidget) ensureVisible() {
	vis := a.visibleCount()
	if vis == 0 {
		return
	}
	if a.Selected < a.scrollTop {
		a.scrollTop = a.Selected
	}
	if a.Selected >= a.scrollTop+vis {
		a.scrollTop = a.Selected - vis + 1
	}
}

func (a *AutocompleteWidget) Render(surface Surface) {
	if len(a.Items) == 0 {
		return
	}
	sw, sh := surface.Size()
	if sw < 2 {
		a.scrollbar = Scrollbar{}
		a.SetRect(Rect{})
		return
	}

	vis := a.visibleCount()
	menuW := a.menuWidth()
	hasScroll := len(a.Items) > vis && sw >= 3
	if hasScroll {
		menuW++
	}
	menuW = min(menuW, sw)
	menuH := vis + 2

	x := a.AnchorX
	if x+menuW > sw {
		x = sw - menuW
	}
	if x < 0 {
		x = 0
	}

	spaceBelow := sh - (a.AnchorY + 1)
	spaceAbove := a.AnchorY

	y := a.AnchorY + 1
	if menuH > spaceBelow && menuH <= spaceAbove {
		y = a.AnchorY - menuH
		if y < 0 {
			y = 0
		}
	}

	b := term.SingleBorderSet()
	if a.Borders != nil {
		b = *a.Borders
	}
	surface.DrawBorder(x, y, menuW, menuH, b, term.StyleBorder)

	contentW := menuW - 2
	if hasScroll {
		contentW--
	}
	contentEnd := x + 1 + contentW
	clipEnd := min(contentEnd, sw)

	for i := 0; i < vis; i++ {
		idx := a.scrollTop + i
		if idx >= len(a.Items) {
			break
		}
		it := a.Items[idx]
		row := y + 1 + i

		style := term.StylePaletteItem
		if idx == a.Selected {
			style = term.StylePaletteSelected
		}

		surface.ClearRect(x+1, row, menuW-2, 1, style)
		iconCell := term.Cell{Ch: it.Kind.Symbol(a.Icons), Style: it.Kind.Style()}
		if idx == a.Selected {
			iconCell.BgStyle = term.StylePaletteSelected
		}
		if x+2+textwidth.Rune(iconCell.Ch) <= clipEnd {
			surface.SetCell(x+2, row, iconCell)
		}
		labelX := x + 4
		labelW := max(0, clipEnd-labelX)
		detail := ""
		if it.Detail != "" {
			nameW := textwidth.String(it.Label)
			minDetailW := min(10, labelW-min(10, nameW)-1)
			detail = textwidth.Truncate(it.Detail, max(0, minDetailW, labelW-nameW-1), "…")
		}
		detailW := textwidth.String(detail)
		if detailW > 0 {
			labelW -= detailW + 1
		}
		if labelW > 0 {
			label := textwidth.Truncate(it.Label, labelW, "…")
			surface.DrawText(labelX, row, label, labelX+labelW, style)
		}

		if detailW > 0 {
			detailX := contentEnd - detailW
			cell := term.Cell{Style: term.StyleSyntaxComment}
			if idx == a.Selected {
				cell.BgStyle = term.StylePaletteSelected
			}
			for _, ch := range detail {
				w := textwidth.Rune(ch)
				if detailX+w > clipEnd {
					break
				}
				cell.Ch = ch
				surface.SetCell(detailX, row, cell)
				detailX += w
			}
		}
	}

	ox, oy := surface.Origin()
	if hasScroll {
		a.scrollbar.Height = vis
		a.scrollbar.TotalItems = len(a.Items)
		a.scrollbar.TopItem = a.scrollTop
		a.scrollbar.X = ox + x + menuW - 2
		a.scrollbar.Y = oy + y + 1
		a.scrollbar.Render(surface, x+menuW-2, y+1)
	} else {
		a.scrollbar = Scrollbar{}
	}

	a.SetRect(Rect{X: ox + x, Y: oy + y, W: menuW, H: menuH})
}

func (a *AutocompleteWidget) HandleEvent(ev tcell.Event) EventResult {
	switch tev := ev.(type) {
	case *tcell.EventKey:
		switch tev.Key() {
		case tcell.KeyEscape:
			if a.OnDismiss != nil {
				a.OnDismiss()
			}
			return EventConsumed
		case tcell.KeyUp:
			a.moveSelection(-1)
			return EventConsumed
		case tcell.KeyDown:
			a.moveSelection(1)
			return EventConsumed
		case tcell.KeyEnter, tcell.KeyTab:
			if a.Selected >= 0 && a.Selected < len(a.Items) {
				if tev.Key() == tcell.KeyEnter && a.OnAutoEnter != nil {
					return a.OnAutoEnter(a.Items[a.Selected], tev)
				}
				if a.OnSelect != nil {
					a.OnSelect(a.Items[a.Selected])
				}
			}
			return EventConsumed
		}
		return EventIgnored

	case *tcell.EventMouse:
		btn := tev.Buttons()
		mx, my := tev.Position()
		r := a.GetRect()

		if a.firstEvent {
			a.firstEvent = false
			return EventConsumed
		}

		if btn&tcell.WheelUp != 0 {
			if a.scrollTop > 0 {
				a.scrollTop--
			}
			return EventConsumed
		}
		if btn&tcell.WheelDown != 0 {
			max := len(a.Items) - a.visibleCount()
			if a.scrollTop < max {
				a.scrollTop++
			}
			return EventConsumed
		}

		if newTop, consumed := a.scrollbar.HandleEvent(ev); consumed {
			a.scrollTop = newTop
			return EventConsumed
		}

		if btn&tcell.Button1 != 0 {
			if mx < r.X || mx >= r.X+r.W || my < r.Y || my >= r.Y+r.H {
				if a.OnDismiss != nil {
					a.OnDismiss()
				}
				return EventConsumed
			}
			itemIdx := my - r.Y - 1 + a.scrollTop
			if itemIdx >= 0 && itemIdx < len(a.Items) {
				a.Selected = itemIdx
				if a.OnSelect != nil {
					a.OnSelect(a.Items[a.Selected])
				}
			}
			return EventConsumed
		}

		if btn == tcell.ButtonNone {
			if mx >= r.X && mx < r.X+r.W && my >= r.Y && my < r.Y+r.H {
				itemIdx := my - r.Y - 1 + a.scrollTop
				if itemIdx >= 0 && itemIdx < len(a.Items) && itemIdx != a.Selected {
					a.OnAutoEnter = nil
					a.Selected = itemIdx
				}
				return EventConsumed
			}
		}
	}
	return EventIgnored
}

func (a *AutocompleteWidget) moveSelection(dir int) {
	n := len(a.Items)
	if n == 0 {
		return
	}
	a.OnAutoEnter = nil
	a.Selected += dir
	if a.Selected < 0 {
		a.Selected = 0
	}
	if a.Selected >= n {
		a.Selected = n - 1
	}
	a.ensureVisible()
}
