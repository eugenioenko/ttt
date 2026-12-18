package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
	"github.com/eugenioenko/ttt/internal/widgets"

	"github.com/gdamore/tcell/v3"
)

type workspaceSymbolsResult struct {
	Symbols    []lsp.WorkspaceSymbol
	Err        error
	Generation uint64
	Rank       int
}

var errWorkspaceSymbolsUnsupported = errors.New("workspace symbols unsupported")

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
	workspaceSymbolQueryDelay    = 500 * time.Millisecond
)

func (a *App) ShowWorkspaceSymbolSearch() {
	if a.Root.HasModalOverlay() {
		return
	}
	path, lang := a.editorPathLang()
	if a.EditorGroup.IsActiveVirtual() {
		path, lang = "", ""
	}
	targets := a.workspaceSymbolTargets(path, lang)
	if len(targets) == 0 {
		a.reportNoWorkspaceSymbolServer(lang)
		return
	}
	a.openWorkspaceSymbolPicker()
	r := &a.workspaceSymbols
	r.picker.OnSymbolQuery = func(query string) {
		query = strings.TrimSpace(query)
		if query == r.query {
			return
		}
		r.query = query
		r.resetQuery()
		r.picker.SetSymbolStatus("")
		r.picker.SetSymbols(nil)
		if query != "" {
			r.picker.SetSymbolStatus(i18n.Text("search.searching"))
			a.startWorkspaceSymbolQuery(targets, query)
		}
	}
}

type workspaceSymbolRequests struct {
	generation uint64
	cancel     context.CancelFunc
	pending    int
	succeeded  bool
	failure    *workspaceSymbolsResult
	picker     *ui.SelectDialogWidget
	matches    []workspaceSymbolMatch
	query      string
}

type workspaceSymbolKey struct {
	name, path string
	start      lsp.Position
}

type workspaceSymbolMatch struct {
	key      workspaceSymbolKey
	item     ui.PaletteItem
	location lsp.Location
	rank     int
}

func (r *workspaceSymbolRequests) begin(count int) (uint64, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.pending = count
	return r.generation, ctx
}

func (r *workspaceSymbolRequests) invalidate() {
	r.resetQuery()
	*r = workspaceSymbolRequests{generation: r.generation}
}

func (r *workspaceSymbolRequests) resetQuery() {
	if r.cancel != nil {
		r.cancel()
	}
	r.generation++
	r.cancel = nil
	r.pending = 0
	r.succeeded = false
	r.failure = nil
	r.matches = nil
}

func (r *workspaceSymbolRequests) shutdown() {
	r.invalidate()
}

func (a *App) requestWorkspaceSymbolsFrom(ctx context.Context, manager *lsp.Manager, target lspDocumentTarget, query string, gen uint64, rank int) {
	var client *lsp.Client
	var err error
	if target.sent != nil {
		client, err = a.lspDocumentClient(ctx, manager, target)
	} else {
		client, err = manager.ClientForLanguageCurrent(target.Server, target.root, func() bool { return ctx.Err() == nil })
	}
	var symbols []lsp.WorkspaceSymbol
	if err == nil {
		if client == nil || !client.SupportsWorkspaceSymbols() {
			err = errWorkspaceSymbolsUnsupported
		} else {
			symbols, err = client.WorkspaceSymbols(ctx, query)
		}
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil && err != errWorkspaceSymbolsUnsupported {
		slog.Error("lsp workspace/symbol", "server", target.Server, "err", lsp.SanitizeLSPText(err.Error(), maxWorkspaceSymbolErrorRunes))
	}
	_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&workspaceSymbolsResult{Symbols: symbols, Err: err, Generation: gen, Rank: rank}))
}

func (a *App) reportNoWorkspaceSymbolServer(lang string) {
	if lang != "" {
		a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
	} else {
		a.StatusWarn(i18n.Text("status.noLanguageServerForWorkspace"))
	}
}

