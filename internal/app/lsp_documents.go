package app

import (
	"strings"
	"sync"

	"github.com/eugenioenko/ttt/internal/config"
)

// EnsureLSPOpen covers tabs opened from CLI args before callbacks were wired.
func (a *App) EnsureLSPOpen(path string) {
	if path == "" || !a.EditorGroup.IsEditorActive() || a.EditorGroup.IsActiveVirtual() {
		return
	}
	a.NotifyLSPOpen(path, a.EditorGroup.ActiveLanguage(), a.EditorGroup.Editor.Buf.Lines)
}

func (a *App) NotifyLSPOpen(path, lang string, lines []string) {
	a.syncLSPDocuments(path, lang, lines, "didOpen")
}

// The returned channel tracks only the primary. Each provider has its own send queue.
func (a *App) NotifyLSPChange(path, lang string, lines []string) <-chan struct{} {
	if sent := a.syncLSPDocuments(path, lang, lines, "didChange"); sent != nil {
		return sent
	}
	done := make(chan struct{})
	close(done)
	return done
}

func (a *App) NotifyLSPSave(path, lang string, lines []string) {
	a.syncLSPDocuments(path, lang, lines, "didSave")
}

func (a *App) NotifyLSPClose(path, _ string) {
	a.lspDocs.closeDocuments(a, path)
	a.clearDocumentDiagnostics(path)
}

// reconcileLSPIgnore keeps open documents in sync when the global ignore list
// changes: excluded documents close so their diagnostics clear, and newly
// included ones reopen with the current editor text.
func (a *App) reconcileLSPIgnore(prev, next config.LSPSettings) {
	for _, d := range a.openEditorDocuments() {
		base := a.lspExclusionBase(d.Path)
		wasExcluded := prev.LSPExcluded("", d.Path, base)
		excluded := next.LSPExcluded("", d.Path, base)
		switch {
		case !wasExcluded && excluded:
			a.NotifyLSPClose(d.Path, d.Language)
		case wasExcluded && !excluded:
			server, _, ok := a.lspResolve(d.Path, d.Language)
			if !ok {
				continue
			}
			lines := a.lspLines(d.Path)
			if a.lspDocs.target(d.Path, server).doc != nil {
				a.NotifyLSPChange(d.Path, d.Language, lines)
			} else {
				a.NotifyLSPOpen(d.Path, d.Language, lines)
			}
		}
	}
}

func (a *App) syncLSPDocuments(path, lang string, lines []string, method string) <-chan struct{} {
	providers := a.lspProviders(path, lang)
	if len(providers) == 0 && method == "didOpen" && !a.lspGlobalExcluded(path) {
		a.suggestLanguageTools(path, lang)
	}
	text := sync.OnceValue(func() string { return strings.Join(lines, "\n") })
	var primary <-chan struct{}
	for i, p := range providers {
		if a.lspDocs.isRestarting(p.Server) {
			continue // The replacement gets the latest text in didOpen.
		}
		key := lspDocumentKey{path, p.Server}
		d := a.lspDocs.target(path, p.Server)
		if d.doc == nil {
			if !a.lspBinaryAvailable(p.Server, a.LspManager.ServerConfig(p.Server).Command) {
				continue
			}
			d = a.lspDocs.open(a, key, p.LanguageID, text())
		} else if method == "didChange" {
			d.sent = a.lspDocs.change(a, key, d.doc, text())
		}
		if method == "didSave" {
			a.lspDocs.save(a, key, d.doc, text())
		}
		if i == 0 {
			primary = d.sent
		}
	}
	return primary
}
