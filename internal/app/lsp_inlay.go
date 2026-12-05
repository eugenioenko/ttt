package app

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/eugenioenko/ttt/internal/ui"
)

const (
	inlayHintsDelay     = 350 * time.Millisecond
	inlayTooltipWait    = 200 * time.Millisecond
	inlayResolveTimeout = 500 * time.Millisecond
)

// inlayHintsSource keeps hints apart from plugin decorations on the same
// lines, so either can be cleared without touching the other.
const inlayHintsSource = "lsp:inlayHints"

// inlayKey identifies the document state a hint request answers for; see
// pullKey for why the version alone is not enough.
type inlayKey struct {
	path       string
	version    int
	epoch      int
	root       string
	languageID string
}

type inlayHintsReply struct {
	hints []lsp.InlayHint
	// resolvePending marks hints left unresolved when the display deadline
	// expired, so a continuation can finish them and apply them later.
	resolvePending bool
	// continuation marks a reply that finishes the same fetched hint set, so
	// hints a tooltip already resolved keep their answer when it is re-applied.
	continuation bool
}

// LSPInlayHintRefresh reports that a server asked for its hints to be
// requested again, usually after its configuration changed.
type LSPInlayHintRefresh struct {
	Server string
}

// inlayHintOwner owns every inlay-hint task: the debounced task for the active
// document and one task per document for server refresh requests. Task
// construction, cancellation, and timer shutdown stay here so disabling hints
// or closing a document can stop exactly the work that belongs to them.
type inlayHintOwner struct {
	app       *App
	active    *asynctask.Task[inlayHintsReply]
	refreshes map[string]*asynctask.Task[inlayHintsReply]
	// resolves continues label resolution past the display deadline, one task
	// per document so a slow server cannot delay hints that are ready to draw.
	resolves map[string]*asynctask.Task[inlayHintsReply]
	tooltip  *asynctask.Task[inlayTooltipReply]
	// hover is the hint whose tooltip is showing or still resolving, so pointer
	// motion within that hint keeps the resolve instead of restarting it.
	hover *inlayTooltipHover
	// shown is the preview part whose tooltip is open, so motion onto another
	// part replaces that popup instead of keeping it.
	shown *inlayHoverPart
	// byFile keeps each document's hints keyed by the preview anchor they draw
	// at, so a hover can find the hint it is over without asking again.
	byFile map[string]inlayHintCache
	// generation stamps each applied hint set, so a tooltip resolve started
	// before a replacement cannot update the hint now drawn at its anchor.
	generation uint64
}

// inlayHintCache is the last applied hint set for one document.
type inlayHintCache struct {
	key        inlayKey
	server     string
	generation uint64
	spans      map[[2]int][]inlayHintSpan
}

// inlayHintSpan is one hint's slice of the preview text drawn at an anchor, so
// a hover can tell which hint, and which label part, is under the pointer.
type inlayHintSpan struct {
	start int
	width int
	hint  lsp.InlayHint
	// origin is the hint's index in the fetched set, so a continuation can
	// match the same hint even when another hint at the anchor draws the same
	// label.
	origin int
	// resolved records that the server answered inlayHint/resolve for this
	// hint, even when the answer carried no tooltip to display.
	resolved bool
}

type inlayTooltipReply struct {
	anchor [2]int
	start  int
	hint   lsp.InlayHint
	// resolved distinguishes a server answer from a resolve the client
	// skipped or could not complete.
	resolved bool
}

// inlayTooltipHover identifies a hint under the pointer independent of the
// exact cell, so movement within one hint keeps its tooltip resolve. Offset and
// anchor track the latest cell so a pending reply applies where the pointer is.
type inlayTooltipHover struct {
	path             string
	anchor           [2]int
	start            int
	offset           int
	anchorX, anchorY int
}

// sameHint reports whether the tracked hover is the same hint, regardless of
// the pointer cell last recorded for it.
func (h inlayTooltipHover) sameHint(path string, anchor [2]int, start int) bool {
	return h.path == path && h.anchor == anchor && h.start == start
}

