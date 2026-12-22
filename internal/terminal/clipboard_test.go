package terminal

import (
	"testing"

	xterm "github.com/eugenioenko/xterm-go"
)

func newClipboardTerminal() *Terminal {
	t := &Terminal{cols: 40, rows: 5}
	t.term = xterm.New(xterm.WithCols(40), xterm.WithRows(5))
	t.watchClipboard()
	return t
}

func TestOSC52CopyIsTakenOnce(t *testing.T) {
	for _, seq := range []string{
		"\x1b]52;c;aGVsbG8=\x07",
		"\x1b]52;;aGVsbG8=\x1b\\",
		"\x1b]52;s0;aGVsbG8=\x07",
	} {
		term := newClipboardTerminal()
		term.term.WriteString(seq)
		got, ok := term.TakeClipboard()
		if !ok || got != "hello" {
			t.Fatalf("%q: took %q, %v; want hello", seq, got, ok)
		}
		if _, ok := term.TakeClipboard(); ok {
			t.Fatalf("%q: copy taken twice", seq)
		}
	}
}

func TestOSC52KeepsLatestCopy(t *testing.T) {
	term := newClipboardTerminal()
	term.term.WriteString("\x1b]52;c;Zmlyc3Q=\x07\x1b]52;c;c2Vjb25k\x07")
	if got, _ := term.TakeClipboard(); got != "second" {
		t.Fatalf("took %q, want second", got)
	}
}

func TestOSC52IgnoresQueriesPrimaryAndInvalidData(t *testing.T) {
	for _, seq := range []string{
		"\x1b]52;c;?\x07",
		"\x1b]52;p;aGVsbG8=\x07",
		"\x1b]52;c;not base64!\x07",
		"\x1b]52;c;\x07",
	} {
		term := newClipboardTerminal()
		term.term.WriteString(seq)
		if got, ok := term.TakeClipboard(); ok {
			t.Fatalf("%q: took %q, want nothing", seq, got)
		}
	}
}
