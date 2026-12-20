package main

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

const fastNavServerMode = "--fastnav"

func configureCSharpSymbolServers(settings *config.LSPSettings, executable string) {
	if settings.Servers == nil {
		settings.Servers = make(map[string]config.LSPServerConfig)
	}
	settings.Servers["fastnav"] = config.LSPServerConfig{
		Command:             []string{executable, fastNavServerMode, config.UserConfigDir()},
		Languages:           map[string]string{".cs": "csharp"},
		Order:               1,
		HideStatusIndicator: true,
	}
	if _, configured := settings.Servers["roslyn"]; configured {
		return
	}
	roslyn, err := exec.LookPath("roslyn-language-server")
	if err != nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		roslyn = filepath.Join(home, ".dotnet", "tools", "roslyn-language-server")
		if _, err := exec.LookPath(roslyn); err != nil {
			return
		}
	}
	settings.Servers["roslyn"] = config.LSPServerConfig{
		Command:   []string{roslyn, "--stdio"},
		Languages: map[string]string{".cs": "csharp"},
	}
}
