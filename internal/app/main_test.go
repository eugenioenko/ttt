package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/gittest"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && strings.HasPrefix(os.Args[1], "fake-completion:") {
		runFakeCompletionServer(strings.TrimPrefix(os.Args[1], "fake-completion:"))
		os.Exit(0)
	}
	if os.Getenv(fakeSyncFailureEnv) != "" {
		runFakeSyncFailureServer()
		os.Exit(0)
	}
	if mode := os.Getenv(fakePullServerEnv); mode != "" {
		if err := runFakePullServer(mode == "interfile"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if mode := os.Getenv(fakeDAPConfigureEnv); mode != "" {
		simulateConfiguringAdapter(mode)
		os.Exit(0)
	}

	// Tests that clear config.OverrideConfigDir fall back to the user home.
	home, err := os.MkdirTemp("", "ttt-app-home-*")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(home) }()
	for key, value := range map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
	} {
		if err := os.Setenv(key, value); err != nil {
			panic(err)
		}
	}

	gittest.DisableAutoMaintenance()
	initText()
	m.Run()
}
