package app

import (
	"slices"
	"strings"
	"sync"
)

// EnsureLSPOpen covers tabs opened from CLI args before callbacks were wired.
func (a *App) EnsureLSPOpen(path string) {
	if path == "" || !a.EditorGroup.IsEditorActive() || a.EditorGroup.IsActiveVirtual() {
		return
	}
	a.NotifyLSPOpen(path, a.EditorGroup.ActiveLanguage(), a.EditorGroup.Editor.Buf.Lines)
}

func (a *App) syncLSPReload(path, lang string, previous, lines []string) {
	server, _, ok := a.lspResolve(path, lang)
	if !ok || a.lspDocs.target(path, server).doc == nil {
		return
	}
	if !slices.Equal(previous, lines) {
		a.NotifyLSPChange(path, lang, lines)
		if a.codeLenses.enabled() {
			a.codeLenses.schedule(path, lang, "", true)
		}
	}
	// Even an identical reload invalidates text spans, including when
	// opening an inline diff without switching tabs.
	if a.semanticTokens.enabled() {
		a.semanticTokens.schedule(path, lang, "", true)
	}
}

func (a *App) NotifyLSPOpen(path, lang string, lines []string) {
	a.syncLSPDocuments(path, lang, lines, "didOpen")
	if a.codeLenses.enabled() {
		a.codeLenses.schedule(path, lang, "", true)
	}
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

func (a *App) closeLSPDocument(path, lang string) {
	a.inlayHints.Clear(path)
	a.codeLenses.Clear(path)
	a.semanticTokens.Clear(path)
	a.NotifyLSPClose(path, lang)
}

func (a *App) syncLSPDocuments(path, lang string, lines []string, method string) <-chan struct{} {
	providers := a.lspProviders(path, lang)
	if len(providers) == 0 && method == "didOpen" {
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
			if method == "didOpen" {
				a.applyPendingDiagnosticsOnOpen(d)
			}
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
