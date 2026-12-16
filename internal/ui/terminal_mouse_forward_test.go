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

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/terminal"
	"github.com/eugenioenko/xterm-go"
	"github.com/gdamore/tcell/v3"
	stdterm "golang.org/x/term"
)

const (
	mouseForwardHelperEnv   = "TTT_TEST_MOUSE_FORWARD_HELPER"
	mouseForwardOutputEnv   = "TTT_TEST_MOUSE_FORWARD_OUTPUT"
	mouseForwardReadyMarker = "TTT_MOUSE_HELPER_READY"

	sgrVT200Mode = "\x1b[?1006h\x1b[?1000h"
	sgrDragMode  = "\x1b[?1006h\x1b[?1002h"
	sgrAnyMode   = "\x1b[?1006h\x1b[?1003h"
)

var scrollbackLines = strings.Repeat("line\r\n", 30)

// The ready marker must be written only after MakeRaw: nothing is sent to the
// child before it appears, so it cannot come from cooked-mode echo (issue #533).
func runMouseForwardPTYHelper() {
	fd := int(os.Stdin.Fd())
	oldState, err := stdterm.MakeRaw(fd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "MakeRaw: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = stdterm.Restore(fd, oldState) }()

	if _, err := os.Stdout.WriteString(os.Getenv(mouseForwardOutputEnv) + mouseForwardReadyMarker); err != nil {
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

type mouseLoopback struct {
	term    *terminal.Terminal
	updated chan struct{}
	mark    string
	syncs   int
}

// startMouseLoopback runs the test binary as a raw-mode echo child in a real
// PTY. output is written by the child before the ready marker, so modes and
// scrollback go through the same PTY reader and parser as a real program.
func startMouseLoopback(t *testing.T, cols, rows int, output string) *mouseLoopback {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error: %v", err)
	}
	dev, err := terminal.New(exe, cols, rows, 0, []string{
		mouseForwardHelperEnv + "=1",
		mouseForwardOutputEnv + "=" + output,
	}, "")
	if err != nil {
		t.Fatalf("terminal.New() error: %v", err)
	}
	t.Cleanup(dev.Close)

	lb := &mouseLoopback{term: dev, updated: newUpdateChan(dev), mark: mouseForwardReadyMarker}
	dev.Run()
	lb.waitFor(t, mouseForwardReadyMarker, func() bool {
		return strings.Contains(string(dev.RawTail()), mouseForwardReadyMarker)
	})
	return lb
}

func (lb *mouseLoopback) widget(rect Rect) *TerminalWidget {
	tw := NewTerminalWidget(lb.term, &TerminalColorPalette{})
	tw.SetRect(rect)
	return tw
}

// forwarded returns what the widget wrote to the PTY since the previous call.
// The PTY keeps write order, so once the sync marker echoes back, every
// earlier write has too; an empty result proves nothing was forwarded.
func (lb *mouseLoopback) forwarded(t *testing.T) string {
	t.Helper()
	lb.syncs++
	marker := fmt.Sprintf("<sync %d>", lb.syncs)
	lb.term.WriteString(marker)
	var tail string
	lb.waitFor(t, strconv.Quote(marker), func() bool {
		tail = string(lb.term.RawTail())
		return strings.Contains(tail, marker)
	})
	start := strings.LastIndex(tail, lb.mark) + len(lb.mark)
	end := strings.LastIndex(tail, marker)
	lb.mark = marker
	return tail[start:end]
}

func (lb *mouseLoopback) waitFor(t *testing.T, expected string, cond func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !cond() {
		select {
		case <-lb.updated:
		case <-ticker.C:
		case <-deadline:
			dm := lb.term.DecPrivateModes()
			t.Fatalf("timed out waiting for %s; modes={tracking=%s encoding=%s} exited=%t rawTail=%s",
				expected, dm.MouseTrackingMode, dm.MouseEncoding, lb.term.Exited(),
				strconv.Quote(string(lb.term.RawTail())))
		}
	}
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
			lb := startMouseLoopback(t, 80, 24, sgrVT200Mode)
			tw := lb.widget(Rect{W: 80, H: 24})

			if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tc.btn, tcell.ModNone)); got != EventCaptured {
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

			if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
				t.Fatalf("HandleEvent(release) = %v, want EventConsumed", got)
			}
			if tw.mouseButtonHeld != -1 {
				t.Errorf("mouseButtonHeld = %d after release, want -1", tw.mouseButtonHeld)
			}
			if tw.OwnsPointerCapture() {
				t.Error("expected OwnsPointerCapture() to be false after release")
			}

			want := fmt.Sprintf("\x1b[<%d;6;4M\x1b[<%d;6;4m", tc.code, tc.code)
			if got := lb.forwarded(t); got != want {
				t.Errorf("forwarded = %q, want %q", got, want)
			}
		})
	}
}

