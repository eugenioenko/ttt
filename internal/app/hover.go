package app

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

const hoverGraceMargin = 3

type hoverKey struct {
	Path, Language, Diagnostic  string
	IncludeLSP                  bool
	Line, Col, AnchorX, AnchorY int
	Version                     uint64
	Manager                     *lsp.Manager
	Debug                       debugHover
}

type hoverState struct {
	task      *asynctask.Task[string]
	delay     time.Duration
	debug     bool
	button    *widgets.ButtonWidget
	mergeHint ui.HitRegion
	blame     ui.HitRegion
	tab       tabHoverKey
}

type tabHoverKey struct {
	Group            *ui.EditorGroupWidget
	Index            int
	Name             string
	AnchorX, AnchorY int
}

func (a *App) hoverDiagnostic(line, col int) string {
	if a.EditorGroup.Editor != nil {
		if d := a.EditorGroup.Editor.DiagnosticAt(line, col); d != nil {
			return d.Message
		}
	}
	return ""
}

func (a *App) ShowCursorHover() {
	path, lang := a.editorPathLang()
	line, col := a.EditorGroup.ActiveCursor()
	ax, ay, _ := a.EditorGroup.CursorPosition()
	a.RequestHover(path, lang, line, col, ax, ay, a.hoverDiagnostic(line, col))
}

func (a *App) RequestHover(path, lang string, line, col, anchorX, anchorY int, diagText string) {
	if a.hover.task != nil {
		a.hover.task.Invalidate()
	}
	a.scheduleHover(path, lang, line, col, anchorX, anchorY, diagText, true)
	if a.hover.task != nil {
		a.hover.task.Flush()
	}
}

func (a *App) scheduleHover(path, lang string, line, col, anchorX, anchorY int, diagText string, includeLSP bool) {
	if a.EditorGroup.ActiveBuffer() == nil || a.EditorGroup.IsActiveVirtual() {
		a.DismissHover()
		return
	}
	if a.hover.tab.Group != nil {
		a.DismissHover()
	}
	a.ensureHoverTask()
	debug := a.sourceDebugHover(path, line, col)
	source := documentRead{}
	if includeLSP {
		source = a.documentRead(path, lang)
	} else if debug.session == nil {
		a.DismissHover()
		return
	} else {
		diagText = ""
	}
	a.hover.debug = debug.session != nil
	key := hoverKey{Path: path, Language: lang, IncludeLSP: includeLSP,
		Line: line, Col: a.lspColumn(path, line, col), AnchorX: anchorX, AnchorY: anchorY, Diagnostic: diagText,
		Version: a.EditorGroup.ActiveBuffer().Version(), Manager: a.LspManager, Debug: debug}
	post := a.tasks.post
	var shown string
	show := func(text string) {
		// Reloads and async edits can change the buffer without a mouse event.
		buf := a.EditorGroup.ActiveBuffer()
		if buf == nil || a.EditorGroup.ActiveFilePath() != key.Path || buf.Version() != key.Version || (len(source.targets) > 0 && !source.current(a)) {
			return
		}
		if shown != text || text == "" {
			shown = text
			a.EditorGroup.Hover = nil
			a.ShowHover(text, key.AnchorX, key.AnchorY)
		}
	}
	a.hover.task.ScheduleKey(key, func(ctx context.Context) (string, error) {
		return a.readHover(ctx, key, source, func(text string) {
			if post != nil {
				_ = post(func() {
					if ctx.Err() == nil {
						show(text)
					}
				})
			}
		})
	}, func(text string, err error) {
		if err == nil {
			show(text)
		}
	})
	if h := a.EditorGroup.Hover; h != nil && a.hover.task.Pending() && (h.AnchorX != anchorX || h.AnchorY != anchorY) {
		a.EditorGroup.Hover = nil
	}
}

func (a *App) ensureHoverTask() {
	delay := a.Settings.LSP.HoverDelay
	if delay <= 0 {
		delay = 400
	}
	wait := time.Duration(delay) * time.Millisecond
	if a.hover.task == nil || a.hover.delay != wait {
		if a.hover.task != nil {
			a.hover.task.Close()
		}
		a.hover.task = NewTask[string](a, asynctask.TaskOptions{Delay: wait})
		a.hover.delay = wait
	}
}

