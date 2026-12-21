package ui

import (
	"log/slog"
	"unicode"

	"github.com/eugenioenko/ttt/internal/asynctask"
	tttimage "github.com/eugenioenko/ttt/internal/image"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

type Overlay struct {
	Widget      Widget
	Modal       bool
	returnFocus Widget
}

type GlobalKeyBinding struct {
	Key             tcell.Key
	Mod             tcell.ModMask
	Rune            rune
	Handler         func()
	TerminalOnly    bool
	WhileForwarding bool
}

type ChordKeyBinding struct {
	Steps      []GlobalKeyBinding
	Handler    func()
	EditorOnly bool
}

type chordState struct {
	candidates []int
	stepIdx    int
}

type Root struct {
	Main             Widget
	ButtonHover      *HoverWidget
	DebugToolbar     *DebugToolbar
	MergeToolbar     *MergeToolbar
	toolbarPress     bool
	Overlays         []Overlay
	Toast            *widgets.ToastWidget
	toastPress       bool
	Focused          Widget
	Width            int
	Height           int
	GlobalKeys       []GlobalKeyBinding
	ForceKeys        []GlobalKeyBinding // checked even when focused widget wants raw keys
	ChordKeys        []ChordKeyBinding
	ImageLayer       *tttimage.Layer
	chord            *chordState
	KeyInterceptor   func(ev *tcell.EventKey) bool
	ControlModifiers tcell.ModMask
	ForwardShortcuts bool
	nextTerminalKey  *TerminalWidget
	OnMouseMove      func(mx, my int) bool
	OnRightClick     func(mx, my int)
	EscapeDismissers []func() bool
	EscapeFallback   func()
	capturedWidget   Widget
	pressTarget      Widget
	mouseReceiver    Widget
	button1Held      bool
	focusClaimed     bool
	linkHover        *EditorPaneWidget

	HighlightDividers bool
	DividerHoverTask  *asynctask.Task[struct{}]
	dividers          []resizeDivider
	hoverDivider      resizeDivider
	frame             renderFrame
	pointerX          int
	pointerY          int
	pointerSeen       bool
}

func NewRoot(main Widget) *Root {
	r := &Root{Main: main}
	widgets.SetPointerCaptureInvalidated(main, func() {
		r.capturedWidget = nil
	})
	return r
}

func (r *Root) SetSize(w, h int) {
	if w != r.Width || h != r.Height {
		r.CancelPointerCapture()
		widgets.InvalidatePointerInteraction(r.Main)
	}
	r.Width = w
	r.Height = h
	r.Main.SetRect(Rect{X: 0, Y: 0, W: w, H: h})
}

func (r *Root) CancelPointerCapture() bool {
	canceled := widgets.CancelPointerCapture(r.Main)
	if r.capturedWidget != nil && r.capturedWidget != r.Main {
		canceled = widgets.CancelPointerCapture(r.capturedWidget) || canceled
	}
	if r.capturedWidget != nil {
		canceled = true
		r.capturedWidget = nil
	}
	return canceled
}

func (r *Root) reconcilePointerCapture() bool {
	if r.capturedWidget == nil {
		return false
	}
	owner, ok := r.capturedWidget.(widgets.PointerCaptureOwner)
	if !ok || owner.OwnsPointerCapture() {
		return false
	}
	r.capturedWidget = nil
	return true
}

func (r *Root) PointerCaptureActive() bool {
	r.reconcilePointerCapture()
	return r.capturedWidget != nil
}

func (r *Root) AddGlobalKey(key tcell.Key, mod tcell.ModMask, rn rune, handler func()) {
	r.GlobalKeys = append(r.GlobalKeys, GlobalKeyBinding{Key: key, Mod: mod, Rune: rn, Handler: handler})
}

func (r *Root) AddForceKey(key tcell.Key, mod tcell.ModMask, rn rune, handler func()) {
	r.ForceKeys = append(r.ForceKeys, GlobalKeyBinding{Key: key, Mod: mod, Rune: rn, Handler: handler})
}

func (r *Root) AddTerminalForceKey(key tcell.Key, mod tcell.ModMask, rn rune, handler func()) {
	r.ForceKeys = append(r.ForceKeys, GlobalKeyBinding{Key: key, Mod: mod, Rune: rn, Handler: handler, TerminalOnly: true})
}

func (r *Root) AddTerminalToggleKey(key tcell.Key, mod tcell.ModMask, rn rune, handler func()) {
	r.ForceKeys = append(r.ForceKeys, GlobalKeyBinding{Key: key, Mod: mod, Rune: rn, Handler: handler, TerminalOnly: true, WhileForwarding: true})
}

func (r *Root) AddChordKey(steps []GlobalKeyBinding, handler func()) {
	r.ChordKeys = append(r.ChordKeys, ChordKeyBinding{Steps: steps, Handler: handler})
}

func (r *Root) AddEditorChordKey(steps []GlobalKeyBinding, handler func()) {
	r.ChordKeys = append(r.ChordKeys, ChordKeyBinding{Steps: steps, Handler: handler, EditorOnly: true})
}

func (r *Root) ClearKeys() {
	r.cancelTerminalKey()
	r.GlobalKeys = nil
	r.ForceKeys = nil
	r.ChordKeys = nil
	r.chord = nil
}

func (r *Root) SetControlModifiers(modifiers tcell.ModMask) {
	if r.ControlModifiers != modifiers {
		r.cancelTerminalKey()
		r.ControlModifiers = modifiers
		r.chord = nil
	}
}

func (r *Root) SetForwardShortcuts(forward bool) {
	r.cancelTerminalKey()
	r.chord = nil
	r.ForwardShortcuts = forward
}

func (r *Root) SendNextTerminalKey(tw *TerminalWidget) {
	r.cancelTerminalKey()
	r.chord = nil
	if tw != nil && tw.focused && tw.Term != nil && !tw.Term.Exited() {
		tw.sendNextKey = true
		r.nextTerminalKey = tw
	}
}

func (r *Root) AwaitingTerminalKey() bool {
	tw := r.nextTerminalKey
	return tw != nil && tw.sendNextKey && tw.focused && tw.Term != nil && !tw.Term.Exited()
}

func (r *Root) cancelTerminalKey() {
	if r.nextTerminalKey != nil {
		r.nextTerminalKey.sendNextKey = false
		r.nextTerminalKey = nil
	}
}

// normalizeKey folds KeyBackspace2 (DEL, 0x7F) into KeyBackspace (BS, 0x08) so
// bindings registered with either constant match events carrying either byte
// value. tcell normalizes incoming backspace events to KeyBackspace (v2.13+
// and v3), but synthetic events (tests, simulation screens) may still carry
// KeyBackspace2.
func normalizeKey(k tcell.Key) tcell.Key {
	if k == tcell.KeyBackspace2 {
		return tcell.KeyBackspace
	}
	return k
}

// foldCtrlEvent maps ctrl+non-letter printable key events onto canonical
// control-key constants so a single registered form (see comboToTcell in
// internal/app/keys.go) matches every terminal encoding. tcell v3 delivers
// these combos as KeyRune events whose string depends on the encoding:
//
//	combo        legacy bytes    kitty protocol    folded to
//	ctrl+space   " " + ModCtrl   " " + ModCtrl     KeyNUL + ModCtrl
//	ctrl+`       " " + ModCtrl   "`" + ModCtrl     KeyNUL + ModCtrl
//	ctrl+/       "_" + ModCtrl   "/" + ModCtrl     KeyUS  + ModCtrl
//
// (Legacy ctrl+` and ctrl+space both emit NUL — indistinguishable at the
// byte level — and legacy ctrl+/ emits 0x1F, which tcell reports as "_".)
// Ctrl+letter combos are unaffected: tcell folds those to KeyCtrlA..Z itself.
// Returns the canonical key and true when the event was folded.
func foldCtrlEvent(kev *tcell.EventKey) (tcell.Key, bool) {
	if kev.Key() != tcell.KeyRune || kev.Modifiers()&tcell.ModCtrl == 0 {
		return 0, false
	}
	switch kev.Str() {
	case " ", "`":
		return tcell.KeyNUL, true
	case "_", "/":
		return tcell.KeyUS, true
	}
	return 0, false
}

// KeyMatches reports whether kev is the given binding, normalized like a global key.
func (r *Root) KeyMatches(kev *tcell.EventKey, key tcell.Key, mod tcell.ModMask, rn rune) bool {
	kev = term.ControlKeyEvent(kev, &r.ControlModifiers)
	return kev != nil && matchKey(kev, GlobalKeyBinding{Key: key, Mod: mod, Rune: rn})
}

func matchKey(kev *tcell.EventKey, gk GlobalKeyBinding) bool {
	if folded, ok := foldCtrlEvent(kev); ok {
		return folded == normalizeKey(gk.Key) && gk.Key != tcell.KeyRune && kev.Modifiers() == gk.Mod
	}
	if gk.Key != tcell.KeyRune {
		return normalizeKey(kev.Key()) == normalizeKey(gk.Key) && kev.Modifiers() == gk.Mod
	}
	if kev.Key() != tcell.KeyRune {
		return false
	}
	ch, mod := term.KeyRune(kev), kev.Modifiers()
	if gk.Mod == tcell.ModAlt|tcell.ModShift && unicode.IsLetter(gk.Rune) {
		// Legacy terminals send Escape plus the uppercase letter without a Shift bit.
		if mod == tcell.ModAlt && unicode.IsUpper(ch) {
			mod |= tcell.ModShift
		}
		ch = unicode.ToLower(ch)
	}
	return ch == gk.Rune && mod == gk.Mod
}

// matchKeyChord is like matchKey but compares rune keys case-insensitively.
// This handles caps lock being on: e.g. chord "ctrl+k j" still matches when
// caps lock sends uppercase "J" as the second key.
func matchKeyChord(kev *tcell.EventKey, gk GlobalKeyBinding) bool {
	if gk.Key != tcell.KeyRune || gk.Mod == tcell.ModAlt|tcell.ModShift {
		return matchKey(kev, gk)
	}
	if _, ok := foldCtrlEvent(kev); ok {
		return false
	}
	return kev.Key() == tcell.KeyRune &&
		unicode.ToLower(term.KeyRune(kev)) == unicode.ToLower(gk.Rune) &&
		kev.Modifiers() == gk.Mod
}

func (r *Root) rawKeysFocused() bool {
	rk, ok := r.Focused.(RawKeyConsumer)
	return ok && rk.WantsRawKeys()
}

func (r *Root) HandleEvent(ev tcell.Event) EventResult {
	// Overlays and global shortcuts can consume input before the hovered pane sees it.
	linkPress := r.linkHover != nil && r.linkHover.links.pressed
	if r.linkHover != nil {
		r.linkHover.observeLinkInput(ev)
		if !r.linkHover.links.active && !r.linkHover.links.pressed {
			r.linkHover = nil
		}
	}
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return r.dispatch(ev)
	}
	r.pointerX, r.pointerY = mev.Position()
	r.pointerSeen = true
	held := mev.Buttons()&tcell.Button1 != 0
	pressed := held && !r.button1Held
	released := !held && r.button1Held
	if pressed {
		r.focusClaimed = false
	}
	r.button1Held = held
	// Keep the release with the toast even if it expired during the press.
	if r.toastPress {
		if released {
			r.toastPress = false
		}
		return EventConsumed
	}
	if !r.PointerCaptureActive() && !linkPress && !r.toolbarPress && (!held || pressed) && !released {
		x, y := mev.Position()
		if r.toastAt(x, y) {
			r.ClearEditorLinkHover()
			r.toastPress = pressed
			r.Toast.HandleEvent(mev)
			return EventConsumed
		}
	}
	if r.toolbarPress {
		if released {
			r.toolbarPress = false
			if menu, ok := r.TopOverlayWidget().(*ContextMenuWidget); ok {
				menu.HandleEvent(mev)
			}
		}
		return EventConsumed
	}
	if !r.HasOverlay() && !r.PointerCaptureActive() && !linkPress && (!held || pressed) && !released {
		x, y := mev.Position()
		var click func(int, int)
		switch {
		case r.MergeToolbar != nil && r.MergeToolbar.rect.Contains(x, y):
			click = r.MergeToolbar.click
		case r.DebugToolbar != nil && r.DebugToolbar.rect.Contains(x, y):
			click = r.DebugToolbar.click
		}
		if click != nil {
			if pressed {
				r.toolbarPress = true
				click(x, y)
			}
			return EventConsumed
		}
	}
	if mev.Buttons() == tcell.ButtonNone && !released && !linkPress && !r.HasOverlay() && !r.PointerCaptureActive() && r.OnMouseMove != nil {
		x, y := mev.Position()
		if r.OnMouseMove(x, y) {
			return EventConsumed
		}
	}
	if linkPress {
		if released {
			r.pressTarget = nil
		}
		return EventConsumed
	}
	receiver, modal := r.pointerTarget()
	r.mouseReceiver = nil
	result := r.dispatch(ev)
	if pressed {
		r.pressTarget = r.mouseReceiver
	}
	if released {
		r.releasePressTarget(ev, receiver, modal)
		if r.OnMouseMove != nil && !r.HasOverlay() && !r.PointerCaptureActive() {
			x, y := mev.Position()
			r.OnMouseMove(x, y)
		}
	}
	return result
}