// inlayHoverPart identifies the label part an inlay tooltip belongs to; part is
// -1 when the tooltip is the hint's own. The anchor, hint start, and part are
// distinct so each part of a preview is tracked on its own.
type inlayHoverPart struct {
	path   string
	anchor [2]int
	start  int
	part   int
}

// inlayTooltipKey identifies a hover that resolves one hint. The anchor is part
// of the key so moving to another hint starts a new resolve.
type inlayTooltipKey struct {
	path    string
	anchor  [2]int
	version int
	epoch   int
	anchorX int
	anchorY int
}

func newInlayHintOwner(a *App) *inlayHintOwner {
	return &inlayHintOwner{
		app:       a,
		active:    NewTask[inlayHintsReply](a, asynctask.TaskOptions{Delay: inlayHintsDelay}),
		refreshes: map[string]*asynctask.Task[inlayHintsReply]{},
		resolves:  map[string]*asynctask.Task[inlayHintsReply]{},
		tooltip:   NewTask[inlayTooltipReply](a, asynctask.TaskOptions{Delay: inlayTooltipWait}),
		byFile:    map[string]inlayHintCache{},
	}
}

// DismissHover cancels a pending tooltip resolve when the pointer leaves the
// hint that started it.
func (h *inlayHintOwner) DismissHover() {
	if h == nil || h.tooltip == nil {
		return
	}
	h.hover = nil
	h.shown = nil
	h.tooltip.Stop()
}

// showPart records the preview part whose tooltip is open.
func (h *inlayHintOwner) showPart(part inlayHoverPart) {
	if h == nil {
		return
	}
	h.shown = &part
}

// hoveringPart reports whether the open tooltip belongs to part.
func (h *inlayHintOwner) hoveringPart(part inlayHoverPart) bool {
	return h != nil && h.shown != nil && *h.shown == part
}

// tooltipOpen reports whether an inlay tooltip popup is open.
func (h *inlayHintOwner) tooltipOpen() bool {
	return h != nil && h.shown != nil
}

// HintAt returns the hint drawn at an offset inside the preview text anchored
// at a buffer position, and the offset inside that hint's own text. A preview
// can hold several hints at one anchor, so the offset picks between them.
func (h *inlayHintOwner) HintAt(path string, line, col, offset int) (lsp.InlayHint, int, bool) {
	if h == nil {
		return lsp.InlayHint{}, 0, false
	}
	cached, ok := h.byFile[path]
	if !ok || !h.app.inlayKeyCurrent(cached.key, cached.server) {
		return lsp.InlayHint{}, 0, false
	}
	for _, span := range cached.spans[[2]int{line, col}] {
		if offset >= span.start && offset < span.start+span.width {
			return span.hint, offset - span.start, true
		}
	}
	return lsp.InlayHint{}, 0, false
}

