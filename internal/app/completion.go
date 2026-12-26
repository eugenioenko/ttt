package app

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

type completionState struct {
	pendingVersion *uint64

	pathRead  *asynctask.Task[[]ui.CompletionItem]
	pathDelay *asynctask.Task[struct{}]
	pathPopup *pathCompletionTarget
	target    completionTarget
	typed     completionTarget
	lines     []string
	col       int
	debounce  *asynctask.Task[struct{}]
	delay     time.Duration
	reads     []*asynctask.Task[completionReply]
	resolve   *asynctask.Task[*lsp.CompletionItem]
	fallback  func()
	callbacks []func()
	signature *asynctask.Task[*SignatureHelpResult]

	signatureDelay *asynctask.Task[struct{}]
}

type completionReply struct {
	automatic bool
	items     []ui.CompletionItem
	lspItems  []CompletionSource
	lines     []string
	col       int
}

// A server may replace more than the current identifier, e.g. all of "bg-r" for
// a Tailwind class or the opening quote of a JSON key. Keep the fixed part when
// filtering as we type. When it is only punctuation it is optional for the
// primary, whose items can match the identifier alone.
func (r completionReply) setFilterPrefixes(target completionTarget, wireCol int, optional bool) {
	if target.line < 0 || target.line >= len(r.lines) || target.start <= 0 {
		return
	}
	line := r.lines[target.line]
	runes := []rune(line)
	if target.start > len(runes) {
		return
	}
	prefixes := make(map[int]string)
	for i, src := range r.lspItems {
		if src.item.TextEdit == nil {
			continue
		}
		span := src.item.TextEdit.EffectiveRange()
		start := span.Start.Character
		if span.Start.Line != target.line || span.End.Line != target.line || start < 0 || start >= wireCol || span.End.Character < wireCol {
			continue
		}
		if _, ok := prefixes[start]; !ok {
			col := min(lsp.UTF16ToRune(line, start), target.start)
			prefixes[start] = string(runes[col:target.start])
		}
		r.items[i].FilterPrefix = prefixes[start]
		r.items[i].FilterPrefixOpt = optional && !strings.ContainsFunc(prefixes[start], isIdentRune)
	}
}

// completionTarget is the word a completion request was made for. A reply is
// shown only while the cursor is still in it, so a late one cannot open the
// popup after the cursor moved to another word, line, or file.
type completionTarget struct {
	buf         *buffer.Buffer
	line, start int
}

func (a *App) currentCompletionTarget() completionTarget {
	line, start, _ := a.identStart()
	return completionTarget{buf: a.EditorGroup.ActiveBuffer(), line: line, start: start}
}

// suggestAfterEdit suggests only for typing. Backspace keeps suggestions going
// in the word just typed, so correcting a typo brings them back. Undo, rename,
// format and the like must not open a list that takes the next Enter or Tab.
func (a *App) suggestAfterEdit(kind ui.EditKind) {
	target := a.currentCompletionTarget()
	switch {
	case kind == ui.EditTyped:
		a.completion.typed = target
	case kind == ui.EditBackspace && (a.IsAutocompleteActive() || a.completion.typed == target):
	default:
		a.completion.typed = completionTarget{}
		a.completion.cancelResolve()
		if a.completion.debounce != nil {
			a.completion.debounce.Stop()
		}
		return
	}
	a.ScheduleAutocomplete()
}

// ScheduleAutocomplete runs auto-suggest once typing pauses, if the cursor is
// still in the word being typed. Navigation does not stop the debounce.
func (a *App) ScheduleAutocomplete() {
	a.completion.cancelResolve()
	if !a.Settings.Autocomplete.Enabled || !a.Settings.Autocomplete.AutoSuggest {
		return
	}
	delay := time.Duration(a.Settings.Autocomplete.Debounce) * time.Millisecond
	if a.completion.debounce == nil || a.completion.delay != delay {
		if a.completion.debounce != nil {
			a.completion.debounce.Close()
		}
		a.completion.debounce = NewTask[struct{}](a, asynctask.TaskOptions{Delay: delay})
		a.completion.delay = delay
	}
	target := a.currentCompletionTarget()
	pathTarget := a.currentPathCompletionTarget()
	a.completion.debounce.Schedule(func(context.Context) (struct{}, error) {
		return struct{}{}, nil
	}, func(_ struct{}, err error) {
		if err == nil && a.currentCompletionTarget() == target &&
			(pathTarget.buf == nil || a.currentPathCompletionTarget() == pathTarget) {
			a.HandleAutocompleteTrigger()
		}
	})
}

