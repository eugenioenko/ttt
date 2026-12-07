package ui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/term"
	"github.com/eugenioenko/ttt/internal/terminal"
	"github.com/eugenioenko/xterm-go"
	"github.com/gdamore/tcell/v3"
	stdterm "golang.org/x/term"
)

const (
	mouseForwardHelperEnv   = "TTT_TEST_MOUSE_FORWARD_HELPER"
	mouseForwardReadyMarker = "TTT_MOUSE_HELPER_READY"
)

func runMouseForwardPTYHelper() {
	fd := int(os.Stdin.Fd())
	oldState, err := stdterm.MakeRaw(fd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "MakeRaw: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = stdterm.Restore(fd, oldState) }()

	if _, err := os.Stdout.WriteString("\x1b[?1006h\x1b[?1000h" + mouseForwardReadyMarker); err != nil {
		os.Exit(1)
	}

	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			if _, werr := os.Stdout.Write(buf[:n]); werr != nil {
				os.Exit(1)
			}
		}
		if err != nil {
			if err == io.EOF {
				return
			}
			os.Exit(1)
		}
	}
}

func newUpdateChan(term *terminal.Terminal) chan struct{} {
	updated := make(chan struct{}, 100)
	term.OnUpdate = func() {
		term.AckUpdate()
		select {
		case updated <- struct{}{}:
		default:
		}
	}
	return updated
}

func waitFor(t *testing.T, updated chan struct{}, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-updated:
			if cond() {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for condition")
		}
	}
}

func waitForSmoke(t *testing.T, dev *terminal.Terminal, updated chan struct{}, expected string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-updated:
			if cond() {
				return
			}
		case <-ticker.C:
			if cond() {
				return
			}
		case <-deadline:
			dm := dev.DecPrivateModes()
			t.Fatalf("timed out waiting for %s; modes={tracking=%s encoding=%s appCursor=%t bracketedPaste=%t} exited=%t rawTail=%s",
				expected,
				dm.MouseTrackingMode,
				dm.MouseEncoding,
				dm.ApplicationCursorKeys,
				dm.BracketedPasteMode,
				dev.Exited(),
				strconv.Quote(string(dev.RawTail())),
			)
		}
	}
}

type fakeTerminal struct {
	modes     xterm.DecPrivateModes
	cols      int
	rows      int
	altBuffer bool
	xt        *xterm.Terminal
	writes    []string
}

func newFakeTerminal(cols, rows, scrollbackLines int) *fakeTerminal {
	xt := xterm.New(
		xterm.WithCols(cols),
		xterm.WithRows(rows),
		xterm.WithScrollback(1000),
	)
	for i := 0; i < scrollbackLines; i++ {
		xt.WriteString(fmt.Sprintf("line %d\n", i))
	}
	return &fakeTerminal{
		cols: cols,
		rows: rows,
		xt:   xt,
	}
}

func (f *fakeTerminal) WriteString(s string) {
	f.writes = append(f.writes, s)
}

func (f *fakeTerminal) DecPrivateModes() xterm.DecPrivateModes {
	return f.modes
}

func (f *fakeTerminal) Size() (cols, rows int) {
	return f.cols, f.rows
}

func (f *fakeTerminal) ScrollbackLen() int {
	return f.xt.Buffer().YBase
}

func (f *fakeTerminal) IsAltBufferActive() bool {
	return f.altBuffer
}

func (f *fakeTerminal) Snapshot(fn func(term *xterm.Terminal)) {
	fn(f.xt)
}

func (f *fakeTerminal) written() string {
	return strings.Join(f.writes, "")
}

func newWidgetWithFake(cols, rows, scrollbackLines int, modes xterm.DecPrivateModes) (*TerminalWidget, *fakeTerminal) {
	ft := newFakeTerminal(cols, rows, scrollbackLines)
	ft.modes = modes
	tw := NewTerminalWidget(nil, &TerminalColorPalette{})
	tw.backend = ft
	tw.SetRect(Rect{X: 0, Y: 0, W: cols, H: rows})
	return tw, ft
}

