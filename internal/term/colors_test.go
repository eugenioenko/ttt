package term

import "testing"

func TestColorOptions(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"ghostty over ssh", map[string]string{"TERM": "xterm-ghostty"}, true},
		{"kitty over ssh", map[string]string{"TERM": "xterm-kitty"}, true},
		{"colorterm already set", map[string]string{"TERM": "xterm-ghostty", "COLORTERM": "truecolor"}, false},
		{"no color", map[string]string{"TERM": "xterm-ghostty", "NO_COLOR": "1"}, false},
		{"truecolor disabled", map[string]string{"TERM": "xterm-ghostty", "TCELL_TRUECOLOR": "disable"}, false},
		{"unknown terminal", map[string]string{"TERM": "xterm-256color"}, false},
		{"tmux", map[string]string{"TERM": "tmux-256color"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := len(ColorOptions(func(k string) string { return tt.env[k] })) > 0
			if got != tt.want {
				t.Fatalf("ColorOptions() forced truecolor = %v, want %v", got, tt.want)
			}
		})
	}
}