// HandleAutocompleteTrigger requests completions when auto-suggest fires.
func (a *App) HandleAutocompleteTrigger() {
	triggerChar := a.charBeforeCursor()
	isTrigger := a.isCompletionTrigger(triggerChar)
	if isTrigger && a.IsAutocompleteActive() {
		a.DismissAutocomplete()
	}
	// Keep filtering locally unless typing invalidated a provider still in flight.
	v := a.completion.pendingVersion
	if a.IsAutocompleteActive() && (v == nil || *v == a.editorBufferVersion() || a.completion.pathPopup != nil) {
		return
	}
	if prefix := a.currentPrefix(); len(prefix) >= 1 || isTrigger || a.currentPathCompletionTarget().buf != nil {
		path, lang := a.editorPathLang()
		line, col := a.EditorGroup.ActiveCursor()
		if a.cursorInComment() && !a.triggeredInComment(triggerChar, isTrigger) {
			return
		}
		a.RequestCompletions(path, lang, line, col, triggerChar)
	}
}

func (a *App) cursorInComment() bool {
	e := a.EditorGroup.Editor
	return e != nil && e.Buf != nil && e.Highlighter.InComment(e.Buf, e.Cursor.Line, e.Cursor.Col-1)
}

// triggeredInComment tells documentation, such as "@param name", from prose.
// The debounce can fire at the trigger character or partway through the word
// behind it. A trigger character inside a word, as in "background-color" or
// "user@example", does not count.
func (a *App) triggeredInComment(char string, isTrigger bool) bool {
	if char == " " {
		return isTrigger
	}
	line, start, _ := a.identStart()
	runes := []rune(a.EditorGroup.Editor.Buf.Lines[line])
	if start == 0 || runes[start-1] == ' ' || start > 1 && isIdentRune(runes[start-2]) {
		return false
	}
	return a.isCompletionTrigger(string(runes[start-1]))
}

type CompletionSource struct {
	client *lsp.Client
	item   *lsp.CompletionItem
}

func (a *App) RequestCompletions(path, lang string, line, col int, triggerChar string) {
	a.completion.stopReads()
	pathTarget := a.currentPathCompletionTarget()
	providers := a.lspDocumentTargets(path, lang)
	if len(providers) == 0 || a.EditorGroup.ActiveBuffer() == nil {
		a.requestPathCompletions(pathTarget)
		return
	}
	target := a.currentCompletionTarget()
	// Asked outside a word without its own trigger character, a server lists
	// everything it knows.
	onlyTriggered := triggerChar != "" && a.currentPrefix() == "" && pathTarget.buf == nil
	lines := a.lspLines(path)
	wireCol := lsp.PositionToUTF16(lines, lsp.Position{Line: line, Character: col}).Character
	manager := a.LspManager
	request := func(ctx context.Context, client *lsp.Client) (completionReply, error) {
		var trigger *lsp.CompletionContext
		if triggerChar != "" {
			for _, tc := range client.CompletionTriggerCharacters() {
				if triggerChar == tc {
					trigger = &lsp.CompletionContext{
						TriggerKind:      lsp.CompletionTriggerTriggerCharacter,
						TriggerCharacter: triggerChar,
					}
					break
				}
			}
		}
		if trigger == nil {
			trigger = &lsp.CompletionContext{TriggerKind: lsp.CompletionTriggerInvoked}
		}
		slog.Debug("lsp completion request", "path", path, "line", line, "col", col, "triggerChar", triggerChar)
		items, err := client.Completion(ctx, FileURI(path), line, wireCol, trigger)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("lsp completion", "err", err)
			}
			return completionReply{}, err
		}
		slog.Debug("lsp completion response", "count", len(items))
		sources := make([]CompletionSource, len(items))
		for j := range items {
			sources[j] = CompletionSource{client, &items[j]}
		}
		return completionReply{items: LspToUICompletions(items, lines), lspItems: sources, lines: lines, col: col}, nil
	}
	version, remaining := a.editorBufferVersion(), len(providers)
	fallback := func() {
		if pathTarget.buf != nil && !a.IsAutocompleteActive() {
			a.requestPathCompletions(pathTarget)
			pathTarget = pathCompletionTarget{}
		}
	}
	if remaining > 1 {
		a.completion.pendingVersion = &version
		if pathTarget.buf != nil && a.tasks.post != nil {
			if a.completion.pathDelay == nil {
				a.completion.pathDelay = NewTask[struct{}](a, asynctask.TaskOptions{Delay: 250 * time.Millisecond})
			}
			a.completion.pathDelay.Schedule(func(context.Context) (struct{}, error) {
				return struct{}{}, nil
			}, func(struct{}, error) { fallback() })
		}
	}
	items := make([][]ui.CompletionItem, remaining)
	sources := make([][]CompletionSource, remaining)
	for i, p := range providers {
		if i == len(a.completion.reads) {
			a.completion.reads = append(a.completion.reads, NewTask[completionReply](a, asynctask.TaskOptions{}))
		}
		a.completion.reads[i].Schedule(func(ctx context.Context) (completionReply, error) {
			client, err := a.lspDocumentClient(ctx, manager, p)
			if err != nil || client == nil || !client.AcceptsCompletion() {
				return completionReply{}, err
			}
			if onlyTriggered && !slices.Contains(client.CompletionTriggerCharacters(), triggerChar) {
				return completionReply{}, nil
			}
			reply, err := request(ctx, client)
			if len(reply.items) > 0 {
				reply.setFilterPrefixes(target, wireCol, i == 0)
			}
			return reply, err
		}, func(reply completionReply, err error) {
			// A queued full-text change may have superseded the snapshot we used
			// to convert offsets, even if the cursor is still in the same word.
			if a.currentCompletionTarget() != target || a.editorBufferVersion() != version {
				return
			}
			remaining--
			if err == nil && len(reply.items) > 0 && a.lspDocs.target(path, p.Server).doc == p.doc &&
				manager.ReadyClient(p.Server, p.root) == reply.lspItems[0].client {
				if len(providers) > 1 {
					for j, batch := range sources {
						if len(batch) > 0 && manager.ReadyClient(providers[j].Server, providers[j].root) != batch[0].client {
							items[j], sources[j] = nil, nil
						}
					}
					items[i], sources[i] = reply.items, reply.lspItems
					reply.items, reply.lspItems = slices.Concat(items...), slices.Concat(sources...)
				}
				reply.automatic = triggerChar != ""
				a.applyCompletionReply(target, reply)
			}
			if remaining == 0 {
				a.completion.pendingVersion = nil
				fallback()
			}
		})
	}
}

