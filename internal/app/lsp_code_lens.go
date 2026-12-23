package app

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
	"github.com/gdamore/tcell/v3"
)

const (
	codeLensDelay  = 350 * time.Millisecond
	codeLensSource = "lsp:codeLens"
)

// codeLensKey identifies the document state a code lens request answers for;
// see pullKey for why the version alone is not enough.
type codeLensKey struct {
	path    string
	version int
	epoch   int
	root    string
}

type codeLensReply struct {
	lenses []lsp.CodeLens
	client *lsp.Client
}

// LSPCodeLensRefresh reports that a server asked for its code lenses to be
// requested again, usually after its configuration changed.
type LSPCodeLensRefresh struct {
	Server string
}

type codeLensCache struct {
	key    codeLensKey
	server string
	// client is the publishing client, so a delayed stop from an old client
	// cannot clear a replacement client's lenses.
	client *lsp.Client
	// generation distinguishes a replacement lens set from the one before it,
	// even when both answer the same document state.
	generation uint64
	// lenses holds the displayed lenses, indexed by the action ID on the
	// decoration that draws each one.
	lenses []lsp.CodeLens
}

type codeLensOwner struct {
	app        *App
	tasks      map[string]*asynctask.Task[codeLensReply]
	byFile     map[string]codeLensCache
	generation uint64
	// session identifies the LSP-enabled lifetime of the cache, so a command
	// sent before Shutdown or ClearAll cannot act after re-enable.
	session uint64
	actions sync.WaitGroup
}

func newCodeLensOwner(a *App) *codeLensOwner {
	return &codeLensOwner{
		app:     a,
		tasks:   map[string]*asynctask.Task[codeLensReply]{},
		byFile:  map[string]codeLensCache{},
		session: 1,
	}
}

func (o *codeLensOwner) enabled() bool {
	return o != nil && o.app.EditorGroup != nil && o.app.LspManager != nil &&
		o.app.Settings.LSP.IsEnabled() && o.app.Settings.LSP.IsCodeLensEnabled()
}

// Schedule asks the active document's server for its code lenses after a
// keystroke settles, or at once for a tab switch or startup.
func (o *codeLensOwner) Schedule(immediate bool) {
	if !o.enabled() || o.app.EditorGroup.IsActiveVirtual() {
		return
	}
	path, lang := o.app.editorPathLang()
	o.schedule(path, lang, "", immediate)
}

// Refresh re-requests code lenses for every open document served by server,
// not only the active one.
func (o *codeLensOwner) Refresh(server string) {
	if !o.enabled() {
		return
	}
	for _, d := range o.app.openEditorFiles() {
		if key, _, ok := o.app.lspResolve(d.Path, d.Language); !ok || key != server {
			continue
		}
		o.schedule(d.Path, d.Language, server, true)
	}
}

func (o *codeLensOwner) RefreshAll() {
	if !o.enabled() {
		return
	}
	for _, d := range o.app.openEditorFiles() {
		o.schedule(d.Path, d.Language, "", true)
	}
}

func (o *codeLensOwner) schedule(path, lang, server string, immediate bool) {
	if path == "" {
		return
	}
	serverKey, _, ok := o.app.lspResolve(path, lang)
	if !ok || (server != "" && serverKey != server) {
		return
	}
	target := o.app.lspDocs.target(path, serverKey)
	if target.doc == nil {
		return
	}
	key := codeLensKey{path: path, version: target.version, epoch: target.epoch, root: target.root}
	task := o.tasks[path]
	if task == nil {
		task = NewTask[codeLensReply](o.app, asynctask.TaskOptions{Delay: codeLensDelay})
		o.tasks[path] = task
	}
	task.Schedule(func(ctx context.Context) (codeLensReply, error) {
		client, err := o.app.lspDocumentClient(ctx, o.app.LspManager, target)
		if err != nil || client == nil {
			return codeLensReply{}, err
		}
		lenses, err := client.CodeLenses(ctx, FileURI(path))
		if err != nil {
			return codeLensReply{}, err
		}
		if client.SupportsCodeLensResolve() {
			lenses = resolveCodeLenses(ctx, client, lenses)
		}
		return codeLensReply{lenses: lenses, client: client}, nil
	}, func(reply codeLensReply, err error) {
		o.app.applyCodeLenses(key, serverKey, reply, err)
	})
	if immediate {
		task.Flush()
	}
}

// resolveCodeLenses asks the server to fill in each lens it returned without a
// command. Resolves run concurrently so a file with many lenses does not wait
// for them one after another; a lens whose resolve fails keeps its original
// form and is not drawn.
func resolveCodeLenses(ctx context.Context, client *lsp.Client, lenses []lsp.CodeLens) []lsp.CodeLens {
	out := slices.Clone(lenses)
	resolved := make([]*lsp.CodeLens, len(lenses))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, lens := range lenses {
		if lens.Command != nil && lens.Command.Command != "" {
			continue
		}
		wg.Add(1)
		go func(i int, lens lsp.CodeLens) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			if result, err := client.ResolveCodeLens(ctx, lens); err == nil && result != nil {
				resolved[i] = result
			}
		}(i, lens)
	}
	wg.Wait()
	for i, lens := range resolved {
		if lens != nil {
			out[i] = *lens
		}
	}
	return out
}

