package app

import (
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func (a *App) suggestLanguageTools(path, lang string) {
	if path == "" || !a.Settings.LSP.IsEnabled() || !a.Settings.LSP.ShouldNotifyAvailability() {
		return
	}
	tools, err := langtools.Tools()
	if err != nil {
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	if a.lspIgnoredByServer(path, ext, lang) {
		return
	}
	for _, tool := range tools {
		if tool.Kind != langtools.KindLSP || !tool.Serves(ext, lang, "") {
			continue
		}
		key := "available:" + tool.Key
		if a.LspNotified[key] {
			return
		}
		if a.showLSPToast(i18n.Format("lsp.availableHint", i18n.Args{"lang": tool.Label}), tool.Key, false) {
			a.LspNotified[key] = true
		}
		return
	}
}

func (a *App) lspBinaryAvailable(server string, command []string) bool {
	if len(command) > 0 {
		if _, err := exec.LookPath(command[0]); err != nil {
			a.notifyMissingLSP(server, command[0])
			return false
		}
	}
	delete(a.LspNotified, "missing:"+server)
	return true
}

func (a *App) notifyMissingLSP(server, command string) {
	key := "missing:" + server
	if !a.Settings.LSP.ShouldNotifyMissingServer() || a.LspNotified[key] {
		return
	}
	if a.showLSPToast(i18n.Format("lsp.installServerHint", i18n.Args{"server": server, "command": command}), server, true) {
		a.LspNotified[key] = true
	}
}

func (a *App) showLSPToast(message, server string, missing bool) bool {
	toast := widgets.NewToastWidget(60, 5)
	toast.Interactive = true
	dismiss := func() {
		if a.Root.Toast == toast {
			a.closeToast("")
		}
	}
	toast.OnClose = dismiss
	body := widgets.NewParagraphWidget(message)
	if missing {
		body.Style = term.StyleWarning
	}
	optOut := widgets.NewButtonWidget(widgets.ButtonConfig{
		Label: i18n.Text("lsp.donTShowAgain"), Variant: widgets.ButtonFilled, OnClick: func() {
			setting := &a.Settings.LSP.NotifyAvailability
			if missing {
				setting = &a.Settings.LSP.NotifyMissingServer
			}
			previous := *setting
			value := false
			*setting = &value
			if a.persistSettings() {
				dismiss()
			} else {
				*setting = previous
			}
		},
	})
	buttons := []widgets.Widget{optOut}
	buttons = append(buttons, widgets.NewButtonWidget(widgets.ButtonConfig{
		Label: i18n.Text("command.languageTools"), Variant: widgets.ButtonFilled, OnClick: func() { dismiss(); a.openLSPLanguageTools(server) },
	}))
	actions := &widgets.WrapStackWidget{Children: buttons, Gap: 1, Align: "right"}
	content := widgets.NewVStackWidget(body, actions)
	content.Gap = 1
	body.Box.PaddingLeft, body.Box.PaddingRight = 1, 1
	toast.Content = content
	return a.openToast(toast, 15*time.Second, "", nil)
}

func (a *App) openLSPLanguageTools(server string) {
	a.showLanguageTools(func(v *languageToolsView) {
		for i, tool := range v.tools {
			if tool.Kind == langtools.KindLSP && tool.Key == server {
				v.table.SetSelectedIndex(i)
				return
			}
		}
	})
}