// ShowTooltip shows the tooltip at a preview offset, asking the server for it
// when the hint was returned without one and the server resolves hints.
func (h *inlayHintOwner) ShowTooltip(path string, anchor [2]int, hint lsp.InlayHint, start, offset, anchorX, anchorY int) {
	if h == nil || h.tooltip == nil {
		return
	}
	cached, ok := h.byFile[path]
	if !ok || !h.app.inlayKeyCurrent(cached.key, cached.server) {
		return
	}
	if h.hover != nil && h.hover.sameHint(path, anchor, start) {
		h.hover.offset, h.hover.anchorX, h.hover.anchorY = offset, anchorX, anchorY
		return
	}
	for _, span := range cached.spans[anchor] {
		if span.start == start && span.resolved {
			h.tooltip.Stop()
			h.hover = nil
			return
		}
	}
	h.hover = &inlayTooltipHover{path: path, anchor: anchor, start: start,
		offset: offset, anchorX: anchorX, anchorY: anchorY}
	server, key, generation := cached.server, cached.key, cached.generation
	h.tooltip.ScheduleKey(inlayTooltipKey{path: path, anchor: anchor, version: key.version, epoch: key.epoch, anchorX: anchorX, anchorY: anchorY},
		func(ctx context.Context) (inlayTooltipReply, error) {
			client, err := h.app.LspManager.ClientForLanguage(server, key.root)
			if err != nil {
				return inlayTooltipReply{}, err
			}
			if !client.SupportsInlayHintResolve() {
				return inlayTooltipReply{}, nil
			}
			resolved, err := client.ResolveInlayHint(ctx, hint)
			if err != nil || resolved == nil {
				return inlayTooltipReply{}, err
			}
			return inlayTooltipReply{anchor: anchor, start: start, hint: *resolved, resolved: true}, nil
		}, func(reply inlayTooltipReply, err error) {
			if err != nil || !reply.resolved {
				return
			}
			hover := h.hover
			if hover == nil || !hover.sameHint(path, reply.anchor, reply.start) {
				return
			}
			current, ok := h.byFile[path]
			if !ok || current.generation != generation ||
				h.app.EditorGroup == nil || h.app.EditorGroup.ActiveFilePath() != path ||
				!h.app.inlayKeyCurrent(key, server) {
				h.tooltip.Invalidate()
				h.hover = nil
				// The stale reply may have been for a hint set that changed under a
				// stationary pointer, so resolve whatever is under it now.
				if h.app.EditorGroup != nil && h.app.EditorGroup.Editor != nil {
					h.app.showInlayHintHover(hover.anchorX, hover.anchorY)
				}
				return
			}
			offset, anchorX, anchorY := hover.offset, hover.anchorX, hover.anchorY
			spans := current.spans[reply.anchor]
			for i := range spans {
				if spans[i].start != reply.start {
					continue
				}
				// A changed label would leave the drawn preview and this span's
				// width stale, so keep drawing that label and take only a
				// tooltip that does not depend on the resolved one.
				if sameInlayLabel(spans[i].hint, reply.hint) {
					spans[i].hint = reply.hint
				} else if reply.hint.Tooltip != nil {
					spans[i].hint.Tooltip = reply.hint.Tooltip
				}
				spans[i].resolved = true
				if text := hintTooltip(spans[i].hint, offset); text != "" {
					h.app.ShowHover(text, anchorX, anchorY)
					h.showPart(inlayHoverPart{path: path, anchor: reply.anchor, start: reply.start,
						part: hintPart(spans[i].hint, offset)})
				}
				return
			}
		})
}

// Schedule asks the active document's server for its hints, after a keystroke
// settles, and replaces the ones on screen once they arrive.
func (h *inlayHintOwner) Schedule(immediate bool) {
	if h == nil || h.app.EditorGroup == nil || h.app.LspManager == nil ||
		!h.app.Settings.LSP.IsEnabled() || h.app.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := h.app.editorPathLang()
	h.app.scheduleInlayHints(h.active, path, lang, immediate)
}

// Refresh re-requests hints for every open document served by server, not only
// the active one: a configuration change affects all of them.
func (h *inlayHintOwner) Refresh(server string) {
	if h == nil || h.app.EditorGroup == nil || h.app.LspManager == nil ||
		!h.app.Settings.LSP.IsEnabled() {
		return
	}
	activePath, _ := h.app.editorPathLang()
	activeEditor := h.app.EditorGroup.IsEditorActive() && !h.app.EditorGroup.IsActiveVirtual()
	for _, d := range h.app.openEditorFiles() {
		if key, _, ok := h.app.lspResolve(d.Path, d.Language); !ok || key != server {
			continue
		}
		if activeEditor && d.Path == activePath {
			h.Schedule(true)
			continue
		}
		h.scheduleRefresh(d.Path, d.Language)
	}
}

