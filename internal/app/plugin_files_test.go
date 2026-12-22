package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
)

func TestContributionRemovalValidatesBeforeSaving(t *testing.T) {
	previous := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = previous })
	requireNoError(t, os.WriteFile(filepath.Join(config.UserConfigDir(), "languages"), []byte("not a directory"), 0644))
	saved := false
	err := commitPluginContributionFiles("languages", "spanish", nil, func() error { saved = true; return nil })
	if err == nil || saved {
		t.Fatalf("invalid cache path committed removal: saved=%v, err=%v", saved, err)
	}
}