func (a *App) startWorkspaceSymbolQuery(targets []lspDocumentTarget, query string) {
	gen, ctx := a.workspaceSymbols.begin(len(targets))
	manager := a.LspManager
	go func() {
		timer := time.NewTimer(workspaceSymbolQueryDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		for rank, target := range targets {
			go a.requestWorkspaceSymbolsFrom(ctx, manager, target, query, gen, rank)
		}
	}()
}

func (a *App) workspaceSymbolTargets(path, lang string) []lspDocumentTarget {
	if path != "" && lang != "" {
		targets := a.lspDocumentTargets(path, lang)
		for i := range targets {
			if targets[i].sent == nil {
				targets[i].root = a.lspWorkDirForServer(path, targets[i].Server)
			}
		}
		return targets
	}
	if a.LspManager == nil || !a.Settings.LSP.IsEnabled() {
		return nil
	}
	var targets []lspDocumentTarget
	roots := a.Workspace.Paths()
	for _, server := range a.LspManager.ConfiguredServers() {
		for _, root := range roots {
			targets = append(targets, lspDocumentTarget{Server: server, root: root})
		}
	}
	return targets
}

func (a *App) openWorkspaceSymbolPicker() {
	r := &a.workspaceSymbols
	r.picker = ui.NewSymbolDialogWidget()
	r.picker.Borders = a.Borders
	r.picker.Input.ControlModifiers = &a.Root.ControlModifiers
	r.picker.OnSymbolSelect = func(id string) {
		for _, match := range r.matches {
			if match.item.ID == id {
				a.DismissDialog()
				a.applyLocationResultAt(match.key.path, match.location)
				return
			}
		}
	}
	r.picker.OnDismiss = a.DismissDialog
	a.ShowDialog(r.picker)
}

func (a *App) applyWorkspaceSymbolsResult(v *workspaceSymbolsResult) {
	r := &a.workspaceSymbols
	if v.Generation != r.generation || r.pending == 0 {
		return
	}
	r.pending--
	if v.Err == nil {
		r.succeeded = true
		if matches := a.workspaceSymbolMatches(v.Symbols, v.Rank); len(matches) > 0 {
			r.merge(matches)
			items := make([]ui.PaletteItem, len(r.matches))
			for i, match := range r.matches {
				items[i] = match.item
			}
			r.picker.SetSymbols(items)
		}
	} else if r.failure == nil || (v.Err != errWorkspaceSymbolsUnsupported &&
		(r.failure.Err == errWorkspaceSymbolsUnsupported || v.Rank < r.failure.Rank)) {
		r.failure = v
	}
	if r.pending != 0 {
		return
	}
	r.cancel()
	if len(r.matches) != 0 {
		return
	}
	switch {
	case r.failure != nil && r.failure.Err != errWorkspaceSymbolsUnsupported:
		message := lsp.SanitizeLSPText(r.failure.Err.Error(), maxWorkspaceSymbolErrorRunes)
		r.picker.SetSymbolStatus(message)
	case r.succeeded:
		r.picker.SetSymbolStatus(i18n.Text("status.noWorkspaceSymbolsFound"))
	default:
		r.picker.SetSymbolStatus(i18n.Text("status.workspaceSymbolsNotSupported"))
	}
}

func (r *workspaceSymbolRequests) merge(matches []workspaceSymbolMatch) {
	combined := append(r.matches, matches...)
	slices.SortStableFunc(combined, func(a, b workspaceSymbolMatch) int {
		return cmp.Compare(a.rank, b.rank)
	})
	seen := make(map[workspaceSymbolKey]struct{}, len(combined))
	r.matches = combined[:0]
	for _, match := range combined {
		if _, ok := seen[match.key]; ok {
			continue
		}
		seen[match.key] = struct{}{}
		r.matches = append(r.matches, match)
		if len(r.matches) == maxWorkspaceSymbolPickerEntries {
			break
		}
	}
	clear(combined[len(r.matches):])
}

func (a *App) workspaceSymbolMatches(symbols []lsp.WorkspaceSymbol, rank int) []workspaceSymbolMatch {
	items, shown := a.workspaceSymbolPicker(symbols)
	matches := make([]workspaceSymbolMatch, len(items))
	for i, sym := range shown {
		path, _ := lsp.FilePathFromURI(sym.Location.URI)
		start := sym.Location.Range.Start
		matches[i] = workspaceSymbolMatch{
			key: workspaceSymbolKey{sym.Name, path, start},
			item: ui.PaletteItem{
				ID:     fmt.Sprintf("%q:%q:%d:%d", path, sym.Name, start.Line, start.Character),
				Label:  sym.Name,
				Detail: strings.TrimPrefix(items[i].Label, sym.Name+" — "),
			},
			location: sym.Location,
			rank:     rank,
		}
	}
	return matches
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
