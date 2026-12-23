package app

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

const (
	semanticTokensDelay          = 400 * time.Millisecond
	semanticTokensRefreshMaxWait = 2 * time.Second
)

// semanticTokensKey identifies the document state a token request answers for;
// see pullKey for why the version alone is not enough.
type semanticTokensKey struct {
	path       string
	version    int
	epoch      int
	root       string
	server     string
	languageID string
	// client is the publishing client, recorded on apply, so a delayed stop
	// from an old client cannot clear a replacement client's tokens.
	client *lsp.Client
}

type semanticTokensReply struct {
	tokens []lsp.SemanticToken
	client *lsp.Client
}

// LSPSemanticTokensRefresh reports that a server asked for its semantic tokens
// to be requested again, usually after its configuration changed.
type LSPSemanticTokensRefresh struct {
	Server string
}

type semanticTokenOwner struct {
	app *App
	// Edits, tab switches and server refreshes must supersede one another
	// for the same file without cancelling requests for other open files.
	requests  map[string]*asynctask.Task[semanticTokensReply]
	refreshes map[string]*asynctask.Task[struct{}]
	// applied records the server, root, and client that colored each document,
	// so a stopped root clears only its own tokens.
	applied map[string]semanticTokensKey
	// reported holds the last mapping notice logged for each server.
	reported map[string]string
}

func newSemanticTokenOwner(a *App) *semanticTokenOwner {
	return &semanticTokenOwner{
		app:       a,
		requests:  make(map[string]*asynctask.Task[semanticTokensReply]),
		refreshes: make(map[string]*asynctask.Task[struct{}]),
		applied:   make(map[string]semanticTokensKey),
		reported:  make(map[string]string),
	}
}

func (o *semanticTokenOwner) enabled() bool {
	return o != nil && o.app.EditorGroup != nil && o.app.LspManager != nil &&
		o.app.Settings.LSP.IsEnabled() && o.app.Settings.LSP.IsSemanticTokensEnabled()
}

func (o *semanticTokenOwner) Schedule(immediate bool) {
	if !o.enabled() || o.app.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := o.app.editorPathLang()
	o.schedule(path, lang, "", immediate)
}

func (o *semanticTokenOwner) RefreshAll() {
	if !o.enabled() {
		return
	}
	for _, d := range o.app.openEditorFiles() {
		o.schedule(d.Path, d.Language, "", true)
	}
}

func (o *semanticTokenOwner) schedule(path, lang, server string, immediate bool) {
	if path == "" {
		return
	}
	serverKey, languageID, ok := o.app.lspResolve(path, lang)
	if !ok || (server != "" && serverKey != server) {
		return
	}
	target := o.app.lspDocs.target(path, serverKey)
	if target.doc == nil {
		return
	}
	task := o.requests[path]
	if task == nil {
		task = NewTask[semanticTokensReply](o.app, asynctask.TaskOptions{Delay: semanticTokensDelay, KeepRunning: true})
		o.requests[path] = task
	} else if server == "" {
		// Only server refreshes can wait behind the current request.
		// Edits and view changes supersede both the running and queued work.
		task.Stop()
	}
	lines := o.app.lspLines(path)
	key := semanticTokensKey{
		path: path, version: target.version, epoch: target.epoch,
		root: target.root, server: serverKey, languageID: languageID,
	}
	task.Schedule(func(ctx context.Context) (semanticTokensReply, error) {
		client, err := o.app.lspDocumentClient(ctx, o.app.LspManager, target)
		if err != nil || client == nil {
			return semanticTokensReply{}, err
		}
		if !client.SupportsSemanticTokens() {
			return semanticTokensReply{client: client}, nil
		}
		result, err := client.SemanticTokens(ctx, FileURI(path))
		if err != nil {
			return semanticTokensReply{client: client}, err
		}
		return semanticTokensReply{tokens: lsp.DecodeSemanticTokens(result.Data, client.SemanticTokenLegend(), lines), client: client}, nil
	}, func(reply semanticTokensReply, err error) {
		o.app.applySemanticTokens(key, reply, err)
	})
	if immediate {
		task.Flush()
	}
}

