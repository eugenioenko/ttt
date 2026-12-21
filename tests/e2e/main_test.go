package e2e

import (
	"os"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/gittest"
)

func TestMain(m *testing.M) {
	gittest.DisableAutoMaintenance()
	os.Exit(m.Run())
}