func (s *completionState) cancelResolve() {
	s.fallback = nil
	if s.resolve != nil {
		s.resolve.Stop()
	}
}

// Acceptance precedes the next input even when the server is still resolving
// the item. Apply its original edit before a key or paste changes the buffer.
func (s *completionState) flushAccepted() {
	if insert := s.fallback; insert != nil {
		s.cancelResolve()
		insert()
		s.runDeferredPlugins()
	}
}

func (s *completionState) runDeferredPlugins() {
	for s.fallback == nil && len(s.callbacks) > 0 {
		callback := s.callbacks[0]
		s.callbacks[0] = nil
		s.callbacks = s.callbacks[1:]
		callback()
	}
}

func (s *completionState) stopReads() {
	s.cancelResolve()
	if s.pathDelay != nil {
		s.pathDelay.Stop()
	}
	if s.pathRead != nil {
		s.pathRead.Stop()
	}
	s.pendingVersion = nil
	for _, task := range s.reads {
		task.Stop()
	}
}

func (s *completionState) shutdown() {
	s.stopReads()
	s.callbacks = nil
}

// CloseAutocomplete dismisses the popup on the user's behalf and cancels the
// suggestion still on its way. Accepting inserts a word, which schedules
// auto-suggest for it; without this the popup reopened and Enter accepted
// again instead of breaking the line, and Escape did not stick.
func (a *App) CloseAutocomplete() {
	a.DismissAutocomplete()
	a.completion.typed = completionTarget{}
	if a.completion.debounce != nil {
		a.completion.debounce.Stop()
	}
	a.completion.stopReads()
}

// applySignatureHelp shows result while the cursor is still on the requested
// line, at or after the requested column.
func (a *App) applySignatureHelp(buf *buffer.Buffer, line, col int, result *SignatureHelpResult) {
	curLine, curCol := a.EditorGroup.ActiveCursor()
	if a.EditorGroup.ActiveBuffer() != buf || curLine != line || curCol < col {
		return
	}
	if result == nil || result.Label == "" {
		a.EditorGroup.SignatureHelp = nil
		return
	}
	a.ShowSignatureHelp(result)
}

// DismissSignatureHelp hides the popup and cancels a request still on its way.
func (a *App) DismissSignatureHelp() {
	a.EditorGroup.SignatureHelp = nil
	if a.completion.signature != nil {
		a.completion.signature.Stop()
	}
	if a.completion.signatureDelay != nil {
		a.completion.signatureDelay.Stop()
	}
}