func TestTerminalWidget_ForwardsSGRDragAndMotion(t *testing.T) {
	tests := []struct {
		name string
		mode string
		want string
	}{
		{"VT200 ignores held move", sgrVT200Mode, "\x1b[<0;6;4M\x1b[<0;8;5m"},
		{"DRAG forwards held move", sgrDragMode, "\x1b[<0;6;4M\x1b[<32;8;5M\x1b[<0;8;5m"},
		{"ANY forwards held move", sgrAnyMode, "\x1b[<0;6;4M\x1b[<32;8;5M\x1b[<0;8;5m"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lb := startMouseLoopback(t, 80, 24, tc.mode)
			tw := lb.widget(Rect{W: 80, H: 24})

			if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModNone)); got != EventCaptured {
				t.Fatalf("press = %v, want EventCaptured", got)
			}
			if got := tw.HandleEvent(tcell.NewEventMouse(7, 4, tcell.Button1, tcell.ModNone)); got != EventCaptured {
				t.Fatalf("drag = %v, want EventCaptured", got)
			}
			if got := tw.HandleEvent(tcell.NewEventMouse(7, 4, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
				t.Fatalf("release = %v, want EventConsumed", got)
			}
			if got := lb.forwarded(t); got != tc.want {
				t.Errorf("forwarded = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("ANY forwards unpressed motion", func(t *testing.T) {
		lb := startMouseLoopback(t, 80, 24, sgrAnyMode)
		tw := lb.widget(Rect{W: 80, H: 24})
		if got := tw.HandleEvent(tcell.NewEventMouse(4, 2, tcell.ButtonNone, tcell.ModNone)); got != EventConsumed {
			t.Fatalf("move = %v, want EventConsumed", got)
		}
		if got, want := lb.forwarded(t), "\x1b[<35;5;3M"; got != want {
			t.Errorf("forwarded = %q, want %q", got, want)
		}
	})

	t.Run("DRAG ignores unpressed motion", func(t *testing.T) {
		lb := startMouseLoopback(t, 80, 24, sgrDragMode)
		tw := lb.widget(Rect{W: 80, H: 24})
		if got := tw.HandleEvent(tcell.NewEventMouse(4, 2, tcell.ButtonNone, tcell.ModNone)); got != EventIgnored {
			t.Fatalf("move = %v, want EventIgnored", got)
		}
		if got := lb.forwarded(t); got != "" {
			t.Errorf("forwarded = %q, want empty", got)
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
			lb := startMouseLoopback(t, 80, 24, scrollbackLines+sgrVT200Mode)
			tw := lb.widget(Rect{W: 80, H: 24})

			if got := tw.HandleEvent(tcell.NewEventMouse(10, 10, tc.btn, tcell.ModNone)); got != EventConsumed {
				t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", got)
			}
			if tw.scrollOffset != 0 {
				t.Errorf("scrollOffset = %d, want 0", tw.scrollOffset)
			}
			if got, want := lb.forwarded(t), fmt.Sprintf("\x1b[<%d;11;11M", tc.code); got != want {
				t.Errorf("forwarded = %q, want %q", got, want)
			}
		})
	}
}

func TestTerminalWidget_ForwardsSGRModifiers(t *testing.T) {
	lb := startMouseLoopback(t, 80, 24, sgrVT200Mode)
	tw := lb.widget(Rect{W: 80, H: 24})

	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.Button1, tcell.ModShift|tcell.ModAlt))
	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.ButtonNone, tcell.ModShift))
	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.WheelUp, tcell.ModCtrl|tcell.ModAlt))

	if got, want := lb.forwarded(t), "\x1b[<12;3;2M\x1b[<4;3;2m\x1b[<88;3;2M"; got != want {
		t.Errorf("forwarded = %q, want %q", got, want)
	}
}