// The active task is debounced and replaced on each keystroke, so refreshing
// every document through it would cancel all but the last request; these tasks
// are per document, so each request finishes on its own.
func (h *inlayHintOwner) scheduleRefresh(path, lang string) {
	task := h.refreshes[path]
	if task == nil {
		task = NewTask[inlayHintsReply](h.app, asynctask.TaskOptions{})
		h.refreshes[path] = task
	}
	h.app.scheduleInlayHints(task, path, lang, false)
}

// Clear drops a document's hints and its in-flight task, so nothing still in
// flight for it can apply to a reopened document.
func (h *inlayHintOwner) Clear(path string) {
	if h == nil {
		return
	}
	if task, ok := h.refreshes[path]; ok {
		delete(h.refreshes, path)
		h.app.releaseTask(task)
	}
	if task, ok := h.resolves[path]; ok {
		delete(h.resolves, path)
		h.app.releaseTask(task)
	}
	delete(h.byFile, path)
	h.DismissHover()
	for _, group := range h.app.editorGroups() {
		group.SetDecorations(inlayHintsSource, path, nil)
	}
}

// ClearAll removes hints from every document without stopping the tasks.
func (h *inlayHintOwner) ClearAll() {
	if h == nil {
		return
	}
	clear(h.byFile)
	h.DismissHover()
	for _, group := range h.app.editorGroups() {
		group.ClearDecorationsSource(inlayHintsSource)
	}
}

// Shutdown stops the active and per-document tasks, cancelling their work and
// timers, so nothing in flight can apply after hints are disabled.
func (h *inlayHintOwner) Shutdown() {
	if h == nil {
		return
	}
	h.active.Stop()
	h.DismissHover()
	clear(h.byFile)
	for path, task := range h.refreshes {
		delete(h.refreshes, path)
		h.app.releaseTask(task)
	}
	for path, task := range h.resolves {
		delete(h.resolves, path)
		h.app.releaseTask(task)
	}
}

func (a *App) activeInlayHintsEnabled() bool {
	if a.Settings.LSP.InlayHints != nil {
		return *a.Settings.LSP.InlayHints
	}
	if a.EditorGroup == nil || a.EditorGroup.IsActiveVirtual() {
		return false
	}
	path, lang := a.editorPathLang()
	server, languageID, ok := a.lspResolve(path, lang)
	return ok && a.Settings.LSP.IsInlayHintsEnabled(server, languageID)
}

func (a *App) scheduleInlayHints(task *asynctask.Task[inlayHintsReply], path, lang string, immediate bool) {
	if task == nil || path == "" {
		return
	}
	serverKey, languageID, ok := a.lspResolve(path, lang)
	if !ok || !a.Settings.LSP.IsInlayHintsEnabled(serverKey, languageID) {
		return
	}
	a.DocVersionsMu.Lock()
	version, opened := a.DocVersions[path]
	sent := a.lspSent[path]
	epoch := a.lspEpochs[serverKey]
	a.DocVersionsMu.Unlock()
	if !opened {
		return
	}
	workDir := a.lspWorkDirFor(path, lang)
	docRange := a.documentRange(path)
	key := inlayKey{path: path, version: version, epoch: epoch, root: workDir, languageID: languageID}
	task.Schedule(func(ctx context.Context) (inlayHintsReply, error) {
		// The server must have this version before it is asked about it.
		if sent != nil {
			select {
			case <-sent:
			case <-ctx.Done():
				return inlayHintsReply{}, ctx.Err()
			}
		}
		client, err := a.LspManager.ClientForLanguage(serverKey, workDir)
		if err != nil {
			return inlayHintsReply{}, err
		}
		hints, err := client.InlayHints(ctx, FileURI(path), docRange)
		if err != nil {
			return inlayHintsReply{}, err
		}
		if ctx.Err() != nil {
			return inlayHintsReply{}, ctx.Err()
		}
		// Bound label resolution so hints the server returned ready to draw are
		// not held back by a server that is slow to resolve the rest. The rest
		// continue in continueInlayHintResolution and apply when they finish.
		resolveCtx, cancel := context.WithTimeout(ctx, inlayResolveTimeout)
		resolved := resolveInlayHintLabels(resolveCtx, client, hints)
		pending := resolveCtx.Err() != nil && client.SupportsInlayHintResolve() && hasUnresolvedInlayLabel(resolved)
		cancel()
		return inlayHintsReply{hints: resolved, resolvePending: pending}, nil
	}, func(reply inlayHintsReply, err error) {
		if _, ok := a.applyInlayHints(key, serverKey, reply, err); ok && reply.resolvePending {
			a.continueInlayHintResolution(key, serverKey, reply)
		}
	})
	if immediate {
		task.Flush()
	}
}

