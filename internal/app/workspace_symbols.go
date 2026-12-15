package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

type WorkspaceSymbolsResult struct {
	Symbols    []lsp.WorkspaceSymbol
	Err        error
	Generation uint64
}

// maxWorkspaceSymbolPickerEntries bounds the dialog entries built for one
// reply, independent of how many records the caller already holds.
const maxWorkspaceSymbolPickerEntries = 1000

// maxWorkspaceSymbolPickerRecords bounds how many records the picker will
// even examine for one reply, so a direct caller supplying arbitrarily many
// rejected records cannot make it scan unbounded input. The RPC path already
// supplies at most the client's 1000-record ceiling; this bounds the rest.
const maxWorkspaceSymbolPickerRecords = 10000

const (
	maxWorkspaceSymbolLabelRunes = 1024
	maxWorkspaceSymbolNameRunes  = 256
	maxWorkspaceSymbolErrorRunes = 512
)

// ShowWorkspaceSymbolSearch prompts for a query, then asks the active file's
// language server for workspace/symbol matches.
func (a *App) ShowWorkspaceSymbolSearch() {
	if a.Root.HasModalOverlay() {
		return
	}
	path, lang := a.editorPathLang()
	if path == "" || lang == "" {
		return
	}
	// Opening a new prompt supersedes any still-pending earlier search:
	// its reply must not open a picker over this input.
	a.workspaceSymbols.invalidate()
	a.ShowInputDialogEx(i18n.Text("command.goToWorkspaceSymbol"), i18n.Text("lsp.symbolName"), "", i18n.Text("general.search"), func(query string) {
		a.RequestWorkspaceSymbols(path, lang, query)
	})
}

// workspaceSymbolRequests owns the request lifecycle of workspace/symbol
// searches: generation identity, cancellation, the fetch goroutine, and
// shutdown. It is only mutated on the main thread. Results are typed
// (WorkspaceSymbolsResult) and carry the generation from start, so a late
// reply from a superseded search is rejected by accept instead of
// reopening the picker; applying an accepted result to the UI stays in
// App.applyWorkspaceSymbolsResult on the event loop.
type workspaceSymbolRequests struct {
	generation uint64
	cancel     context.CancelFunc
}

type workspaceSymbolRequest struct {
	serverKey string
	workDir   string
	query     string
}

func (r *workspaceSymbolRequests) begin() (uint64, context.Context) {
	r.generation++
	if r.cancel != nil {
		r.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	return r.generation, ctx
}

func (r *workspaceSymbolRequests) invalidate() {
	r.generation++
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (r *workspaceSymbolRequests) accept(v *WorkspaceSymbolsResult) bool {
	return v.Generation == r.generation
}

func (r *workspaceSymbolRequests) shutdown() {
	r.invalidate()
}

func (r *workspaceSymbolRequests) start(a *App, req workspaceSymbolRequest) {
	gen, ctx := r.begin()
	go func() {
		client, err := a.LspManager.ClientForLanguage(req.serverKey, req.workDir)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("lsp client", "err", lsp.SanitizeLSPText(err.Error(), maxWorkspaceSymbolErrorRunes))
			}
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Err: err, Generation: gen}))
			return
		}
		if !client.SupportsWorkspaceSymbols() {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Err: errors.New(i18n.Text("status.workspaceSymbolsNotSupported")), Generation: gen}))
			return
		}
		symbols, err := client.WorkspaceSymbols(ctx, req.query)
		if err != nil && ctx.Err() == nil {
			slog.Error("lsp workspace/symbol", "err", lsp.SanitizeLSPText(err.Error(), maxWorkspaceSymbolErrorRunes))
		}
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Symbols: symbols, Err: err, Generation: gen}))
	}()
}

