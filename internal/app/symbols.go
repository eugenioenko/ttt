package app

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

// RefreshSymbols re-requests the outline for the active file. Cheap no-op
// unless the Outline panel is the active sidebar panel.
func (a *App) RefreshSymbols() {
	if a.Symbols == nil || a.Sidebar.ActivePanel != "outline" {
		a.stopSymbolsTask()
		return
	}
	path, lang := a.editorPathLang()
	if path == "" || !a.EditorGroup.IsEditorActive() || a.EditorGroup.IsActiveVirtual() {
		a.stopSymbolsTask()
		a.Symbols.Path = ""
		a.Symbols.Clear()
		return
	}
	a.RequestDocumentSymbols(path, lang)
}

// ApplySymbols replaces the outline content and syncs its selection to the
// current cursor position.
func (a *App) ApplySymbols(symbols []lsp.DocumentSymbol) {
	a.Symbols.SetSymbols(symbols)
	line, _ := a.EditorGroup.ActiveCursor()
	a.Symbols.SelectNearest(line)
}

type symbolsReply struct {
	source  *documentRead
	symbols []lsp.DocumentSymbol
	status  string
}

func (a *App) RequestDocumentSymbols(path, lang string) {
	a.stopSymbolsTask()
	samePath := a.Symbols.Path == path
	a.Symbols.Path = path
	fallback := a.fallbackSymbols(path, lang)
	source := a.documentRead(path, lang)
	if len(source.targets) == 0 {
		if len(fallback) == 0 && lang != "" && !strings.EqualFold(lang, "plaintext") {
			a.Symbols.SetStatus(i18n.Format("status.noLanguageServerFor", i18n.Args{"lang": lang}))
			return
		}
		a.ApplySymbols(fallback)
		return
	}
	if !slices.ContainsFunc(source.targets, func(d lspDocumentTarget) bool { return d.doc != nil }) {
		if len(fallback) > 0 {
			a.ApplySymbols(fallback)
			return
		}
		command := source.manager.ServerConfig(source.targets[0].Server).Command
		if len(command) > 0 {
			if _, err := exec.LookPath(command[0]); err != nil {
				a.Symbols.SetStatus(i18n.Format("status.isNotInstalled", i18n.Args{"program": command[0]}))
				return
			}
		}
		a.Symbols.SetStatus(i18n.Text("lsp.languageServerUnavailable"))
		return
	}
	// Keep the current outline on same-file refreshes to avoid flicker on save.
	if len(fallback) > 0 {
		a.ApplySymbols(fallback)
	} else if !samePath || a.Symbols.Tree.ItemCount() == 0 {
		a.Symbols.SetStatus(i18n.Text("status.loadingSymbols"))
	}
	uri, lines := FileURI(path), a.lspLines(path)
	a.scheduleSymbols(path, func(ctx context.Context) (symbolsReply, error) {
		replies, err := readProviders(ctx, a, source, nil, func(ctx context.Context, _ lspDocumentTarget, c *lsp.Client) ([]lsp.DocumentSymbol, error) {
			if !c.SupportsDocumentSymbols() {
				return nil, errProviderUnavailable
			}
			return readSymbolsWithRetry(ctx, func(ctx context.Context) ([]lsp.DocumentSymbol, error) {
				return c.DocumentSymbols(ctx, uri)
			})
		})
		reply := symbolsReply{source: &source, symbols: fallback}
		if err != nil {
			reply.status = providerStatus(err)
		} else if symbols := mergeSymbols(replies); len(symbols) > 0 {
			runeSymbols(lines, symbols)
			reply.symbols = symbols
		}
		return reply, nil
	})
}

func (a *App) scheduleSymbols(path string, work func(context.Context) (symbolsReply, error)) {
	if a.symbolsTask == nil {
		a.symbolsTask = NewTask[symbolsReply](a, asynctask.TaskOptions{})
	}
	// Save, restart, and panel activation must refresh even an unchanged file.
	a.symbolsTask.Schedule(work, func(reply symbolsReply, err error) {
		if err == nil {
			a.applySymbolsReply(path, reply)
		}
	})
}

func (a *App) applySymbolsReply(path string, reply symbolsReply) {
	if path != a.EditorGroup.ActiveFilePath() {
		return
	}
	if reply.source != nil && !reply.source.current(a) {
		a.RefreshSymbols()
		return
	}
	if len(reply.symbols) == 0 && reply.status != "" {
		a.Symbols.SetStatus(reply.status)
	} else {
		a.ApplySymbols(reply.symbols)
	}
}

func (a *App) stopSymbolsTask() {
	if a.symbolsTask != nil {
		a.symbolsTask.Stop()
	}
}

func readSymbolsWithRetry(ctx context.Context, read func(context.Context) ([]lsp.DocumentSymbol, error)) ([]lsp.DocumentSymbol, error) {
	symbols, err := read(ctx)
	if err == nil {
		return symbols, nil
	}
	// One retry absorbs cold-start latency and didOpen races.
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return read(ctx)
	}
}
