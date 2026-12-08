package term

import (
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestColorOptions(t *testing.T) {
	truecolor := tcell.OptColors(1 << 24)
	palette := tcell.OptColors(256)
	tests := []struct {
		name  string
		depth ColorDepth
		env   map[string]string
		want  tcell.TerminfoScreenOption
	}{
		{"ghostty over ssh", ColorDepthAuto, map[string]string{"TERM": "xterm-ghostty"}, truecolor},
		{"kitty over ssh", ColorDepthAuto, map[string]string{"TERM": "xterm-kitty"}, truecolor},
		{"colorterm already set", ColorDepthAuto, map[string]string{"TERM": "xterm-ghostty", "COLORTERM": "truecolor"}, nil},
		{"no color", ColorDepthAuto, map[string]string{"TERM": "xterm-ghostty", "NO_COLOR": "1"}, nil},
		{"truecolor disabled", ColorDepthAuto, map[string]string{"TERM": "xterm-ghostty", "TCELL_TRUECOLOR": "disable"}, nil},
		{"unknown terminal", ColorDepthAuto, map[string]string{"TERM": "xterm-256color"}, nil},
		{"tmux", ColorDepthAuto, map[string]string{"TERM": "tmux-256color"}, nil},
		{"forced truecolor on generic terminal", ColorDepthTruecolor, map[string]string{"TERM": "xterm-256color"}, truecolor},
		{"forced truecolor over tcell disable", ColorDepthTruecolor, map[string]string{"TERM": "xterm-256color", "TCELL_TRUECOLOR": "disable"}, truecolor},
		{"forced 256 despite colorterm", ColorDepth256, map[string]string{"TERM": "xterm-ghostty", "COLORTERM": "truecolor"}, palette},
		{"no color beats forced truecolor", ColorDepthTruecolor, map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}, nil},
		{"no color beats forced 256", ColorDepth256, map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ColorOptions(tt.depth, func(k string) string { return tt.env[k] })
			if tt.want == nil {
				if len(got) != 0 {
					t.Fatalf("ColorOptions() = %v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0] != tt.want {
				t.Fatalf("ColorOptions() = %v, want [%v]", got, tt.want)
			}
		})
	}
}
