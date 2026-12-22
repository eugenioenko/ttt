package main

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

const fastNavServerMode = "--fastnav"

// syntheticCSharpServers returns the bundled C# symbol servers to merge
// into the manager's effective configuration. Candidates are computed
// independently of persisted settings; a user-configured server under the
// same key always wins in the merge and is never replaced, while the
// candidate stays available if the persisted entry is later removed.
func syntheticCSharpServers(persisted map[string]config.LSPServerConfig, executable string) map[string]config.LSPServerConfig {
	synthetic := make(map[string]config.LSPServerConfig, 2)
	if _, configured := persisted["fastnav"]; !configured {
		synthetic["fastnav"] = config.LSPServerConfig{
			Command:             []string{executable, fastNavServerMode, config.UserConfigDir()},
			Languages:           map[string]string{".cs": "csharp"},
			Order:               1,
			HideStatusIndicator: true,
		}
	}
	roslyn, err := exec.LookPath("roslyn-language-server")
	if err != nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return synthetic
		}
		roslyn = filepath.Join(home, ".dotnet", "tools", "roslyn-language-server")
		if _, err := exec.LookPath(roslyn); err != nil {
			return synthetic
		}
	}
	synthetic["roslyn"] = config.LSPServerConfig{
		Command:   []string{roslyn, "--stdio"},
		Languages: map[string]string{".cs": "csharp"},
	}
	return synthetic
}
