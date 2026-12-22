package ui

import (
	"os"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/gittest"
)

func TestMain(m *testing.M) {
	if os.Getenv(mouseForwardHelperEnv) == "1" {
		runMouseForwardPTYHelper()
		return
	}
	gittest.DisableAutoMaintenance()
	InitText()
	os.Exit(m.Run())
}
