package app

import (
	"context"
	"log/slog"
	"strings"

	"github.com/eugenioenko/ttt/internal/asynctask"
	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/ui"
)

func (a *App) CheckSignatureHelpTrigger() {
	if !a.Settings.Autocomplete.Enabled || !a.Settings.Autocomplete.SignatureHelp {
		return
	}
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	editor := a.EditorGroup.Editor
	line := editor.Cursor.Line
	col := editor.Cursor.Col
	if col <= 0 || line >= len(editor.Buf.Lines) {
		return
	}
	runes := []rune(editor.Buf.Lines[line])
	if col > len(runes) {
		return
	}
	ch := string(runes[col-1])
	if ch == ")" {
		a.DismissSignatureHelp()
		return
	}
	path, lang := a.editorPathLang()
	active := a.EditorGroup.SignatureHelp != nil
	targets := a.lspDocumentTargets(path, lang)
	eligible := targets[:0]
	for _, d := range targets {
		if d.doc == nil {
			continue
		}
		c := a.LspManager.ReadyClient(d.Server, d.root)
		// Until initialization completes, only the default triggers are known.
		if (c == nil && (ch == "(" || ch == ",")) || (c != nil && c.TriggersSignatureHelp(ch, active)) {
			eligible = append(eligible, d)
		}
	}
	if len(eligible) > 0 {
		a.requestSignatureHelp(eligible, line, col, ch, active)
	}
}

func (a *App) requestSignatureHelp(targets []lspDocumentTarget, line, col int, ch string, active bool) {
	path := targets[0].path
	manager, buf := a.LspManager, a.EditorGroup.ActiveBuffer()
	uri, wireCol := FileURI(path), a.lspColumn(path, line, col)
	if a.completion.signature == nil {
		a.completion.signature = NewTask[*SignatureHelpResult](a, asynctask.TaskOptions{})
	}
	read := func(ctx context.Context, d lspDocumentTarget) (*lsp.SignatureHelp, error) {
		attempt, cancel := lsp.WithRequestTimeout(ctx)
		defer cancel()
		client, err := a.lspDocumentClient(attempt, manager, d)
		if err != nil || client == nil || !client.TriggersSignatureHelp(ch, active) {
			return nil, err
		}
		return client.SignatureHelp(attempt, uri, line, wireCol)
	}
	var chosen lspDocumentTarget
	a.completion.signature.Schedule(func(ctx context.Context) (*SignatureHelpResult, error) {
		for _, d := range targets {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			sig, err := read(ctx, d)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				slog.Debug("lsp signatureHelp", "server", d.Server, "err", err)
				continue
			}
			if sig == nil || len(sig.Signatures) == 0 {
				continue
			}
			result := LspToSignatureHelpResult(sig)
			if strings.TrimSpace(result.Label) == "" || a.lspDocs.target(path, d.Server).doc != d.doc {
				continue
			}
			chosen = d
			slog.Debug("lsp signature help response", "server", d.Server, "label", result.Label)
			return result, nil
		}
		return nil, nil
	}, func(result *SignatureHelpResult, err error) {
		if err != nil || a.LspManager != manager || !a.Settings.LSP.IsEnabled() || !a.Settings.Autocomplete.Enabled ||
			!a.Settings.Autocomplete.SignatureHelp || a.EditorGroup.ActiveFilePath() != path {
			return
		}
		if result != nil && (a.lspDocs.target(path, chosen.Server).doc != chosen.doc ||
			!manager.IsCurrentClient(chosen.Server, chosen.root, chosen.doc.client)) {
			return
		}
		a.applySignatureHelp(buf, line, col, result)
	})
}

func (a *App) ShowSignatureHelp(result *SignatureHelpResult) {
	w := ui.NewSignatureHelpWidget(result.Label, result.ParamStart, result.ParamEnd)
	a.EditorGroup.SignatureHelp = w
}