func (o *codeLensOwner) Clear(path string) {
	if o == nil {
		return
	}
	if task, ok := o.tasks[path]; ok {
		delete(o.tasks, path)
		o.app.releaseTask(task)
	}
	delete(o.byFile, path)
	for _, group := range o.app.editorGroups() {
		group.SetDecorations(codeLensSource, path, nil)
	}
}

// ClearRoot drops the lenses one server root published, unless a newer client
// took that root over: a delayed stop from the old client must not remove the
// replacement client's lenses.
func (o *codeLensOwner) ClearRoot(server, root string) {
	if o == nil {
		return
	}
	for path, cached := range o.byFile {
		if cached.server != server || cached.key.root != root {
			continue
		}
		if o.app.LspManager != nil && o.app.LspManager.IsCurrentClient(server, root, cached.client) {
			continue
		}
		o.Clear(path)
	}
}

func (o *codeLensOwner) ClearAll() {
	if o == nil {
		return
	}
	o.session++
	clear(o.byFile)
	for _, group := range o.app.editorGroups() {
		group.ClearDecorationsSource(codeLensSource)
	}
}

func (o *codeLensOwner) Shutdown() {
	if o == nil {
		return
	}
	o.session++
	for path, task := range o.tasks {
		delete(o.tasks, path)
		o.app.releaseTask(task)
	}
	clear(o.byFile)
}

func (a *App) codeLensKeyCurrent(key codeLensKey, server string) bool {
	d := a.lspDocs.target(key.path, server)
	return a.Settings.LSP.IsEnabled() && a.Settings.LSP.IsCodeLensEnabled() && d.doc != nil &&
		d.version == key.version && d.epoch == key.epoch && d.root == key.root
}

func (a *App) applyCodeLenses(key codeLensKey, serverKey string, reply codeLensReply, err error) {
	if err != nil {
		slog.Debug("lsp code lens failed", "path", key.path, "err", err)
		if a.codeLenses != nil {
			delete(a.codeLenses.byFile, key.path)
		}
		for _, group := range a.editorGroups() {
			group.SetDecorations(codeLensSource, key.path, nil)
		}
		return
	}
	if !a.codeLensKeyCurrent(key, serverKey) {
		return
	}
	decos, lenses := codeLensDecorations(reply.lenses, a.lspLines(key.path))
	if a.codeLenses != nil {
		a.codeLenses.generation++
		a.codeLenses.byFile[key.path] = codeLensCache{
			key: key, server: serverKey, client: reply.client,
			generation: a.codeLenses.generation, lenses: lenses,
		}
	}
	for _, group := range a.editorGroups() {
		group.SetDecorations(codeLensSource, key.path, decos)
	}
}

// codeLensDecorations turns a server's code lenses into clickable notes above
// the line each lens ranges over. Lenses with no command, a title that cannot
// be drawn on one line, or a line outside the document are dropped. The
// returned slice holds the drawn lenses in decoration order, indexed by the
// action IDs placed on the decorations.
func codeLensDecorations(lenses []lsp.CodeLens, lines []string) ([]ui.Decoration, []lsp.CodeLens) {
	var decos []ui.Decoration
	var drawn []lsp.CodeLens
	for _, lens := range lenses {
		if lens.Command == nil || lens.Command.Command == "" {
			continue
		}
		title := strings.TrimSpace(lens.Command.Title)
		line := lens.Range.Start.Line
		if title == "" || line < 0 || line >= len(lines) || strings.ContainsFunc(title, isControlRune) {
			continue
		}
		action := strconv.Itoa(len(drawn))
		drawn = append(drawn, lens)
		decos = append(decos, ui.Decoration{
			StartLine:  line,
			EndLine:    line,
			Note:       title,
			NoteAbove:  true,
			NoteAction: action,
			NoteNoFill: true,
			NoteNoPad:  true,
			NoteInline: true,
			Style:      term.StyleNote,
		})
	}
	return decos, drawn
}

