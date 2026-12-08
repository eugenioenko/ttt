package term

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func readAll(t *testing.T, reader *OSCReader) []byte {
	t.Helper()
	var got []byte
	buf := make([]byte, 64)
	for {
		n, err := reader.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			return got
		}
	}
}

func TestOSCReaderCapturesCursorReportAndPassesOtherInput(t *testing.T) {
	tty := &oscTestTty{mockTty: &mockTty{}, reads: [][]byte{
		[]byte("a\x1b[A\x1b[1;2R\x1b[2;"), []byte("3Rb\x1b[200~p\x1b[201~"),
	}}
	reader := NewOSCReader(tty)
	reply := reader.QueryCursor("probe", 2, time.Second)
	if got := tty.buf.String(); got != "probe\x1b[6n" {
		t.Fatalf("query = %q", got)
	}
	want := "a\x1b[A\x1b[1;2Rb\x1b[200~p\x1b[201~"
	if got := readAll(t, reader); !bytes.Equal(got, []byte(want)) {
		t.Fatalf("passthrough = %q, want %q", got, want)
	}
	if r := <-reply; r.Err != nil || r.Row != 2 || r.Col != 3 {
		t.Fatalf("reply = %+v, want row 2 col 3", r)
	}
}

func TestOSCReaderPassesCursorSequencesThroughWithoutQuery(t *testing.T) {
	in := "\x1b[2;3R\x1b[B"
	tty := &oscTestTty{mockTty: &mockTty{}, reads: [][]byte{[]byte(in)}}
	reader := NewOSCReader(tty)
	if got := readAll(t, reader); string(got) != in {
		t.Fatalf("passthrough = %q, want %q", got, in)
	}
}

func TestOSCReaderCursorReportTimeoutReleasesHeldInput(t *testing.T) {
	tty := &oscTestTty{mockTty: &mockTty{}, reads: [][]byte{[]byte("\x1b[2"), []byte("x")}, delays: []time.Duration{0, 400 * time.Millisecond}}
	reader := NewOSCReader(tty)
	reply := reader.QueryCursor("", 2, 50*time.Millisecond)
	if r := <-reply; r.Err == nil {
		t.Fatalf("reply = %+v, want timeout", r)
	}
	if got := string(readAll(t, reader)); !strings.HasPrefix(got, "\x1b[2") || !strings.HasSuffix(got, "x") {
		t.Fatalf("passthrough = %q, want held bytes then x", got)
	}
}
