package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
)

func TestCommitPluginContributionRemoval(t *testing.T) {
	prev := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = prev })
	const name = "spanish"
	dir := filepath.Join(config.UserConfigDir(), "languages", "plugins", name)
	requireNoError(t, replacePluginContributionFiles("languages", name, map[string][]byte{"es.json": []byte("catalog")}))
	saveErr := errors.New("settings not saved")
	err := commitPluginContributionFiles("languages", name, nil, func() error {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("contributions still visible during save: %v", err)
		}
		return saveErr
	})
	data, readErr := os.ReadFile(filepath.Join(dir, "es.json"))
	if !errors.Is(err, saveErr) || readErr != nil || string(data) != "catalog" {
		t.Fatalf("rollback: save=%v read=%v catalog=%q", err, readErr, data)
	}

	saves := 0
	save := func() error {
		saves++
		return nil
	}
	requireNoError(t, os.WriteFile(filepath.Join(config.UserConfigDir(), "blocked"), nil, 0644))
	if err := commitPluginContributionFiles("blocked", name, nil, save); err == nil || saves != 0 {
		t.Fatalf("staging failure: err=%v saves=%d", err, saves)
	}
	requireNoError(t, commitPluginContributionFiles("languages", name, nil, save))
	requireNoError(t, commitPluginContributionFiles("languages", name, nil, save))
	if _, err := os.Stat(dir); !os.IsNotExist(err) || saves != 2 {
		t.Fatalf("removing present then missing contributions: stat=%v saves=%d", err, saves)
	}
}
