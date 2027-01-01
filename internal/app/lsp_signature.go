package app

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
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
	active := a.EditorGroup.SignatureHelp != nil
	if active {
		a.refreshSignatureHelp()
	}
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
	source := a.documentRead(path, lang)
	eligible := source.targets[:0]
	for _, d := range source.targets {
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
		if a.completion.signatureDelay != nil {
			a.completion.signatureDelay.Stop()
		}
		source.targets = eligible
		a.requestSignatureHelp(source, line, col, ch, active)
	}
}

// refreshSignatureHelp asks again once typing pauses. Only the server knows
// whether the cursor is still in the call, e.g. after deleting its parenthesis
// or inside a callback.
func (a *App) refreshSignatureHelp() {
	delay := time.Duration(a.Settings.Autocomplete.Debounce) * time.Millisecond
	if a.completion.signatureDelay == nil {
		a.completion.signatureDelay = NewTask[struct{}](a, asynctask.TaskOptions{Delay: delay})
	}
	a.completion.signatureDelay.Schedule(func(context.Context) (struct{}, error) {
		return struct{}{}, nil
	}, func(struct{}, error) {
		if a.EditorGroup.SignatureHelp == nil || !a.EditorGroup.IsEditorActive() {
			return
		}
		path, lang := a.editorPathLang()
		source := a.documentRead(path, lang)
		source.targets = slices.DeleteFunc(source.targets, func(d lspDocumentTarget) bool {
			return d.doc == nil || a.LspManager.ReadyClient(d.Server, d.root) == nil
		})
		if len(source.targets) > 0 {
			line, col := a.EditorGroup.ActiveCursor()
			a.requestSignatureHelp(source, line, col, "", true)
		}
	})
}

func (a *App) requestSignatureHelp(source documentRead, line, col int, ch string, active bool) {
	path := source.targets[0].path
	uri, wireCol := FileURI(path), a.lspColumn(path, line, col)
	if a.completion.signature == nil {
		a.completion.signature = NewTask[*SignatureHelpResult](a, asynctask.TaskOptions{})
	}
	read := func(ctx context.Context, d lspDocumentTarget) (*lsp.SignatureHelp, error) {
		attempt, cancel := lsp.WithRequestTimeout(ctx)
		defer cancel()
		client, err := a.lspDocumentClient(attempt, source.manager, d)
		if err != nil || client == nil || !client.SupportsSignatureHelp() || ch != "" && !client.TriggersSignatureHelp(ch, active) {
			return nil, err
		}
		if !a.lspDocs.targetsCurrent([]lspDocumentTarget{d}) {
			return nil, nil
		}
		return client.SignatureHelp(attempt, uri, line, wireCol)
	}
	var chosen lspDocumentTarget
	a.completion.signature.Schedule(func(ctx context.Context) (*SignatureHelpResult, error) {
		var failed error
		for _, d := range source.targets {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			sig, err := read(ctx, d)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil {
				slog.Debug("lsp signatureHelp", "server", d.Server, "err", err)
				failed = err
				continue
			}
			if sig == nil || len(sig.Signatures) == 0 {
				continue
			}
			result := LspToSignatureHelpResult(sig)
			if strings.TrimSpace(result.Label) == "" || !a.lspDocs.targetsCurrent([]lspDocumentTarget{d}) {
				continue
			}
			chosen = d
			slog.Debug("lsp signature help response", "server", d.Server, "label", result.Label)
			return result, nil
		}
		if ch == "" {
			// A failed refresh says nothing about the call: keep the hint.
			return nil, failed
		}
		return nil, nil
	}, func(result *SignatureHelpResult, err error) {
		if err != nil || !source.bufferCurrent(a) || !a.Settings.Autocomplete.Enabled || !a.Settings.Autocomplete.SignatureHelp {
			return
		}
		if result != nil && (!a.lspDocs.targetsCurrent([]lspDocumentTarget{chosen}) ||
			!source.manager.IsCurrentClient(chosen.Server, chosen.root, chosen.doc.client)) {
			return
		}
		a.applySignatureHelp(source.buf, line, col, result)
	})
}

func (a *App) ShowSignatureHelp(result *SignatureHelpResult) {
	w := ui.NewSignatureHelpWidget(result.Label, result.ParamStart, result.ParamEnd)
	a.EditorGroup.SignatureHelp = w
}