func (r *Root) toastAt(x, y int) bool {
	if r.Toast == nil || !r.Toast.GetRect().Contains(x, y) || r.HasModalOverlay() {
		return false
	}
	switch bar := r.TopOverlayWidget().(type) {
	case *FindBarWidget:
		return !bar.barRect.Contains(x, y)
	case *ReplaceBarWidget:
		return !bar.barRect.Contains(x, y)
	}
	return true
}

func (r *Root) pointerTarget() (Widget, bool) {
	if r.capturedWidget != nil || len(r.Overlays) == 0 {
		return r.Main, false
	}
	top := r.Overlays[len(r.Overlays)-1]
	return top.Widget, top.Modal
}

// A modal overlay opened by a press (a menu) takes that press's release. The
// widget that took the press must still see it: widgets that track a held
// button otherwise read their next press as a drag and ignore it, once the
// overlay closes from the keyboard.
func (r *Root) releasePressTarget(ev tcell.Event, receiver Widget, modal bool) {
	target := r.pressTarget
	r.pressTarget = nil
	if target == nil || target == receiver || !modal {
		return
	}
	if target != r.Main && !r.hasOverlayWidget(target) {
		return
	}
	target.HandleEvent(ev)
}

func (r *Root) hasOverlayWidget(w Widget) bool {
	for _, o := range r.Overlays {
		if o.Widget == w {
			return true
		}
	}
	return false
}

