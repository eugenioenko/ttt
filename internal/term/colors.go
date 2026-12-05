package term

import (
	"strings"

	"github.com/gdamore/tcell/v3"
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
// colors to the 256-color palette.
func ColorOptions(getenv func(string) string) []tcell.TerminfoScreenOption {
	if getenv("COLORTERM") != "" || getenv("NO_COLOR") != "" || getenv("TCELL_TRUECOLOR") == "disable" {
		return nil
	}
	if !truecolorTerms[strings.ToLower(getenv("TERM"))] {
		return nil
	}
	return []tcell.TerminfoScreenOption{tcell.OptColors(1 << 24)}
}