// Debounce before taking document snapshots. A single server can send
// thousands of refreshes while indexing a workspace.
func (o *semanticTokenOwner) Refresh(server string) {
	if !o.enabled() || server == "" {
		return
	}
	task := o.refreshes[server]
	if task == nil {
		task = NewTask[struct{}](o.app, asynctask.TaskOptions{
			Delay: semanticTokensDelay, MaxWait: semanticTokensRefreshMaxWait, KeepRunning: true,
		})
		o.refreshes[server] = task
	}
	task.Schedule(func(context.Context) (struct{}, error) {
		return struct{}{}, nil
	}, func(_ struct{}, err error) {
		if err != nil || !o.enabled() {
			return
		}
		for _, d := range o.app.openEditorFiles() {
			o.schedule(d.Path, d.Language, server, true)
		}
	})
}

// Clear drops a document's tokens, so nothing still in flight for it can apply
// to a reopened document.
func (o *semanticTokenOwner) Clear(path string) {
	if o == nil {
		return
	}
	if task, ok := o.requests[path]; ok {
		delete(o.requests, path)
		o.app.releaseTask(task)
	}
	delete(o.applied, path)
	for _, group := range o.app.editorGroups() {
		group.SetDecorations(ui.SemanticTokensSource, path, nil)
	}
}

// ClearRoot drops the tokens one server root applied, unless a newer client
// took that root over: a delayed stop from the old client must not remove the
// replacement client's tokens. Tokens from the same server's other live roots
// stay on screen.
func (o *semanticTokenOwner) ClearRoot(server, root string) {
	if o == nil {
		return
	}
	for path, key := range o.applied {
		if key.server != server || key.root != root {
			continue
		}
		if o.app.LspManager != nil && o.app.LspManager.IsCurrentClient(server, root, key.client) {
			continue
		}
		delete(o.applied, path)
		for _, group := range o.app.editorGroups() {
			group.SetDecorations(ui.SemanticTokensSource, path, nil)
		}
	}
}

// ClearAll removes tokens from every document without stopping the task.
func (o *semanticTokenOwner) ClearAll() {
	if o == nil {
		return
	}
	clear(o.applied)
	for _, group := range o.app.editorGroups() {
		group.ClearDecorationsSource(ui.SemanticTokensSource)
	}
}

// Shutdown stops the request and clears every document, so nothing in flight
// can apply after the feature is disabled.
func (o *semanticTokenOwner) Shutdown() {
	if o == nil {
		return
	}
	for server, task := range o.refreshes {
		delete(o.refreshes, server)
		o.app.releaseTask(task)
	}
	for path, task := range o.requests {
		delete(o.requests, path)
		o.app.releaseTask(task)
	}
	o.ClearAll()
}

// semanticTokenKeyCurrent reports whether a token request's document state
// still holds.
func (a *App) semanticTokenKeyCurrent(key semanticTokensKey) bool {
	d := a.lspDocs.target(key.path, key.server)
	return a.Settings.LSP.IsEnabled() && a.Settings.LSP.IsSemanticTokensEnabled() &&
		d.doc != nil && d.version == key.version && d.epoch == key.epoch && d.root == key.root
}

func (a *App) applySemanticTokens(key semanticTokensKey, reply semanticTokensReply, err error) {
	if err != nil {
		slog.Debug("lsp semantic tokens failed", "path", key.path, "err", err)
		return
	}
	if !a.semanticTokenKeyCurrent(key) {
		return
	}
	// A result still in flight when its server stopped must not recolor the
	// document over the cleanup that follows.
	if reply.client == nil || a.LspManager == nil ||
		!a.LspManager.IsCurrentClient(key.server, key.root, reply.client) {
		return
	}
	kinds := a.semanticTokens.kinds(key.server, reply.client.SemanticTokenLegend().TokenTypes)
	decos := semanticTokenDecorations(a.Screen, reply.tokens, kinds)
	key.client = reply.client
	a.semanticTokens.applied[key.path] = key
	for _, group := range a.editorGroups() {
		group.SetDecorations(ui.SemanticTokensSource, key.path, decos)
	}
}