func (r *Root) dispatch(ev tcell.Event) EventResult {
	kev, isKey := ev.(*tcell.EventKey)
	if r.nextTerminalKey != nil {
		if mouse, ok := ev.(*tcell.EventMouse); ok && mouse.Buttons() != tcell.ButtonNone {
			r.cancelTerminalKey()
			r.chord = nil
		}
		if !r.AwaitingTerminalKey() {
			r.cancelTerminalKey()
			r.chord = nil
		} else if isKey {
			// Plain continuations retain TTT chords; modified keys bypass all handlers.
			if r.chord != nil && kev.Modifiers()&(tcell.ModCtrl|tcell.ModMeta|tcell.ModAlt) == 0 {
				keys := []*tcell.EventKey{kev}
				if kev.Key() == tcell.KeyRune && kev.Modifiers() == tcell.ModShift {
					keys = append(keys, tcell.NewEventKey(tcell.KeyRune, kev.Str(), 0))
				}
				for _, chordKey := range keys {
					for _, ci := range r.chord.candidates {
						chord := r.ChordKeys[ci]
						if r.chord.stepIdx < len(chord.Steps) && matchKeyChord(chordKey, chord.Steps[r.chord.stepIdx]) {
							r.cancelTerminalKey()
							return r.handleChord(chordKey)
						}
					}
				}
			}
			tw := r.nextTerminalKey
			r.cancelTerminalKey()
			r.chord = nil
			tw.SendKey(kev)
			return EventConsumed
		}
	}
	// ForceKeys punch through two things that would otherwise swallow them: a
	// raw key consumer, and an overlay (a second ctrl+q force-quits past the
	// unsaved-changes dialog). With neither present nothing is swallowing keys,
	// so they are left to handleGlobalKeys below like any other binding --
	// which is what lets a key interceptor claim them while editing.
	if isKey && (r.rawKeysFocused() || r.HasOverlay()) {
		for _, gk := range r.ForceKeys {
			if gk.TerminalOnly && r.HasOverlay() {
				continue
			}
			if r.ForwardShortcuts && !r.HasOverlay() && !gk.WhileForwarding {
				continue
			}
			if key := term.ControlKeyEvent(kev, &r.ControlModifiers); key != nil && matchKey(key, gk) {
				gk.Handler()
				if r.AwaitingTerminalKey() {
					r.handleChord(kev)
				}
				return EventConsumed
			}
		}
	}

	if !isKey && r.capturedWidget != nil {
		r.mouseReceiver = r.Main
		return r.handleMouse(ev)
	}

	if res := r.handleOverlay(ev); res != EventIgnored {
		return EventConsumed
	}

	if !isKey {
		r.mouseReceiver = r.Main
		return r.handleMouse(ev)
	}

	if kev.Key() == tcell.KeyEscape && r.PointerCaptureActive() {
		r.CancelPointerCapture()
		return EventConsumed
	}

	if r.rawKeysFocused() {
		if !r.ForwardShortcuts && r.handleChord(kev) == EventConsumed {
			return EventConsumed
		}
		return r.Focused.HandleEvent(kev)
	}

	// Plugin key interceptors run before Escape handling and chords so modal
	// plugins (e.g. Vim mode) can own the keyboard. Overlays stay above: a
	// plugin must never steal keys from a modal dialog.
	//
	// A chord already in flight also outranks the interceptor: its continuation
	// keys are plain runes (the `s` of `ctrl+k s`), which a modal plugin would
	// otherwise consume, silently breaking every chord binding.
	if r.chord == nil && r.KeyInterceptor != nil && r.KeyInterceptor(kev) {
		return EventConsumed
	}

	if kev.Key() == tcell.KeyEscape {
		for _, dismiss := range r.EscapeDismissers {
			if dismiss() {
				return EventConsumed
			}
		}
		if r.Focused != nil {
			if r.Focused.HandleEvent(ev) == EventConsumed {
				return EventConsumed
			}
		}
		if r.EscapeFallback != nil {
			r.EscapeFallback()
		}
		return EventConsumed
	}

	if res := r.handleChord(kev); res == EventConsumed {
		return EventConsumed
	}

	if r.Focused != nil {
		if r.Focused.HandleEvent(ev) == EventConsumed {
			return EventConsumed
		}
	}

	if res := r.handleGlobalKeys(kev); res == EventConsumed {
		return EventConsumed
	}

	return EventIgnored
}