// documentRange covers the whole document from the buffer being edited: the
// editor does not re-request hints while scrolling, so a range limited to the
// viewport would leave the rest of the file bare.
func (a *App) documentRange(path string) lsp.Range {
	lines := a.lspLines(path)
	if len(lines) == 0 {
		return lsp.Range{}
	}
	last := len(lines) - 1
	return lsp.Range{
		Start: lsp.Position{},
		End:   lsp.Position{Line: last, Character: lsp.RuneToUTF16(lines[last], len([]rune(lines[last])))},
	}
}

// inlayKeyCurrent reports whether a hint request's document state still holds.
func (a *App) inlayKeyCurrent(key inlayKey, server string) bool {
	a.DocVersionsMu.Lock()
	version, open := a.DocVersions[key.path]
	a.DocVersionsMu.Unlock()
	return a.Settings.LSP.IsEnabled() && a.Settings.LSP.IsInlayHintsEnabled(server, key.languageID) &&
		open && version == key.version && a.lspEpochIsCurrent(server, key.epoch) &&
		a.lspDiagnosticsStillCurrent(key.path, key.root)
}

// resolveInlayHintLabels asks the server to finish hints it returned without a
// label, which it leaves for inlayHint/resolve. A hint still without one is
// not drawable and the decoration builder drops it.
func resolveInlayHintLabels(ctx context.Context, client *lsp.Client, hints []lsp.InlayHint) []lsp.InlayHint {
	if !client.SupportsInlayHintResolve() {
		return hints
	}
	for i := range hints {
		if hints[i].Label.Value != "" || len(hints[i].Data) == 0 {
			continue
		}
		resolved, err := client.ResolveInlayHint(ctx, hints[i])
		if err != nil || resolved == nil {
			if ctx.Err() != nil {
				return hints
			}
			continue
		}
		hints[i] = *resolved
	}
	return hints
}

func hasUnresolvedInlayLabel(hints []lsp.InlayHint) bool {
	for _, hint := range hints {
		if hint.Label.Value == "" && len(hint.Data) > 0 {
			return true
		}
	}
	return false
}

// continueInlayHintResolution finishes the label resolves that outlived the
// display deadline. The reply goes through applyInlayHints like any other pull,
// so a hint resolved for document state that has since changed is dropped.
func (a *App) continueInlayHintResolution(key inlayKey, serverKey string, reply inlayHintsReply) {
	h := a.inlayHints
	if h == nil || !hasUnresolvedInlayLabel(reply.hints) {
		return
	}
	generation := h.byFile[key.path].generation
	task := h.resolves[key.path]
	if task == nil {
		task = NewTask[inlayHintsReply](a, asynctask.TaskOptions{})
		h.resolves[key.path] = task
	}
	hints := reply.hints
	task.Schedule(func(ctx context.Context) (inlayHintsReply, error) {
		client, err := a.LspManager.ClientForLanguage(serverKey, key.root)
		if err != nil {
			return inlayHintsReply{}, err
		}
		return inlayHintsReply{hints: resolveInlayHintLabels(ctx, client, hints), continuation: true}, nil
	}, func(reply inlayHintsReply, err error) {
		// A newer hint set has already been applied, so these labels are for a
		// preview that is no longer on screen.
		if err != nil || h.byFile[key.path].generation != generation {
			return
		}
		a.applyInlayHints(key, serverKey, reply, nil)
	})
	task.Flush()
}