func TestTerminalWidget_ForwardsSGRMouseClickAndRelease(t *testing.T) {
	buttons := []struct {
		name string
		btn  tcell.ButtonMask
		code int
	}{
		{"left", tcell.Button1, 0},
		{"middle", tcell.Button2, 1},
		{"right", tcell.Button3, 2},
	}

	for _, tc := range buttons {
		t.Run(tc.name, func(t *testing.T) {
			tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
				MouseTrackingMode: "VT200",
				MouseEncoding:     "SGR",
			})

			press := tcell.NewEventMouse(5, 3, tc.btn, tcell.ModNone)
			if got := tw.HandleEvent(press); got != EventCaptured {
				t.Fatalf("HandleEvent(press) = %v, want EventCaptured", got)
			}
			if tw.hasSelection {
				t.Error("expected no local selection to start while mouse reporting is enabled")
			}
			if tw.mouseButtonHeld != tc.code {
				t.Errorf("mouseButtonHeld = %d, want %d", tw.mouseButtonHeld, tc.code)
			}
			if !tw.OwnsPointerCapture() {
				t.Error("expected OwnsPointerCapture() to be true while button is held")
			}

			release := tcell.NewEventMouse(5, 3, tcell.ButtonNone, tcell.ModNone)
			if got := tw.HandleEvent(release); got != EventConsumed {
				t.Fatalf("HandleEvent(release) = %v, want EventConsumed", got)
			}
			if tw.mouseButtonHeld != -1 {
				t.Errorf("mouseButtonHeld = %d after release, want -1", tw.mouseButtonHeld)
			}
			if tw.OwnsPointerCapture() {
				t.Error("expected OwnsPointerCapture() to be false after release")
			}

			want := fmt.Sprintf("\x1b[<%d;6;4M\x1b[<%d;6;4m", tc.code, tc.code)
			if got := ft.written(); got != want {
				t.Errorf("writes = %q, want %q", got, want)
			}
		})
	}
}

func TestTerminalWidget_ForwardsSGRDragAndMotion(t *testing.T) {
	tests := []struct {
		name      string
		mode      string
		wantWrite string
	}{
		{"VT200 ignores held move", "VT200", "\x1b[<0;6;4M\x1b[<0;8;5m"},
		{"DRAG forwards held move", "DRAG", "\x1b[<0;6;4M\x1b[<32;8;5M\x1b[<0;8;5m"},
		{"ANY forwards held move", "ANY", "\x1b[<0;6;4M\x1b[<32;8;5M\x1b[<0;8;5m"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
				MouseTrackingMode: tc.mode,
				MouseEncoding:     "SGR",
			})

			if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModNone)); got != EventCaptured {
				t.Fatalf("press = %v, want EventCaptured", got)
			}
			if got := tw.HandleEvent(tcell.NewEventMouse(7, 4, tcell.Button1, tcell.ModNone)); got != EventCaptured {
				t.Fatalf("drag = %v, want EventCaptured", got)
			}
			if got := tw.HandleEvent(tcell.NewEventMouse(7, 4, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
				t.Fatalf("release = %v, want EventConsumed", got)
			}

			if got := ft.written(); got != tc.wantWrite {
				t.Errorf("writes = %q, want %q", got, tc.wantWrite)
			}
		})
	}

	t.Run("ANY forwards unpressed motion", func(t *testing.T) {
		tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
			MouseTrackingMode: "ANY",
			MouseEncoding:     "SGR",
		})
		if got := tw.HandleEvent(tcell.NewEventMouse(4, 2, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
			t.Fatalf("move = %v, want EventConsumed", got)
		}
		if got, want := ft.written(), "\x1b[<35;5;3M"; got != want {
			t.Errorf("writes = %q, want %q", got, want)
		}
	})

	t.Run("DRAG ignores unpressed motion", func(t *testing.T) {
		tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
			MouseTrackingMode: "DRAG",
			MouseEncoding:     "SGR",
		})
		if got := tw.HandleEvent(tcell.NewEventMouse(4, 2, tcell.ButtonNone, tcell.ModNone)); got != EventIgnored {
			t.Fatalf("move = %v, want EventIgnored", got)
		}
		if got := ft.written(); got != "" {
			t.Errorf("writes = %q, want empty", got)
		}
	})
}

func TestTerminalWidget_ForwardsSGRWheel(t *testing.T) {
	wheels := []struct {
		name string
		btn  tcell.ButtonMask
		code int
	}{
		{"up", tcell.WheelUp, 64},
		{"down", tcell.WheelDown, 65},
		{"left", tcell.WheelLeft, 66},
		{"right", tcell.WheelRight, 67},
	}

	for _, tc := range wheels {
		t.Run(tc.name, func(t *testing.T) {
			tw, ft := newWidgetWithFake(80, 24, 30, xterm.DecPrivateModes{
				MouseTrackingMode: "VT200",
				MouseEncoding:     "SGR",
			})

			wheel := tcell.NewEventMouse(10, 10, tc.btn, tcell.ModNone)
			if got := tw.HandleEvent(wheel); got != EventConsumed {
				t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", got)
			}
			if tw.scrollOffset != 0 {
				t.Errorf("scrollOffset = %d, want 0", tw.scrollOffset)
			}

			want := fmt.Sprintf("\x1b[<%d;11;11M", tc.code)
			if got := ft.written(); got != want {
				t.Errorf("writes = %q, want %q", got, want)
			}
		})
	}
}