func (r *Root) handleOverlay(ev tcell.Event) EventResult {
	if len(r.Overlays) == 0 {
		return EventIgnored
	}
	top := r.Overlays[len(r.Overlays)-1]
	slog.Debug("root", "action", "overlayIntercept", "modal", top.Modal, "count", len(r.Overlays))
	result := top.Widget.HandleEvent(ev)
	if result == EventCaptured {
		if r.TopOverlayWidget() == top.Widget {
			r.capturedWidget = top.Widget
		}
		r.mouseReceiver = top.Widget
		return EventConsumed
	}
	if top.Modal || result == EventConsumed {
		r.mouseReceiver = top.Widget
		return EventConsumed
	}
	return EventIgnored
}

func (r *Root) handleMouse(ev tcell.Event) EventResult {
	mev, ok := ev.(*tcell.EventMouse)
	if !ok {
		return EventIgnored
	}
	btn := mev.Buttons()

	if r.capturedWidget != nil {
		r.reconcilePointerCapture()
	}

	if r.capturedWidget != nil {
		if btn == tcell.ButtonNone {
			r.capturedWidget.HandleEvent(ev)
			r.capturedWidget = nil
			slog.Debug("root", "action", "mouseCapture", "state", "released")
			return EventConsumed
		}
		r.capturedWidget.HandleEvent(ev)
		slog.Debug("root", "action", "mouseCapture", "state", "active")
		return EventConsumed
	}

	if btn&tcell.Button2 != 0 && r.OnRightClick != nil {
		mx, my := mev.Position()
		slog.Debug("root", "action", "rightClick", "x", mx, "y", my)
		r.OnRightClick(mx, my)
		return EventConsumed
	}

	result := r.Main.HandleEvent(ev)
	if result == EventCaptured {
		r.capturedWidget = r.Main
		slog.Debug("root", "action", "mouseCapture", "state", "set")
		return EventConsumed
	}
	slog.Debug("root", "action", "mouseToMain", "result", result)
	return result
}