// applyInlayHints applies a pull, and reports the generation stamped on it so a
// late resolution can tell whether its hint set is still the one on screen.
func (a *App) applyInlayHints(key inlayKey, serverKey string, reply inlayHintsReply, err error) (uint64, bool) {
	if err != nil {
		slog.Debug("lsp inlay hints failed", "path", key.path, "err", err)
		return 0, false
	}
	if !a.inlayKeyCurrent(key, serverKey) {
		return 0, false
	}
	decos, spans := inlayHintDecorations(reply.hints, a.lspLines(key.path))
	var generation uint64
	if a.inlayHints != nil {
		h := a.inlayHints
		previous := h.byFile[key.path]
		// Only a continuation of the same fetched set inherits resolved
		// tooltips. A fresh pull is authoritative, and answers for another
		// document version must not follow the hints into the new one.
		if reply.continuation && previous.key == key {
			keepResolvedInlaySpans(previous.spans, spans)
		}
		h.generation++
		generation = h.generation
		h.byFile[key.path] = inlayHintCache{key: key, server: serverKey, generation: generation, spans: spans}
		// keepInlayHover compares only a part's identity, so an unchanged
		// anchor and offset would otherwise keep a popup for a replaced hint.
		if shown := h.shown; shown != nil && shown.path == key.path &&
			!sameInlaySpanAt(previous.spans, spans, *shown) {
			a.DismissHover()
		}
	}
	for _, group := range a.editorGroups() {
		group.SetDecorations(inlayHintsSource, key.path, decos)
	}
	// A preview in front of the caret adds columns without moving it, so the
	// caret can end up past the edge of a viewport that has not scrolled.
	if a.EditorGroup != nil && a.EditorGroup.ActiveFilePath() == key.path {
		a.EditorGroup.RevealCursorIfNeeded()
	}
	return generation, true
}

// inlayHintDecorations turns a server's hints into inline previews. A hint
// whose label cannot be drawn on one line, or that would need its text edits
// applied, is dropped rather than drawn where it does not belong. Hints that
// share an anchor become one preview, in response order: the decoration API
// replaces a second ghost text at the same column, which would drop all but
// the last hint. The returned spans place each hint inside the preview text it
// was merged into, for showing its tooltip on hover.
func inlayHintDecorations(hints []lsp.InlayHint, lines []string) ([]ui.Decoration, map[[2]int][]inlayHintSpan) {
	var decos []ui.Decoration
	spans := map[[2]int][]inlayHintSpan{}
	at := map[[2]int]int{}
	for index, hint := range hints {
		text := hint.Label.Value
		if text == "" || len(hint.TextEdits) > 0 ||
			hint.Position.Line < 0 || hint.Position.Line >= len(lines) ||
			strings.ContainsFunc(text, isControlRune) {
			continue
		}
		if hint.PaddingLeft {
			text = " " + text
		}
		if hint.PaddingRight {
			text += " "
		}
		line := hint.Position.Line
		col := lsp.UTF16ToRune(lines[line], hint.Position.Character)
		anchor := [2]int{line, col}
		start := 0
		if prev := spans[anchor]; len(prev) > 0 {
			last := prev[len(prev)-1]
			start = last.start + last.width
		}
		spans[anchor] = append(spans[anchor], inlayHintSpan{start: start, width: textwidth.String(text), hint: hint, origin: index})
		if i, ok := at[anchor]; ok {
			decos[i].GhostText += text
			continue
		}
		at[anchor] = len(decos)
		decos = append(decos, ui.Decoration{
			StartLine:  line,
			EndLine:    line,
			StartCol:   col,
			GhostAtCol: true,
			GhostText:  text,
		})
	}
	return decos, spans
}

