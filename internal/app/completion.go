package app

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
)

type completionState struct {
	docs           map[completionDocumentKey]*completionDocument
	restarting     map[string]pendingRestart
	pendingVersion *uint64

	pathRead  *asynctask.Task[[]ui.CompletionItem]
	pathDelay *asynctask.Task[struct{}]
	pathPopup *pathCompletionTarget
	target    completionTarget
	lines     []string
	col       int
	debounce  *asynctask.Task[struct{}]
	delay     time.Duration
	reads     []*asynctask.Task[completionReply]
	resolve   *asynctask.Task[*lsp.CompletionItem]
	fallback  func()
	callbacks []func()
	signature *asynctask.Task[*SignatureHelpResult]
}

type completionReply struct {
	items    []ui.CompletionItem
	lspItems []CompletionSource
	lines    []string
	col      int
}

// A specialist may replace more than the current identifier, e.g. all of
// "bg-r" for a Tailwind class. Keep the fixed part when filtering as we type.
func (r completionReply) setFilterPrefixes(target completionTarget, wireCol int) {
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
		a.RequestCompletions(path, lang, line, col, triggerChar)
	}
}

type CompletionSource struct {
	client *lsp.Client
	item   *lsp.CompletionItem
}

func (a *App) RequestCompletions(path, lang string, line, col int, triggerChar string) {
	a.completion.stopReads()
	pathTarget := a.currentPathCompletionTarget()
	providers := a.lspProviders(path, lang)
	if len(providers) == 0 || a.EditorGroup.ActiveBuffer() == nil {
		a.requestPathCompletions(pathTarget)
		return
	}
	target := a.currentCompletionTarget()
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
	roots := make([]string, remaining)
	for i, p := range providers {
		if i == len(a.completion.reads) {
			a.completion.reads = append(a.completion.reads, NewTask[completionReply](a, asynctask.TaskOptions{}))
		}
		root, sent, doc := a.completion.document(a, path, p.Server, i == 0)
		roots[i] = root
		epoch := a.lspEpochs[p.Server]
		a.completion.reads[i].Schedule(func(ctx context.Context) (completionReply, error) {
			if sent == nil {
				return completionReply{}, nil
			}
			select {
			case <-sent:
			case <-ctx.Done():
				return completionReply{}, ctx.Err()
			}
			if !a.lspEpochIsCurrent(p.Server, epoch) {
				return completionReply{}, context.Canceled
			}
			client := manager.ReadyClient(p.Server, root)
			if client == nil || (doc != nil && doc.client != client) || !client.SupportsCompletion() {
				return completionReply{}, nil
			}
			reply, err := request(ctx, client)
			if i > 0 && len(reply.items) > 0 {
				reply.setFilterPrefixes(target, wireCol)
			}
			return reply, err
		}, func(reply completionReply, err error) {
			// A queued full-text change may have superseded the snapshot we used
			// to convert offsets, even if the cursor is still in the same word.
			if a.currentCompletionTarget() != target || a.editorBufferVersion() != version {
				return
			}
			remaining--
			if err == nil && len(reply.items) > 0 && a.lspEpochIsCurrent(p.Server, epoch) &&
				manager.ReadyClient(p.Server, root) == reply.lspItems[0].client {
				if len(providers) > 1 {
					for j, batch := range sources {
						if len(batch) > 0 && manager.ReadyClient(providers[j].Server, roots[j]) != batch[0].client {
							items[j], sources[j] = nil, nil
						}
					}
					items[i], sources[i] = reply.items, reply.lspItems
					reply.items, reply.lspItems = slices.Concat(items...), slices.Concat(sources...)
				}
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

func (s *completionState) shutdown(a *App) {
	s.stopReads()
	s.callbacks = nil
	clear(s.restarting)
	a.lspDocRootsMu.Lock()
	clear(s.docs)
	a.lspDocRootsMu.Unlock()
}

// CloseAutocomplete dismisses the popup on the user's behalf and cancels the
// suggestion still on its way. Accepting inserts a word, which schedules
// auto-suggest for it; without this the popup reopened and Enter accepted
// again instead of breaking the line, and Escape did not stick.
func (a *App) CloseAutocomplete() {
	a.DismissAutocomplete()
	if a.completion.debounce != nil {
		a.completion.debounce.Stop()
	}
	a.completion.stopReads()
}

// RequestSignatureHelp asks the server for the signature at line and col once
// changeDone, if non-nil, reports that the didChange for the same edit was
// sent. The reply is shown only while the cursor is still on that line, at or
// after col.
func (a *App) RequestSignatureHelp(path, lang string, line, col int, changeDone <-chan struct{}) {
	serverKey, _, ok := a.lspResolve(path, lang)
	buf := a.EditorGroup.ActiveBuffer()
	if !ok || buf == nil {
		return
	}
	wireCol := a.lspColumn(path, line, col)
	workDir := a.lspWorkDirFor(path, lang)
	manager := a.LspManager
	if a.completion.signature == nil {
		a.completion.signature = NewTask[*SignatureHelpResult](a, asynctask.TaskOptions{})
	}
	a.completion.signature.Schedule(func(ctx context.Context) (*SignatureHelpResult, error) {
		if changeDone != nil {
			select {
			case <-changeDone:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		client, err := manager.ClientForLanguage(serverKey, workDir)
		if err != nil {
			slog.Error("lsp client", "err", err)
			return nil, err
		}
		sig, err := client.SignatureHelp(ctx, FileURI(path), line, wireCol)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("lsp signatureHelp", "err", err)
			}
			return nil, err
		}
		if sig == nil || len(sig.Signatures) == 0 {
			return nil, nil
		}
		result := LspToSignatureHelpResult(sig)
		if result.Label != "" {
			slog.Debug("lsp signature help response", "label", result.Label)
		}
		return result, nil
	}, func(result *SignatureHelpResult, err error) {
		if err == nil {
			a.applySignatureHelp(buf, line, col, result)
		}
	})
}

// applySignatureHelp shows result while the cursor is still on the requested
// line, at or after the requested column.
func (a *App) applySignatureHelp(buf *buffer.Buffer, line, col int, result *SignatureHelpResult) {
	curLine, curCol := a.EditorGroup.ActiveCursor()
	if result == nil || result.Label == "" || a.EditorGroup.ActiveBuffer() != buf || curLine != line || curCol < col {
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
}