func (r *Root) handleChord(kev *tcell.EventKey) EventResult {
	editorAllowed := !r.rawKeysFocused()
	kev = term.ControlKeyEvent(kev, &r.ControlModifiers)
	if kev == nil {
		r.chord = nil
		return EventIgnored
	}
	if r.chord != nil {
		var next []int
		for _, ci := range r.chord.candidates {
			chord := r.ChordKeys[ci]
			if chord.EditorOnly && !editorAllowed {
				continue
			}
			if r.chord.stepIdx < len(chord.Steps) && matchKeyChord(kev, chord.Steps[r.chord.stepIdx]) {
				if r.chord.stepIdx+1 == len(chord.Steps) {
					r.chord = nil
					chord.Handler()
					return EventConsumed
				}
				next = append(next, ci)
			}
		}
		if len(next) > 0 {
			r.chord.candidates = next
			r.chord.stepIdx++
			return EventConsumed
		}
		r.chord = nil
	}

	var candidates []int
	for i, chord := range r.ChordKeys {
		if chord.EditorOnly && !editorAllowed {
			continue
		}
		if len(chord.Steps) > 1 && matchKeyChord(kev, chord.Steps[0]) {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) > 0 {
		r.chord = &chordState{candidates: candidates, stepIdx: 1}
		return EventConsumed
	}

	return EventIgnored
}

func (r *Root) handleGlobalKeys(kev *tcell.EventKey) EventResult {
	kev = term.ControlKeyEvent(kev, &r.ControlModifiers)
	if kev == nil {
		return EventIgnored
	}
	for _, gk := range r.GlobalKeys {
		if matchKey(kev, gk) {
			gk.Handler()
			return EventConsumed
		}
	}
	return EventIgnored
}

func (r *Root) Render(cells [][]term.Cell) {
	r.frame = renderFrame{}
	surface := NewRenderSurface(cells, Rect{X: 0, Y: 0, W: r.Width, H: r.Height})
	surface.frame = &r.frame
	// A modal overlay suppresses placements so images don't cover dialogs; unlocking first lets dialog text paint in the same frame.
	if !r.HasOverlay() {
		surface.SetImageLayer(r.ImageLayer)
	} else if r.ImageLayer != nil {
		r.ImageLayer.UnlockAll()
	}
	if r.HighlightDividers {
		r.frame.dividers = &r.dividers
	}
	r.Main.Render(surface)
	r.reconcilePointerCapture()
	if r.HighlightDividers {
		r.highlightDivider(surface, r.dividers)
		clear(r.dividers)
		r.dividers = r.dividers[:0]
	} else if r.hoverDivider != nil {
		r.clearDividerHover()
	}

	_, menuOpen := r.TopOverlayWidget().(*ContextMenuWidget)
	if !r.HasOverlay() || menuOpen {
		var debug Rect
		if r.DebugToolbar != nil {
			r.DebugToolbar.render(surface)
			debug = r.DebugToolbar.rect
		}
		if r.MergeToolbar != nil {
			r.MergeToolbar.render(surface, debug)
		}
	} else if r.MergeToolbar != nil {
		r.MergeToolbar.rect = Rect{}
	}

	if r.ButtonHover != nil && !r.HasOverlay() {
		r.ButtonHover.Render(surface)
	}
	if r.Toast != nil {
		r.Toast.Layout(r.Width, r.Height)
		if r.ImageLayer != nil {
			r.ImageLayer.Occlude(tttimage.Rect(r.Toast.GetRect()))
		}
		r.Toast.Render(surface)
	}

	for _, overlay := range r.Overlays {
		overlay.Widget.SetRect(Rect{X: 0, Y: 0, W: r.Width, H: r.Height})
		overlay.Widget.Render(surface)
	}
	if r.ImageLayer != nil {
		r.ImageLayer.UnlockChanged()
	}
}

func (r *Root) HasOverlay() bool {
	return len(r.Overlays) > 0
}

func (r *Root) HasModalOverlay() bool {
	for _, o := range r.Overlays {
		if o.Modal {
			return true
		}
	}
	return false
}

func (r *Root) TopOverlayWidget() Widget {
	if len(r.Overlays) == 0 {
		return nil
	}
	return r.Overlays[len(r.Overlays)-1].Widget
}

func (r *Root) PushOverlay(o Overlay) {
	r.cancelTerminalKey()
	r.chord = nil
	r.ClearEditorLinkHover()
	r.CancelPointerCapture()
	o.returnFocus = r.Focused
	r.Overlays = append(r.Overlays, o)
	slog.Debug("root", "action", "pushOverlay", "count", len(r.Overlays), "modal", o.Modal)
}

// PopOverlay removes the top overlay and returns the widget that was focused
// when it was pushed. That widget may since have been hidden or removed.
func (r *Root) PopOverlay() Widget {
	if len(r.Overlays) == 0 {
		return nil
	}
	if r.capturedWidget == r.TopOverlayWidget() {
		r.CancelPointerCapture()
	}
	top := r.Overlays[len(r.Overlays)-1]
	r.Overlays = r.Overlays[:len(r.Overlays)-1]
	slog.Debug("root", "action", "popOverlay", "count", len(r.Overlays))
	return top.returnFocus
}

// RemoveOverlay removes the overlay holding the given widget without disturbing
// overlays above it, and returns the widget that was focused when it was pushed.
func (r *Root) RemoveOverlay(w Widget) Widget {
	for i, o := range r.Overlays {
		if o.Widget == w {
			if r.capturedWidget == w {
				r.CancelPointerCapture()
			}
			// Overlays above w that would return focus to it inherit w's own
			// return target, since w is about to disappear.
			for j := i + 1; j < len(r.Overlays); j++ {
				if r.Overlays[j].returnFocus == w {
					r.Overlays[j].returnFocus = o.returnFocus
				}
			}
			r.Overlays = append(r.Overlays[:i], r.Overlays[i+1:]...)
			slog.Debug("root", "action", "removeOverlay", "count", len(r.Overlays))
			return o.returnFocus
		}
	}
	return nil
}

// Refocusing the already-focused widget is a no-op: a click inside the focused
// pane routes through here, and blurring it first would discard transient state
// such as an open dropdown.
func (r *Root) SetFocus(w Widget) {
	if adapter, ok := w.(controlModifierSetter); ok {
		adapter.SetControlModifiers(&r.ControlModifiers)
	}
	if r.Focused == w {
		return
	}
	r.cancelTerminalKey()
	r.ClearEditorLinkHover()
	r.chord = nil
	if r.capturedWidget != nil {
		r.CancelPointerCapture()
	}
	if r.Focused != nil {
		if setter, ok := r.Focused.(interface{ SetFocused(bool) }); ok {
			setter.SetFocused(false)
		}
	}
	r.Focused = w
	if setter, ok := w.(interface{ SetFocused(bool) }); ok {
		setter.SetFocused(true)
	}
}

// ClaimFocus is SetFocus for a deliberate move made while handling a click:
// until the next mouse press, FocusClaimed tells the click-to-focus of the pane
// that received the click, which runs after the pane's own handlers, to leave
// the focus where it is.
func (r *Root) ClaimFocus(w Widget) {
	r.SetFocus(w)
	r.focusClaimed = true
}

func (r *Root) FocusClaimed() bool { return r.focusClaimed }

func (r *Root) CursorPosition() (x, y int, visible bool) {
	if len(r.Overlays) > 0 {
		top := r.Overlays[len(r.Overlays)-1]
		if cp, ok := top.Widget.(CursorProvider); ok {
			if x, y, vis := cp.CursorPosition(); vis {
				return x, y, true
			}
			// non-modal overlays (e.g. find bar) may lose focus to the editor;
			// fall through so the focused widget can show its cursor instead
			if top.Modal {
				return 0, 0, false
			}
		}
	}
	if r.Focused != nil {
		if cp, ok := r.Focused.(CursorProvider); ok {
			return cp.CursorPosition()
		}
	}
	return 0, 0, false
}