// keepResolvedInlaySpans carries each already-resolved hint's tooltip and
// resolved state onto the same hint in a continuation. Hints are matched by
// their place in the fetched set, never by label: two hints at one anchor can
// draw the same label, and transferring an answer between them would show the
// wrong tooltip. The reply only finishes the hints that were left unresolved,
// so the others must keep the answer a tooltip resolve already gave:
// rebuilding them from the reply would drop that answer and, with it, an open
// tooltip for a hint that did not change.
func keepResolvedInlaySpans(previous, next map[[2]int][]inlayHintSpan) {
	for anchor, spans := range next {
		old := previous[anchor]
		used := make([]bool, len(old))
		for i := range spans {
			for j := range old {
				if used[j] || !old[j].resolved || old[j].origin != spans[i].origin ||
					!sameInlayLabel(old[j].hint, spans[i].hint) {
					continue
				}
				used[j] = true
				keepInlayTooltips(&spans[i].hint, old[j].hint)
				spans[i].resolved = true
				break
			}
		}
	}
}

// keepInlayTooltips fills in tooltip answers a resolve gave the cached hint that
// this reply does not carry. The reply stays authoritative for its label and
// label parts, including any tooltip they now have of their own. A label that
// was once resolved can be drawn only as a string, with no parts, so the parts
// resolved earlier are kept when the reply has none: a cached part is carried
// over when the reply has no part there, or when it kept the cached value, and
// the part's own tooltip still wins when it has one.
func keepInlayTooltips(next *lsp.InlayHint, cached lsp.InlayHint) {
	if next.Tooltip == nil {
		next.Tooltip = cached.Tooltip
	}
	if len(next.Label.Parts) == 0 {
		next.Label.Parts = append([]lsp.InlayHintLabelPart(nil), cached.Label.Parts...)
		return
	}
	for i := range next.Label.Parts {
		if i >= len(cached.Label.Parts) || next.Label.Parts[i].Value != cached.Label.Parts[i].Value {
			continue
		}
		if next.Label.Parts[i].Tooltip == nil {
			next.Label.Parts[i].Tooltip = cached.Label.Parts[i].Tooltip
		}
	}
}

// sameInlayLabel reports whether a resolved hint draws the same preview text,
// padding included, as the hint already on screen.
func sameInlayLabel(drawn, resolved lsp.InlayHint) bool {
	return drawn.Label.Value == resolved.Label.Value &&
		drawn.PaddingLeft == resolved.PaddingLeft && drawn.PaddingRight == resolved.PaddingRight
}

// sameInlaySpanAt reports whether a replacement hint set still draws the hint an
// open tooltip belongs to with the same content at the same place.
func sameInlaySpanAt(before, after map[[2]int][]inlayHintSpan, shown inlayHoverPart) bool {
	old, ok := inlaySpanAt(before[shown.anchor], shown.start)
	if !ok {
		return false
	}
	next, ok := inlaySpanAt(after[shown.anchor], shown.start)
	return ok && reflect.DeepEqual(old, next)
}

func inlaySpanAt(spans []inlayHintSpan, start int) (inlayHintSpan, bool) {
	for _, span := range spans {
		if span.start == start {
			return span, true
		}
	}
	return inlayHintSpan{}, false
}

// hintPart is the index of the label part at an offset inside the hint's drawn
// text, or -1 when the offset is not over a part.
func hintPart(hint lsp.InlayHint, offset int) int {
	if hint.PaddingLeft {
		offset--
	}
	pos := 0
	for i, part := range hint.Label.Parts {
		width := textwidth.String(part.Value)
		if offset >= pos && offset < pos+width {
			return i
		}
		pos += width
	}
	return -1
}

// hintTooltip is the tooltip to show at an offset inside the hint's drawn text:
// the label part's own tooltip when the pointer is over one, else the hint's.
func hintTooltip(hint lsp.InlayHint, offset int) string {
	if i := hintPart(hint, offset); i >= 0 && hint.Label.Parts[i].Tooltip != nil {
		return hint.Label.Parts[i].Tooltip.Value
	}
	if hint.Tooltip != nil {
		return hint.Tooltip.Value
	}
	return ""
}

func isControlRune(r rune) bool {
	return r < 0x20 || r == 0x7f
}