// ShowCodeLensPicker lists the active file's code lenses and runs the chosen
// lens through the same path as a click on its note.
func (a *App) ShowCodeLensPicker() {
	if !a.Settings.LSP.IsCodeLensEnabled() {
		a.StatusNotify(i18n.Text("status.noCodeLensesAvailable"))
		return
	}
	if !a.EditorGroup.IsEditorActive() {
		a.StatusWarn(i18n.Text("status.noActiveEditor"))
		return
	}
	if a.Root.HasModalOverlay() {
		return
	}
	path := a.EditorGroup.ActiveFilePath()
	var cached codeLensCache
	ok := false
	if a.codeLenses != nil {
		cached, ok = a.codeLenses.byFile[path]
	}
	if !ok || !a.codeLensKeyCurrent(cached.key, cached.server) {
		a.StatusNotify(i18n.Text("status.noCodeLensesAvailable"))
		return
	}
	var items []widgets.SelectItem
	for i, lens := range cached.lenses {
		if lens.Command == nil {
			continue
		}
		title := strings.TrimSpace(lens.Command.Title)
		if title == "" {
			continue
		}
		items = append(items, widgets.SelectItem{
			ID:    strconv.Itoa(i),
			Label: i18n.Format("codeLens.item", i18n.Args{"title": title, "line": lens.Range.Start.Line + 1}),
		})
	}
	if len(items) == 0 {
		a.StatusNotify(i18n.Text("status.noCodeLensesAvailable"))
		return
	}
	generation := cached.generation
	a.ShowSelectDialog(i18n.Text("command.runCodeLens"), items, func(id string) {
		current, ok := a.codeLenses.byFile[path]
		if !ok || current.generation != generation {
			return
		}
		a.runCodeLensAction(path, id)
	}, nil)
}

// runCodeLensAction executes the code lens a clicked note points at. If the
// lens still has no command, it resolves the lens first when the server
// supports codeLens/resolve.
func (a *App) runCodeLensAction(path, action string) {
	if a.codeLenses == nil {
		return
	}
	cached, ok := a.codeLenses.byFile[path]
	if !ok || !a.codeLensKeyCurrent(cached.key, cached.server) {
		return
	}
	index, err := strconv.Atoi(action)
	if err != nil || index < 0 || index >= len(cached.lenses) {
		return
	}
	lens := cached.lenses[index]
	generation := cached.generation
	session := a.codeLenses.session
	target, manager := a.lspDocs.target(path, cached.server), a.LspManager
	a.codeLenses.actions.Go(func() {
		ctx, cancel := lsp.WithRequestTimeout(context.Background())
		defer cancel()
		client, err := a.lspDocumentClient(ctx, manager, target)
		if err != nil || client == nil {
			if err != nil && a.Screen != nil {
				_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeLensCommandResult{Path: path, Generation: generation, Session: session, Err: err}))
			}
			return
		}
		command := lens.Command
		if command == nil || command.Command == "" {
			if !client.SupportsCodeLensResolve() {
				return
			}
			resolved, err := client.ResolveCodeLens(ctx, lens)
			if err != nil {
				if a.Screen != nil {
					_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeLensCommandResult{Path: path, Generation: generation, Session: session, Err: err}))
				}
				return
			}
			if resolved == nil || resolved.Command == nil || resolved.Command.Command == "" {
				return
			}
			command = resolved.Command
		}
		if command.Command == lsp.ShowReferencesCommand {
			locations, ok := lsp.ParseShowReferences(*command)
			if !ok {
				return
			}
			if a.Screen != nil {
				_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeLensCommandResult{
					Path: path, Generation: generation, Session: session, References: locations, ShowReferences: len(locations) != 1, Jump: len(locations) == 1,
				}))
			}
			return
		}
		if command.Command == lsp.RoslynCommandPeekReferences {
			uri, pos, ok := lsp.ParseRoslynPeekReferences(*command)
			if !ok {
				return
			}
			locations, err := client.References(ctx, uri, pos.Line, pos.Character, true)
			if a.Screen != nil {
				_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeLensCommandResult{
					Path: path, Generation: generation, Session: session, Err: err, References: locations, ShowReferences: err == nil,
				}))
			}
			return
		}
		err = client.ExecuteCommand(command.Command, command.Arguments)
		if a.Screen != nil {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&CodeLensCommandResult{Path: path, Generation: generation, Session: session, Err: err}))
		}
	})
}

func (a *App) handleCodeLensCommandResult(v *CodeLensCommandResult) {
	if !a.codeLenses.enabled() {
		return
	}
	if v.Session == 0 || v.Session != a.codeLenses.session {
		return
	}
	cached, ok := a.codeLenses.byFile[v.Path]
	if !ok {
		return
	}
	if v.Err != nil {
		a.StatusWarn(v.Err.Error())
		return
	}
	if !v.Jump && !v.ShowReferences {
		return
	}
	if v.Generation == 0 || v.Generation != cached.generation {
		a.StatusNotify(i18n.Text("status.codeLensStale"))
		return
	}
	if !a.codeLensKeyCurrent(cached.key, cached.server) {
		a.StatusNotify(i18n.Text("status.codeLensStale"))
		return
	}
	if v.Jump && len(v.References) > 0 {
		a.jumpToLocation(v.References[0])
		return
	}
	if len(v.References) == 0 {
		a.StatusNotify(i18n.Text("status.noReferencesFound"))
		return
	}
	a.ShowReferences(v.References)
}
