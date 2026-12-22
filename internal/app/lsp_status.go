package app

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
	"github.com/eugenioenko/ttt/v2/internal/view"
)

func lspStatusMessage(err error) string {
	msg := err.Error()
	if textwidth.String(msg) > 60 {
		msg = textwidth.Truncate(msg, 60, "") + "…"
	}
	return i18n.Format("lsp.lsp", i18n.Args{"msg": msg})
}

// SyncLanguageSegment refreshes the language status bar segment. It is separate
// from syncStatus so a language server changing state asynchronously can update
// the indicator without the full status sync, which the event loop runs only on
// user input.
func (a *App) SyncLanguageSegment() {
	if a.EditorGroup.ActiveBuffer() == nil {
		a.Status.SetSegment(view.StatusSegment{ID: "language", Side: "right", Priority: 500, Text: ""})
		a.Status.SetSegment(view.StatusSegment{ID: "lsp", Side: "right", Priority: 501, Text: ""})
		return
	}

	lang := i18n.Text("lsp.plainText")
	if h := a.EditorGroup.Editor.Highlighter; h != nil {
		lang = h.Language()
	}
	a.Status.SetSegment(view.StatusSegment{
		ID: "language", Side: "right", Priority: 500,
		Text:    lang,
		OnClick: a.ShowLanguagePicker,
	})
	icon, iconStyle := a.lspStatusIcon(a.EditorGroup.ActiveFilePath(), a.EditorGroup.ActiveLanguage())
	a.Status.SetSegment(view.StatusSegment{
		ID: "lsp", Side: "right", Priority: 501, Attached: true,
		Text:    icon,
		Style:   iconStyle,
		OnClick: a.ShowLSPServerLog,
	})
}

// lspStatusIcon reports the language server indicator for the status bar.
func (a *App) lspStatusIcon(filePath, lang string) (string, term.Style) {
	var indicators string
	var style term.Style
	for _, p := range a.lspProviders(filePath, lang) {
		icon, s, _ := a.lspSegmentDisplay(filePath, p.Server)
		indicators += icon
		if s == term.StyleDanger {
			style = s
		}
	}
	return indicators, style
}

func (a *App) lspSegmentDisplay(path, server string) (string, term.Style, string) {
	state, binaryOK := a.lspServerState(server)
	// Resolve the client (and its work directory walk) only for a ready
	// server: every predicate below requires that state anyway.
	var client *lsp.Client
	if state == lsp.ServerReady {
		client = a.LspManager.ReadyClient(server, a.lspWorkDirForServer(path, server))
	}
	var loading string
	switch {
	case state == lsp.ServerStarting:
		loading = i18n.Format("lsp.startingServer", i18n.Args{"server": server})
	case state == lsp.ServerReady && client.ProjectInitializationPending():
		loading = i18n.Format("lsp.loadingProjects", i18n.Args{"server": server})
	case state == lsp.ServerReady && client.ProjectInitializationUnconfirmed():
		loading = i18n.Format("lsp.projectsUnconfirmed", i18n.Args{"server": server})
	case state == lsp.ServerReady && !client.Warmed():
		loading = i18n.Format("lsp.semanticNotWarmed", i18n.Args{"server": server})
	}
	if loading != "" {
		// The segment icon stays single-width; the detailed text is for
		// the server log label (third return value).
		return "◌", 0, loading
	}
	icon, style := lspIcon(state, binaryOK)
	return icon, style, fmt.Sprintf("%s: %s", server, lspStateLabel(state, binaryOK))
}

func (a *App) lspServerState(serverKey string) (state lsp.ServerState, binaryOK bool) {
	// The status bar syncs on every keystroke, so only stat the binary when its
	// presence is what the icon actually turns on.
	state = a.LspManager.State(serverKey)
	binaryOK = true
	if state == lsp.ServerStopped {
		if cfg := a.LspManager.ServerConfig(serverKey); len(cfg.Command) > 0 {
			_, err := exec.LookPath(cfg.Command[0])
			binaryOK = err == nil
		}
	}
	return state, binaryOK
}

func (a *App) ShowLSPServerLog() {
	path, lang := a.editorPathLang()
	providers := a.lspProviders(path, lang)
	if path == "" || len(providers) == 0 {
		a.StatusNotify(i18n.Text("status.noLanguageServerForThisFile"))
		return
	}
	var states []string
	for _, p := range providers {
		_, _, label := a.lspSegmentDisplay(path, p.Server)
		states = append(states, label)
	}
	a.ShowOutputPanel()
	a.StatusNotify(strings.Join(states, ", "))
}

func lspStateLabel(state lsp.ServerState, binaryOK bool) string {
	switch state {
	case lsp.ServerReady:
		return i18n.Text("lsp.running")
	case lsp.ServerStarting:
		return i18n.Text("lsp.starting")
	case lsp.ServerFailed:
		return i18n.Text("lsp.failed")
	}
	if !binaryOK {
		return i18n.Text("lsp.notInstalled")
	}
	return i18n.Text("lsp.notStarted")
}

// lspIcon maps a server state to its indicator. Every icon is single-width
// under both normal and East Asian width rules, so the segment does not shift
// as the state changes — ⊕, ● and ○ are ambiguous width and would.
func lspIcon(state lsp.ServerState, binaryOK bool) (string, term.Style) {
	switch state {
	case lsp.ServerReady:
		return "◉", 0
	case lsp.ServerStarting:
		return "◌", 0
	case lsp.ServerFailed:
		return "⚠", term.StyleDanger
	}

	// Not started — servers launch lazily on the first request. A missing
	// binary is the one failure knowable before then, and ttt never even tries.
	if !binaryOK {
		return "⚠", term.StyleDanger
	}
	return "◌", 0
}

// LSPStateChanged tells the event loop a language server changed state.
type LSPStateChanged struct{}
