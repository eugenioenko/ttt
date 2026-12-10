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
	Symbols []lsp.WorkspaceSymbol
	Err     error
}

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
	a.ShowInputDialogEx(i18n.Text("command.goToWorkspaceSymbol"), i18n.Text("lsp.symbolName"), "", i18n.Text("general.search"), func(query string) {
		a.RequestWorkspaceSymbols(path, lang, query)
	})
}

func (a *App) RequestWorkspaceSymbols(path, lang, query string) {
	serverKey, _, ok := a.lspResolve(path, lang)
	if !ok {
		if lang != "" {
			a.StatusWarn(i18n.Format("status.languageServerIsNotConfigured", i18n.Args{"lang": lang}))
		}
		return
	}
	workDir := a.lspWorkDirFor(path, lang)
	go func() {
		client, err := a.LspManager.ClientForLanguage(serverKey, workDir)
		if err != nil {
			slog.Error("lsp client", "err", err)
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Err: err}))
			return
		}
		if !client.SupportsWorkspaceSymbols() {
			_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Err: errors.New(i18n.Text("status.workspaceSymbolsNotSupported"))}))
			return
		}
		symbols, err := client.WorkspaceSymbols(context.Background(), query)
		if err != nil {
			slog.Error("lsp workspace/symbol", "err", err)
		}
		_ = a.Screen.PostEvent(tcell.NewEventInterrupt(&WorkspaceSymbolsResult{Symbols: symbols, Err: err}))
	}()
}

func (a *App) applyWorkspaceSymbolsResult(v *WorkspaceSymbolsResult) {
	if v.Err != nil {
		a.StatusWarn(v.Err.Error())
		return
	}
	if len(v.Symbols) == 0 {
		a.StatusNotify(i18n.Text("status.noWorkspaceSymbolsFound"))
		return
	}
	a.ShowWorkspaceSymbols(v.Symbols)
}

// ShowWorkspaceSymbols lists workspace/symbol matches; selecting one opens
// its file (even when it was not open) and jumps to the symbol.
func (a *App) ShowWorkspaceSymbols(symbols []lsp.WorkspaceSymbol) {
	items := make([]widgets.SelectItem, len(symbols))
	for i, sym := range symbols {
		label := sym.Name
		path := URIToPath(sym.Location.URI)
		detail := a.workspaceSymbolPath(path)
		if sym.ContainerName != "" {
			detail = sym.ContainerName + " · " + detail
		}
		label = fmt.Sprintf("%s — %s:%d", label, detail, sym.Location.Range.Start.Line+1)
		items[i] = widgets.SelectItem{ID: strconv.Itoa(i), Label: label}
	}
	a.ShowSelectDialog(i18n.Text("command.goToWorkspaceSymbol"), items, func(id string) {
		idx, err := strconv.Atoi(id)
		if err != nil || idx < 0 || idx >= len(symbols) {
			return
		}
		a.jumpToLocation(symbols[idx].Location)
	}, nil)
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
