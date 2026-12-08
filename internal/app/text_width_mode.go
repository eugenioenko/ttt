package app

import (
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/textwidth"
	"github.com/gdamore/tcell/v3"
)

const textWidthProbeTimeout = 2 * time.Second

type textWidthModeDetected struct {
	mode textwidth.Mode
}

// DetectTextWidthMode must run before the first frame is drawn.
func DetectTextWidthMode(screen *term.TcellScreen) {
	detected := screen.DetectTextWidthMode(textWidthProbeTimeout)
	go func() {
		_ = screen.PostEvent(tcell.NewEventInterrupt(&textWidthModeDetected{mode: <-detected}))
	}()
}
