package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/widgets"
)

func freezeSpinner(t *testing.T) {
	t.Helper()
	prev := widgets.AnimationsEnabled()
	widgets.SetAnimationsEnabled(false)
	t.Cleanup(func() { widgets.SetAnimationsEnabled(prev) })
}
