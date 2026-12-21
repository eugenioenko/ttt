package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/highlight"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/ui"
)

const semanticTokensDelay = 400 * time.Millisecond

// semanticTokensSource keeps the server's tokens apart from other decoration
// sources on the same lines.
const semanticTokensSource = "lsp:semanticTokens"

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

// semanticTokenOwner owns the debounced request for the active document. The
// server's tokens replace the grammar's colors on the lines they cover; they
// are dropped when the file closes, the server stops, or the feature is
// switched off.
type semanticTokenOwner struct {
	app    *App
	active *asynctask.Task[semanticTokensReply]
	// refreshes holds one task per document for the paths that refresh every
	// open document. Sending them all through active would cancel all but the
	// last, because active is debounced and replaced on each request.
	refreshes map[string]*asynctask.Task[semanticTokensReply]
	// applied records the server, root, and client that colored each document,
	// so a stopped root clears only its own tokens.
	applied map[string]semanticTokensKey
}

func newSemanticTokenOwner(a *App) *semanticTokenOwner {
	return &semanticTokenOwner{
		app:       a,
		active:    NewTask[semanticTokensReply](a, asynctask.TaskOptions{Delay: semanticTokensDelay}),
		refreshes: make(map[string]*asynctask.Task[semanticTokensReply]),
		applied:   make(map[string]semanticTokensKey),
	}
}

// Schedule asks the active document's server for its tokens, after a keystroke
// settles, and replaces the ones on screen once they arrive.
func (o *semanticTokenOwner) Schedule(immediate bool) {
	if o == nil || o.app.EditorGroup == nil || o.app.LspManager == nil ||
		!o.app.Settings.LSP.IsEnabled() || !o.app.Settings.LSP.IsSemanticTokensEnabled() ||
		o.app.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := o.app.editorPathLang()
	o.schedule(path, lang, immediate)
}

func (o *semanticTokenOwner) schedule(path, lang string, immediate bool) {
	o.scheduleTask(o.active, path, lang, immediate)
}

// RefreshAll asks every open document for its tokens. A path that clears all
// tokens must use this: Schedule only reaches the active document, which would
// leave every other tab without colors.
func (o *semanticTokenOwner) RefreshAll() {
	if o == nil || o.app.EditorGroup == nil || o.app.LspManager == nil ||
		!o.app.Settings.LSP.IsEnabled() || !o.app.Settings.LSP.IsSemanticTokensEnabled() {
		return
	}
	activePath, _ := o.app.editorPathLang()
	activeEditor := o.app.EditorGroup.IsEditorActive() && !o.app.EditorGroup.IsActiveVirtual()
	for _, d := range o.app.openEditorFiles() {
		if activeEditor && d.Path == activePath {
			o.Schedule(true)
			continue
		}
		o.scheduleRefresh(d.Path, d.Language)
	}
}

func (o *semanticTokenOwner) scheduleRefresh(path, lang string) {
	task := o.refreshes[path]
	if task == nil {
		task = NewTask[semanticTokensReply](o.app, asynctask.TaskOptions{})
		o.refreshes[path] = task
	}
	o.scheduleTask(task, path, lang, false)
}

func (o *semanticTokenOwner) scheduleTask(task *asynctask.Task[semanticTokensReply], path, lang string, immediate bool) {
	if path == "" {
		return
	}
	serverKey, languageID, ok := o.app.lspResolve(path, lang)
	if !ok {
		return
	}
	target := o.app.lspDocs.target(path, serverKey)
	if target.doc == nil {
		return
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

// Refresh re-requests tokens for every document served by server, not only the
// active one: a configuration change affects all of them.
func (o *semanticTokenOwner) Refresh(server string) {
	if o == nil || o.app.EditorGroup == nil || o.app.LspManager == nil ||
		!o.app.Settings.LSP.IsEnabled() || !o.app.Settings.LSP.IsSemanticTokensEnabled() {
		return
	}
	// Requests in flight were built for the old configuration, so their
	// replies must not land after the clear and restore the old colors.
	o.active.Stop()
	activePath, _ := o.app.editorPathLang()
	activeEditor := o.app.EditorGroup.IsEditorActive() && !o.app.EditorGroup.IsActiveVirtual()
	activeRescheduled := false
	for _, d := range o.app.openEditorFiles() {
		if key, _, ok := o.app.lspResolve(d.Path, d.Language); !ok || key != server {
			continue
		}
		o.Clear(d.Path)
		if activeEditor && d.Path == activePath {
			o.Schedule(true)
			activeRescheduled = true
			continue
		}
		o.scheduleRefresh(d.Path, d.Language)
	}
	// The stop above cancelled the active request even when another server
	// owns it, so it is requested again when the loop did not cover it.
	if activeEditor && !activeRescheduled {
		o.Schedule(false)
	}
}

// Clear drops a document's tokens, so nothing still in flight for it can apply
// to a reopened document.
func (o *semanticTokenOwner) Clear(path string) {
	if o == nil {
		return
	}
	if task, ok := o.refreshes[path]; ok {
		delete(o.refreshes, path)
		o.app.releaseTask(task)
	}
	delete(o.applied, path)
	for _, group := range o.app.editorGroups() {
		group.SetDecorations(semanticTokensSource, path, nil)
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
			group.SetDecorations(semanticTokensSource, path, nil)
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
		group.ClearDecorationsSource(semanticTokensSource)
	}
}

// Shutdown stops the request and clears every document, so nothing in flight
// can apply after the feature is disabled.
func (o *semanticTokenOwner) Shutdown() {
	if o == nil {
		return
	}
	o.active.Stop()
	for path, task := range o.refreshes {
		delete(o.refreshes, path)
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
	decos := semanticTokenDecorations(a.Screen, reply.tokens)
	key.client = reply.client
	a.semanticTokens.applied[key.path] = key
	for _, group := range a.editorGroups() {
		group.SetDecorations(semanticTokensSource, key.path, decos)
	}
}

// semanticTokenDecorations turns a server's tokens into foreground overrides.
// A token the active theme leaves at the default color is dropped, so the
// grammar keeps its own color there.
func semanticTokenDecorations(screen *term.TcellScreen, tokens []lsp.SemanticToken) []ui.Decoration {
	if len(tokens) == 0 {
		return nil
	}
	decos := make([]ui.Decoration, 0, len(tokens))
	styles := make(map[highlight.SemanticTokenKind]term.Style)
	for _, tok := range tokens {
		kind := highlight.SemanticTokenKind{Type: tok.Type, Readonly: tok.Readonly, DefaultLibrary: tok.DefaultLibrary}
		style, ok := styles[kind]
		if !ok {
			style = kind.Style()
			if screen != nil && screen.HasDefaultForeground(style) {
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