func TestTerminalWidget_ForwardsSGRModifiers(t *testing.T) {
	tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
		MouseTrackingMode: "VT200",
		MouseEncoding:     "SGR",
	})

	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.Button1, tcell.ModShift|tcell.ModAlt))
	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.ButtonNone, tcell.ModShift))
	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.WheelUp, tcell.ModCtrl|tcell.ModAlt))

	want := "\x1b[<12;3;2M\x1b[<4;3;2m\x1b[<88;3;2M"
	if got := ft.written(); got != want {
		t.Errorf("writes = %q, want %q", got, want)
	}
}

func TestTerminalWidget_ClampsForwardedMouseCoords(t *testing.T) {
	tw, ft := newWidgetWithFake(20, 10, 0, xterm.DecPrivateModes{
		MouseTrackingMode: "VT200",
		MouseEncoding:     "SGR",
	})
	tw.SetRect(Rect{X: 10, Y: 5, W: 20, H: 10})

	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.Button1, tcell.ModNone))
	tw.HandleEvent(tcell.NewEventMouse(50, 30, tcell.ButtonNone, tcell.ModNone))
	tw.HandleEvent(tcell.NewEventMouse(15, 8, tcell.WheelDown, tcell.ModNone))

	want := "\x1b[<0;1;1M\x1b[<0;20;10m\x1b[<65;6;4M"
	if got := ft.written(); got != want {
		t.Errorf("writes = %q, want %q", got, want)
	}
}

func TestTerminalWidget_CtrlClickStaysLocalEvenWithMouseReporting(t *testing.T) {
	tw, ft := newWidgetWithFake(80, 24, 0, xterm.DecPrivateModes{
		MouseTrackingMode: "VT200",
		MouseEncoding:     "SGR",
	})

	press := tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModCtrl)
	if got := tw.HandleEvent(press); got != EventCaptured {
		t.Fatalf("HandleEvent(ctrl+press) = %v, want EventCaptured", got)
	}
	if !tw.hasSelection {
		t.Error("expected ctrl+click with no link to start local selection even though mouse reporting is enabled")
	}
	if tw.mouseButtonHeld != -1 {
		t.Errorf("mouseButtonHeld = %d, want -1", tw.mouseButtonHeld)
	}
	if got := ft.written(); got != "" {
		t.Errorf("writes = %q, want empty", got)
	}
}

func TestTerminalWidget_SuperClickFileLinks(t *testing.T) {
	dev, err := terminal.New("/bin/cat", 80, 24, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "source.go")
	if err := os.WriteFile(path, []byte("package main"), 0600); err != nil {
		t.Fatal(err)
	}
	dev.Snapshot(func(xt *xterm.Terminal) { xt.WriteString("source.go:12:3\x1b[?1006h\x1b[?1000h") })
	tw := NewTerminalWidget(dev, nil)
	tw.SetRect(Rect{W: 80, H: 24})
	opened := ""
	tw.WorkDir = dir
	tw.OnOpenFile = func(file string, _, _ int) { opened = file }
	for _, enabled := range []bool{true, false, true} {
		tw.SuperShortcuts = enabled
		tw.ClearSelection()
		opened = ""
		tw.HandleEvent(tcell.NewEventMouse(5, 0, tcell.ButtonNone, tcell.ModMeta))
		wantPointer := term.PointerDefault
		if enabled {
			wantPointer = term.PointerHand
		}
		if got := tw.PointerShapeAt(5, 0); got != wantPointer {
			t.Fatalf("enabled=%t: pointer=%q, want %q", enabled, got, wantPointer)
		}
		tw.HandleEvent(tcell.NewEventMouse(5, 0, tcell.Button1, tcell.ModMeta))
		if (opened == path) != enabled {
			t.Fatalf("enabled=%t: opened %q", enabled, opened)
		}
		tw.HandleEvent(tcell.NewEventMouse(5, 0, tcell.ButtonNone, tcell.ModMeta))
	}
	tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModMeta))
	if !tw.HasSelection() || tw.mouseButtonHeld != -1 {
		t.Fatal("Super+click without a link must start local selection instead of forwarding mouse input")
	}
}

func TestTerminalWidget_TrackingWithoutSGRStaysLocal(t *testing.T) {
	tw, ft := newWidgetWithFake(80, 24, 30, xterm.DecPrivateModes{
		MouseTrackingMode: "VT200",
		MouseEncoding:     "",
	})

	press := tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModNone)
	if got := tw.HandleEvent(press); got != EventCaptured {
		t.Fatalf("HandleEvent(press) = %v, want EventCaptured", got)
	}
	if !tw.hasSelection {
		t.Error("expected local selection to start when the app enabled tracking without SGR")
	}

	wheel := tcell.NewEventMouse(10, 10, tcell.WheelUp, tcell.ModNone)
	if got := tw.HandleEvent(wheel); got != EventConsumed {
		t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", got)
	}
	if tw.scrollOffset == 0 {
		t.Error("expected wheel to scroll locally when SGR mode is not enabled")
	}
	if got := ft.written(); got != "" {
		t.Errorf("writes = %q, want empty", got)
	}
}