func (a *App) RequestWorkspaceSymbols(path, lang, query string) {
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok {
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	a.workspaceSymbols.start(a, workspaceSymbolRequest{
		serverKey: serverKey,
		workDir:   a.lspWorkDirFor(path, lang),
		query:     query,
	})
}

func (a *App) applyWorkspaceSymbolsResult(v *WorkspaceSymbolsResult) {
	if !a.workspaceSymbols.accept(v) {
		return
	}
	if v.Err != nil {
		a.StatusWarn(lsp.SanitizeLSPText(v.Err.Error(), maxWorkspaceSymbolErrorRunes))
		return
	}
	if len(v.Symbols) == 0 {
		a.StatusNotify(i18n.Text("status.noWorkspaceSymbolsFound"))
		return
	}
	if a.Root != nil && a.Root.HasModalOverlay() {
		return
	}
	a.ShowWorkspaceSymbols(v.Symbols)
}

// ShowWorkspaceSymbols lists workspace/symbol matches; selecting one opens
// its file (even when it was not open) and jumps to the symbol. Listing or
// cancelling opens nothing. Records with an unsupported target URI or an
// invalid position never reach the picker, and at most
// maxWorkspaceSymbolPickerEntries entries are built.
func (a *App) ShowWorkspaceSymbols(symbols []lsp.WorkspaceSymbol) {
	items, shown := a.workspaceSymbolPicker(symbols)
	if len(items) == 0 {
		a.StatusNotify(i18n.Text("status.noWorkspaceSymbolsFound"))
		return
	}
	a.ShowSelectDialog(i18n.Text("command.goToWorkspaceSymbol"), items, func(id string) {
		idx, err := strconv.Atoi(id)
		if err != nil || idx < 0 || idx >= len(shown) {
			return
		}
		// Selection opens the destination validated here, passed through
		// directly — the URI is never reparsed into a different target.
		path, ok := lsp.FilePathFromURI(shown[idx].Location.URI)
		if !ok {
			return
		}
		a.applyLocationResultAt(path, shown[idx].Location)
	}, nil)
}

func (a *App) workspaceSymbolPicker(symbols []lsp.WorkspaceSymbol) ([]widgets.SelectItem, []lsp.WorkspaceSymbol) {
	capacity := min(len(symbols), maxWorkspaceSymbolPickerEntries)
	items := make([]widgets.SelectItem, 0, capacity)
	shown := make([]lsp.WorkspaceSymbol, 0, capacity)
	for i, sym := range symbols {
		if i >= maxWorkspaceSymbolPickerRecords || len(items) >= maxWorkspaceSymbolPickerEntries {
			break
		}
		path, ok := lsp.FilePathFromURI(sym.Location.URI)
		if !ok || !workspaceSymbolRangeOK(sym.Location.Range) {
			continue
		}
		name := lsp.SanitizeLSPText(sym.Name, maxWorkspaceSymbolNameRunes)
		if name == "" {
			continue
		}
		container := lsp.SanitizeLSPText(sym.ContainerName, maxWorkspaceSymbolNameRunes)
		detail := a.workspaceSymbolPath(path)
		if container != "" {
			detail = container + " · " + detail
		}
		label := fmt.Sprintf("%s — %s:%d", name, detail, sym.Location.Range.Start.Line+1)
		label = lsp.SanitizeLSPText(label, maxWorkspaceSymbolLabelRunes)
		items = append(items, widgets.SelectItem{ID: strconv.Itoa(len(shown)), Label: label})
		sym.Name = name
		sym.ContainerName = container
		shown = append(shown, sym)
	}
	return items, shown
}

// workspaceSymbolRangeOK validates a range handed to the picker. The LSP
// client already requires a complete, well-ordered range from the wire;
// here a zero End is the point-range shorthand (only Start set) that
// internal callers use, while any explicit End must still be a valid
// position not before Start.
func workspaceSymbolRangeOK(r lsp.Range) bool {
	if !lsp.ValidPosition(r.Start) || !lsp.ValidPosition(r.End) {
		return false
	}
	if r.End == (lsp.Position{}) {
		return true
	}
	if r.End.Line < r.Start.Line {
		return false
	}
	return r.End.Line > r.Start.Line || r.End.Character >= r.Start.Character
}

func (a *App) workspaceSymbolPath(path string) string {
	for _, root := range a.Workspace.Paths() {
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel
		}
	}
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel
		}
	}
	return path
}