func (a *App) mergeHintAt(x, y int) (string, ui.HitRegion) {
	if a.Root.MergeToolbar.Contains(x, y) {
		return a.Root.MergeToolbar.HintAt(x, y)
	}
	if a.Root.DebugToolbar.Contains(x, y) {
		return "", ui.HitRegion{}
	}
	for _, g := range a.editorGroups() {
		if g != nil && g.GetRect().Contains(x, y) {
			return g.MergeHeaderHintAt(x, y)
		}
	}
	return "", ui.HitRegion{}
}

// TrackMouseHover shows, keeps or dismisses hover popups for a mouse event
// before it is routed to the widget tree.
func (a *App) TrackMouseHover(ev *tcell.EventMouse) {
	if a.blame.popup != nil {
		return
	}
	mx, my := ev.Position()
	btn := ev.Buttons()
	if a.hover.blame.W != 0 && a.isMouseInsideHover(mx, my) {
		return
	}
	if btn == 0 && !a.Root.HasOverlay() && !a.Root.PointerCaptureActive() {
		if text, hit, ok := a.blameHintAt(mx, my); ok {
			if a.hover.blame != hit {
				a.DismissHover()
				a.ensureHoverTask()
				a.hover.blame = hit
				info := a.blame.info
				a.hover.task.ScheduleKey(hit, func(context.Context) (string, error) { return text, nil }, func(hoverText string, err error) {
					if err == nil && !a.Root.HasOverlay() && a.hover.blame == hit && a.blame.info == info {
						a.EditorGroup.Hover = a.newBlameHover(hoverText, info, hit.X, hit.Y)
					}
				})
			}
			return
		}
		if label, hit := a.mergeHintAt(mx, my); label != "" {
			if a.hover.mergeHint != hit {
				a.DismissHover()
				a.ensureHoverTask()
				a.hover.mergeHint = hit
				a.hover.task.ScheduleKey(hit, func(context.Context) (string, error) { return escapeMarkdown(label), nil }, func(text string, err error) {
					current, region := a.mergeHintAt(mx, my)
					if err == nil && !a.Root.HasOverlay() && current == label && region == hit && a.hover.mergeHint == hit {
						h := ui.NewHoverWidget(text, hit.X, hit.Y)
						h.Borders = a.Borders
						h.BelowToolbar = true
						a.Root.ButtonHover = h
					}
				})
			}
			return
		}
	}
	if btn == 0 {
		if !a.Root.HasOverlay() && a.Root.MergeToolbar.Contains(mx, my) {
			a.DismissHover()
			return
		}
		if b := a.debugButtonAt(mx, my); b != nil {
			if a.hover.button != b {
				a.DismissHover()
				a.ensureHoverTask()
				a.hover.button = b
				label := b.Config.Label
				key := a.KeyFor(b.Config.Command)
				if key == "" {
					switch b.Config.Command {
					case "debug.continue":
						key = a.KeyFor("debug.startOrContinue")
					case "debug.detach":
						key = a.KeyFor("debug.stop")
					}
				}
				if key != "" {
					label += " (" + key + ")"
				}
				a.hover.task.ScheduleKey(b, func(context.Context) (string, error) { return escapeMarkdown(label), nil }, func(text string, err error) {
					if err == nil && a.hover.button == b && a.debugButtonAt(mx, my) == b {
						rect := b.GetRect()
						a.Root.ButtonHover = ui.NewHoverWidget(text, rect.X, rect.Y)
						a.Root.ButtonHover.Borders = a.Borders
					}
				})
			}
			return
		}
	}
	if a.hover.button != nil || a.hover.mergeHint.W != 0 || a.hover.blame.W != 0 {
		a.DismissHover()
	}
	// Dismiss before routing: an existing hover can consume the Ctrl mouse event.
	if term.ControlModifierHeld(ev.Modifiers(), &a.Root.ControlModifiers) {
		for _, group := range a.editorGroups() {
			if group.GetRect().Contains(mx, my) {
				a.DismissHover()
				return
			}
		}
	}
	if btn == 0 && a.checkTabHover(mx, my) {
		return
	} else if btn != 0 && a.hover.tab.Group != nil && !a.isMouseInsideHover(mx, my) {
		a.DismissHover()
	} else if hover := a.hoverEditorGroup().Hover; hover == nil {
		if btn == 0 {
			a.checkMouseHover(mx, my)
		}
	} else if !hover.IsDragging() {
		if a.keepInlayHover(mx, my) {
			return
		}
		if btn == 0 && a.onInlayPreview(mx, my) && (a.inlayHints.tooltipOpen() || !a.isMouseOverHover(mx, my)) {
			a.DismissHover()
			a.showInlayHintHover(mx, my)
			return
		}
		if !a.isMouseOverHover(mx, my) {
			a.DismissHover()
		}
	}
}