func TestTerminalWidget_NoReportingStaysLocal(t *testing.T) {
	tw, ft := newWidgetWithFake(80, 24, 30, xterm.DecPrivateModes{
		MouseTrackingMode: "NONE",
		MouseEncoding:     "SGR",
	})

	if got := tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.Button1, tcell.ModNone)); got != EventCaptured {
		t.Fatalf("press = %v, want EventCaptured", got)
	}
	if got := tw.HandleEvent(tcell.NewEventMouse(6, 1, tcell.Button1, tcell.ModNone)); got != EventCaptured {
		t.Fatalf("drag = %v, want EventCaptured", got)
	}
	if got := tw.HandleEvent(tcell.NewEventMouse(6, 1, tcell.ButtonNone, tcell.ModNone)); got != EventIgnored {
		t.Fatalf("release = %v, want EventIgnored", got)
	}
	if !tw.hasSelection {
		t.Error("expected local selection to remain active after drag")
	}

	if got := tw.HandleEvent(tcell.NewEventMouse(10, 3, tcell.WheelUp, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("wheel up = %v, want EventConsumed", got)
	}
	if tw.scrollOffset != 3 {
		t.Errorf("scrollOffset after WheelUp = %d, want 3", tw.scrollOffset)
	}
	if got := tw.HandleEvent(tcell.NewEventMouse(10, 3, tcell.WheelDown, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("wheel down = %v, want EventConsumed", got)
	}
	if tw.scrollOffset != 0 {
		t.Errorf("scrollOffset after WheelDown = %d, want 0", tw.scrollOffset)
	}
	if got := ft.written(); got != "" {
		t.Errorf("writes = %q, want empty", got)
	}
}

func TestTerminalWidget_WheelScrollsLocallyWithoutMouseReporting(t *testing.T) {
	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	for i := 0; i < 10; i++ {
		term.WriteString("line\n")
	}
	deadline := time.Now().Add(2 * time.Second)
	for term.ScrollbackLen() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if term.ScrollbackLen() == 0 {
		t.Fatalf("setup: expected live ScrollbackLen() > 0, got %d", term.ScrollbackLen())
	}

	tw := NewTerminalWidget(term, &TerminalColorPalette{})
	tw.SetRect(Rect{X: 0, Y: 0, W: 20, H: 5})

	wheel := tcell.NewEventMouse(10, 3, tcell.WheelUp, tcell.ModNone)
	if result := tw.HandleEvent(wheel); result != EventConsumed {
		t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", result)
	}
	if tw.scrollOffset == 0 {
		t.Error("expected wheel to scroll locally when the app has not enabled mouse reporting")
	}
}

func TestTerminalWidget_MouseForwardingRealPTYSmoke(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	dev, err := terminal.New(exe, 80, 24, 0, []string{mouseForwardHelperEnv + "=1"}, "")
	if err != nil {
		t.Fatalf("terminal.New() error: %v", err)
	}
	defer dev.Close()

	updated := newUpdateChan(dev)
	dev.Run()

	waitForSmoke(t, dev, updated, "helper ready marker and SGR VT200 modes", func() bool {
		dm := dev.DecPrivateModes()
		return strings.Contains(string(dev.RawTail()), mouseForwardReadyMarker) &&
			dm.MouseEncoding == "SGR" &&
			dm.MouseTrackingMode == "VT200"
	})

	tw := NewTerminalWidget(dev, &TerminalColorPalette{})
	tw.SetRect(Rect{X: 0, Y: 0, W: 80, H: 24})

	if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModNone)); got != EventCaptured {
		t.Fatalf("HandleEvent(press) = %v, want EventCaptured", got)
	}
	waitForSmoke(t, dev, updated, `\x1b[<0;6;4M`, func() bool {
		return strings.Contains(string(dev.RawTail()), "\x1b[<0;6;4M")
	})

	if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("HandleEvent(release) = %v, want EventConsumed", got)
	}
	waitForSmoke(t, dev, updated, `\x1b[<0;6;4m`, func() bool {
		return strings.Contains(string(dev.RawTail()), "\x1b[<0;6;4m")
	})

	if got := tw.HandleEvent(tcell.NewEventMouse(10, 10, tcell.WheelUp, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", got)
	}
	waitForSmoke(t, dev, updated, `\x1b[<64;11;11M`, func() bool {
		return strings.Contains(string(dev.RawTail()), "\x1b[<64;11;11M")
	})
}