// lexicalTokenTypes are standard types ttt leaves to the grammar.
var lexicalTokenTypes = []string{"keyword", "modifier", "comment", "string", "number", "regexp", "operator", "label"}

// kinds resolves the server's token type mapping and logs, once, the types in
// its legend that have none, so users can map them in settings.
func (o *semanticTokenOwner) kinds(server string, legend []string) map[string]highlight.SemanticTokenKind {
	kinds := make(map[string]highlight.SemanticTokenKind)
	var invalid, unmapped []string
	for name, target := range langtools.SemanticTokenTypes(o.app.LspManager.ServerConfig(server)) {
		kind, ok := highlight.ParseSemanticTokenKind(target)
		if !ok {
			invalid = append(invalid, fmt.Sprintf("%s: %q", name, target))
			continue
		}
		kinds[name] = kind
	}
	for _, name := range legend {
		_, mapped := kinds[name]
		if !mapped && !highlight.IsSemanticTokenType(name) && !slices.Contains(lexicalTokenTypes, name) {
			unmapped = append(unmapped, name)
		}
	}
	slices.Sort(invalid)
	slices.Sort(unmapped)
	level, notice := "info", ""
	if len(unmapped) > 0 {
		notice = "semantic token types without a mapping: " + strings.Join(slices.Compact(unmapped), ", ")
	}
	if len(invalid) > 0 {
		level, notice = "warn", "invalid semanticTokenTypes: "+strings.Join(invalid, ", ")
	}
	if notice != "" && o.reported[server] != notice {
		o.app.LogOutput(level, "lsp:"+server, notice)
	}
	o.reported[server] = notice
	return kinds
}

// semanticTokenDecorations turns a server's tokens into foreground overrides.
// A token the active theme leaves at the default color, without a font style,
// is dropped, so the grammar keeps its own color there.
func semanticTokenDecorations(screen *term.TcellScreen, tokens []lsp.SemanticToken, kinds map[string]highlight.SemanticTokenKind) []ui.Decoration {
	if len(tokens) == 0 {
		return nil
	}
	decos := make([]ui.Decoration, 0, len(tokens))
	styles := make(map[highlight.SemanticTokenKind]term.Style)
	for _, tok := range tokens {
		kind := highlight.SemanticTokenKind{Type: tok.Type, Readonly: tok.Readonly, DefaultLibrary: tok.DefaultLibrary}
		if mapped, ok := kinds[tok.Type]; ok {
			kind.Type = mapped.Type
			kind.Readonly = kind.Readonly || mapped.Readonly
			kind.DefaultLibrary = kind.DefaultLibrary || mapped.DefaultLibrary
		}
		style, ok := styles[kind]
		if !ok {
			style = kind.Style()
			if screen != nil && leavesGrammarStyle(screen, style) {
				style = term.StyleDefault
			}
			styles[kind] = style
		}
		if style == term.StyleDefault || tok.Length <= 0 {
			continue
		}
		decos = append(decos, ui.Decoration{
			StartLine: tok.Line, StartCol: tok.Start,
			EndLine: tok.Line, EndCol: tok.Start + tok.Length,
			Text: true, Foreground: true, Style: style,
		})
	}
	return decos
}

func leavesGrammarStyle(screen *term.TcellScreen, style term.Style) bool {
	if !screen.HasDefaultForeground(style) {
		return false
	}
	s := screen.GetStyleMap()[style]
	hasFont := s.HasBold() || s.HasItalic() || s.HasUnderline() || s.HasStrikeThrough()
	return !hasFont || !highlight.SetsForeground(style)
}