func (a *App) debugButtonAt(x, y int) *widgets.ButtonWidget {
	p := a.debugger.panel
	if p.toolbar == nil || !p.controls.active || !a.Sidebar.Visible || a.Sidebar.ActivePanel != "debug" || a.Root.HasOverlay() || !p.toolbar.GetRect().Contains(x, y) {
		return nil
	}
	for _, child := range p.toolbar.Children {
		if b, ok := child.(*widgets.ButtonWidget); ok && b.GetRect().Contains(x, y) {
			return b
		}
	}
	return nil
}

// showInlayHintHover shows the tooltip of the inline preview under the pointer,
// resolving it first when the server left it for inlayHint/resolve. It reports
// whether the pointer is on a preview, which has no buffer position to hover.
func (a *App) showInlayHintHover(mx, my int) bool {
	line, col, offset, ok := a.EditorGroup.Editor.PreviewAt(mx, my)
	if !ok {
		return false
	}
	path := a.EditorGroup.ActiveFilePath()
	hint, hintOffset, ok := a.inlayHints.HintAt(path, line, col, offset)
	if !ok {
		a.DismissHover()
		return true
	}
	if text := hintTooltip(hint, hintOffset); text != "" {
		a.DismissHover()
		a.ShowHover(text, mx, my)
		a.inlayHints.showPart(inlayHoverPart{path: path, anchor: [2]int{line, col},
			start: offset - hintOffset, part: hintPart(hint, hintOffset)})
		return true
	}
	// A pending buffer hover must not replace the preview while its tooltip is
	// resolving; the hint's own tooltip task keeps running for this hint.
	if a.hover.task != nil {
		a.hover.task.Stop()
	}
	a.inlayHints.ShowTooltip(path, [2]int{line, col}, hint, offset-hintOffset, hintOffset, mx, my)
	return true
}

// inlayPartAt returns the preview part under a screen point, identifying the
// tooltip that belongs to it.
func (a *App) inlayPartAt(mx, my int) (inlayHoverPart, bool) {
	if a.EditorGroup == nil || a.EditorGroup.Editor == nil {
		return inlayHoverPart{}, false
	}
	line, col, offset, ok := a.EditorGroup.Editor.PreviewAt(mx, my)
	if !ok {
		return inlayHoverPart{}, false
	}
	path := a.EditorGroup.ActiveFilePath()
	hint, hintOffset, ok := a.inlayHints.HintAt(path, line, col, offset)
	if !ok {
		return inlayHoverPart{}, false
	}
	return inlayHoverPart{path: path, anchor: [2]int{line, col},
		start: offset - hintOffset, part: hintPart(hint, hintOffset)}, true
}

// keepInlayHover reports whether the open tooltip already belongs to the
// preview part under the pointer.
func (a *App) keepInlayHover(mx, my int) bool {
	part, ok := a.inlayPartAt(mx, my)
	return ok && a.inlayHints.hoveringPart(part)
}

// onInlayPreview reports whether the pointer is on inline preview text.
func (a *App) onInlayPreview(mx, my int) bool {
	if a.EditorGroup == nil || a.EditorGroup.Editor == nil {
		return false
	}
	_, _, _, ok := a.EditorGroup.Editor.PreviewAt(mx, my)
	return ok
}

func (a *App) checkMouseHover(mx, my int) {
	includeLSP := a.Settings.LSP.IsHoverEnabled()
	if a.EditorGroup.Editor == nil || (!includeLSP && a.activeDebugPeer() == nil) {
		a.DismissHover()
		return
	}
	if a.showInlayHintHover(mx, my) {
		return
	}
	a.inlayHints.DismissHover()
	line, col, ok := a.EditorGroup.Editor.TextPosAt(mx, my)
	if !ok {
		a.DismissHover()
		return
	}
	path, lang := a.editorPathLang()
	a.scheduleHover(path, lang, line, col, mx, my, a.hoverDiagnostic(line, col), includeLSP)
}

func (a *App) ShowHover(text string, anchorX, anchorY int) {
	if text != "" {
		a.EditorGroup.Hover = ui.NewHoverWidget(text, anchorX, anchorY, &a.Root.ControlModifiers)
	}
}

func (a *App) hoverEditorGroup() *ui.EditorGroupWidget {
	if a.hover.tab.Group != nil {
		return a.hover.tab.Group
	}
	return a.EditorGroup
}

