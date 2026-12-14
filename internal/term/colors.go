package term

import (
	"strings"

	"github.com/gdamore/tcell/v3"
)

type ColorDepth int

const (
	ColorDepthAuto ColorDepth = iota
	ColorDepthTruecolor
	ColorDepth256
)

var truecolorTerms = map[string]bool{
	"xterm-ghostty": true,
	"ghostty":       true,
	"xterm-kitty":   true,
	"kitty":         true,
	"wezterm":       true,
	"alacritty":     true,
	"foot":          true,
	"foot-extra":    true,
	"contour":       true,
	"rio":           true,
}

// ColorOptions forces 24-bit color for terminals known to support it. SSH
// does not forward COLORTERM by default, and without it tcell quantizes theme
// colors to the 256-color palette. A forced depth skips tcell's own NO_COLOR
// check, so NO_COLOR is honored here first.
func ColorOptions(depth ColorDepth, getenv func(string) string) []tcell.TerminfoScreenOption {
	if getenv("NO_COLOR") != "" {
		return nil
	}
	switch depth {
	case ColorDepthTruecolor:
		return []tcell.TerminfoScreenOption{tcell.OptColors(1 << 24)}
	case ColorDepth256:
		return []tcell.TerminfoScreenOption{tcell.OptColors(256)}
	}
	if getenv("COLORTERM") != "" || getenv("TCELL_TRUECOLOR") == "disable" {
		return nil
	}
	if !truecolorTerms[strings.ToLower(getenv("TERM"))] {
		return nil
	}
	return []tcell.TerminfoScreenOption{tcell.OptColors(1 << 24)}
}