func TestTerminalWidget_ClampsForwardedMouseCoords(t *testing.T) {
	lb := startMouseLoopback(t, 20, 10, sgrVT200Mode)
	tw := lb.widget(Rect{X: 10, Y: 5, W: 20, H: 10})

	tw.HandleEvent(tcell.NewEventMouse(2, 1, tcell.Button1, tcell.ModNone))
	tw.HandleEvent(tcell.NewEventMouse(50, 30, tcell.ButtonNone, tcell.ModNone))
	tw.HandleEvent(tcell.NewEventMouse(15, 8, tcell.WheelDown, tcell.ModNone))

	if got, want := lb.forwarded(t), "\x1b[<0;1;1M\x1b[<0;20;10m\x1b[<65;6;4M"; got != want {
		t.Errorf("forwarded = %q, want %q", got, want)
	}
}

func TestTerminalWidget_CtrlClickStaysLocalEvenWithMouseReporting(t *testing.T) {
	lb := startMouseLoopback(t, 80, 24, sgrVT200Mode)
	tw := lb.widget(Rect{W: 80, H: 24})

	if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModCtrl)); got != EventCaptured {
		t.Fatalf("HandleEvent(ctrl+press) = %v, want EventCaptured", got)
	}
	if !tw.hasSelection {
		t.Error("expected ctrl+click with no link to start local selection even though mouse reporting is enabled")
	}
	if tw.mouseButtonHeld != -1 {
		t.Errorf("mouseButtonHeld = %d, want -1", tw.mouseButtonHeld)
	}
	if got := lb.forwarded(t); got != "" {
		t.Errorf("forwarded = %q, want empty", got)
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
	lb := startMouseLoopback(t, 80, 24, scrollbackLines+"\x1b[?1000h")
	if dm := lb.term.DecPrivateModes(); dm.MouseTrackingMode != "VT200" || dm.MouseEncoding == "SGR" {
		t.Fatalf("setup: modes = {tracking=%s encoding=%s}, want VT200 without SGR", dm.MouseTrackingMode, dm.MouseEncoding)
	}
	tw := lb.widget(Rect{W: 80, H: 24})

	if got := tw.HandleEvent(tcell.NewEventMouse(5, 3, tcell.Button1, tcell.ModNone)); got != EventCaptured {
		t.Fatalf("HandleEvent(press) = %v, want EventCaptured", got)
	}
	if !tw.hasSelection {
		t.Error("expected local selection to start when the app enabled tracking without SGR")
	}

	if got := tw.HandleEvent(tcell.NewEventMouse(10, 10, tcell.WheelUp, tcell.ModNone)); got != EventConsumed {
		t.Fatalf("HandleEvent(wheel) = %v, want EventConsumed", got)
	}
	if tw.scrollOffset == 0 {
		t.Error("expected wheel to scroll locally when SGR mode is not enabled")
	}
	if got := lb.forwarded(t); got != "" {
		t.Errorf("forwarded = %q, want empty", got)
	}
}

func TestTerminalWidget_NoReportingStaysLocal(t *testing.T) {
	lb := startMouseLoopback(t, 80, 24, scrollbackLines+sgrVT200Mode+"\x1b[?1000l")
	if dm := lb.term.DecPrivateModes(); dm.MouseTrackingMode != "NONE" || dm.MouseEncoding != "SGR" {
		t.Fatalf("setup: modes = {tracking=%s encoding=%s}, want NONE with SGR", dm.MouseTrackingMode, dm.MouseEncoding)
	}
	tw := lb.widget(Rect{W: 80, H: 24})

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
	if got := lb.forwarded(t); got != "" {
		t.Errorf("forwarded = %q, want empty", got)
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