func (a *App) isMouseOverHover(mx, my int) bool {
	h := a.hoverEditorGroup().Hover
	if h == nil {
		return false
	}
	r := h.GetRect()
	m := hoverGraceMargin
	return mx >= r.X-m && mx < r.X+r.W+m && my >= r.Y-m && my < r.Y+r.H+m
}

// checkTabHover handles pointer motion for cut tab names and reports whether
// the pointer is on the tab bar. A tab popup has no grace margin: moving to
// another tab or off the tab bar (other than onto the popup) dismisses it.
func (a *App) checkTabHover(mx, my int) bool {
	if a.isMouseInsideHover(mx, my) {
		return false
	}
	group := a.editorTabGroupAt(mx, my)
	if group == nil {
		if a.hover.tab.Group != nil {
			a.DismissHover()
		}
		return false
	}
	index, name, ax, ay, ok := group.TabBar.CutTabAt(mx, my)
	if !ok {
		name, ax, ay, ok = group.TabBar.PreviewHintAt(mx, my)
		index = -1
	}
	key := tabHoverKey{Group: group, Index: index, Name: name, AnchorX: ax, AnchorY: ay}
	if ok && a.hover.tab == key &&
		(group.Hover != nil || (a.hover.task != nil && a.hover.task.Pending())) {
		return true
	}
	a.DismissHover()
	if ok {
		a.scheduleTabHover(key)
	}
	return true
}

func (a *App) isMouseInsideHover(mx, my int) bool {
	h := a.hoverEditorGroup().Hover
	return h != nil && h.GetRect().Contains(mx, my)
}

func (a *App) scheduleTabHover(key tabHoverKey) {
	a.ensureHoverTask()
	a.hover.tab = key
	a.hover.task.ScheduleKey(key, func(context.Context) (string, error) {
		return escapeMarkdown(key.Name), nil
	}, func(text string, err error) {
		if err == nil && a.hover.tab == key {
			key.Group.Hover = ui.NewHoverWidget(text, key.AnchorX, key.AnchorY, &a.Root.ControlModifiers)
		}
	})
}

func escapeMarkdown(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func joinHoverText(diagnostic, text string) string {
	switch {
	case diagnostic == "":
		return text
	case text == "":
		return diagnostic
	default:
		return diagnostic + "\n\n---\n\n" + text
	}
}

func (a *App) readHover(ctx context.Context, key hoverKey, source documentRead, preview func(string)) (string, error) {
	debug := key.Debug.evaluate(ctx, key.Path, key.Line)
	merge := func(replies []string) string {
		seen := map[string]bool{}
		var text string
		add := func(block string) {
			block = strings.TrimSpace(block)
			if block != "" && !seen[block] {
				seen[block] = true
				text = joinHoverText(text, block)
			}
		}
		add(debug)
		add(key.Diagnostic)
		for _, block := range replies {
			add(block)
		}
		return text
	}
	if len(source.targets) == 0 {
		return merge(nil), ctx.Err()
	}
	if local := merge(nil); local != "" {
		preview(local)
	}
	uri := FileURI(key.Path)
	progress := func(partial []string) {
		if text := merge(partial); text != "" {
			preview(text)
		}
	}
	replies, _ := readProviders(ctx, a, source, progress, func(ctx context.Context, d lspDocumentTarget, c *lsp.Client) (string, error) {
		if !c.SupportsHover() {
			return "", errProviderUnavailable
		}
		h, err := c.HoverContext(ctx, uri, key.Line, key.Col)
		if err != nil || h == nil {
			return "", err
		}
		slog.Debug("lsp hover response", "server", d.Server, "length", len(h.Contents.Value))
		return h.Contents.Value, nil
	})
	return merge(replies), ctx.Err()
}

// stopHoverTask cancels a pending tooltip resolve, including an inlay hint's.
// Callers stop it before navigation so no reply can open at a stale position.
func (a *App) stopHoverTask() {
	if a.hover.task != nil {
		a.hover.task.Stop()
	}
	a.inlayHints.DismissHover()
}

func (a *App) DismissHover() {
	a.hoverEditorGroup().Hover = nil
	a.hover.debug = false
	a.hover.tab = tabHoverKey{}
	a.hover.button = nil
	a.hover.mergeHint = ui.HitRegion{}
	a.hover.blame = ui.HitRegion{}
	a.Root.ButtonHover = nil
	a.stopHoverTask()
}
