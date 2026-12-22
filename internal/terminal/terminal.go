package terminal

import (
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aymanbagabas/go-pty"
	"github.com/eugenioenko/xterm-go"
)

const (
	AttrReverse   int16 = 1
	AttrUnderline int16 = 2
	AttrBold      int16 = 4
	AttrItalic    int16 = 16
	AttrBlink     int16 = 32
)

const rawTailMax = 64 * 1024

const (
	hangupGrace   = 500 * time.Millisecond
	readLoopGrace = time.Second
)

type Terminal struct {
	// cbMu serializes OnUpdate/OnExit with Close, so no callback fires after
	// Close returns. closed is written under both cbMu and mu.
	cbMu       sync.Mutex
	mu         sync.Mutex
	term       *xterm.Terminal
	pt         pty.Pty
	cmd        *pty.Cmd
	cols, rows int
	done       chan struct{}
	waited     chan struct{}
	started    bool
	closed     bool
	exited     bool
	ptyClosed  bool
	rawTail    []byte
	lastRead   time.Time
	// promptMarker tracks the row of the last OSC 133 prompt start while
	// that prompt is still being edited; promptCol is the column it starts at.
	promptMarker *xterm.Marker
	promptCol    int
	clipboard    string
	hasClipboard bool
	OnUpdate     func()
	OnExit       func()

	updatePending atomic.Bool
}

// New spawns the terminal program in a fresh PTY. `args` are passed to the
// program unchanged (e.g. Shell="pi", Args=["--model", "openrouter/free"]); a
// plain shell call site simply omits them.
// Environment entries use KEY=value to set a value and a bare KEY to remove it.
func New(shell string, cols, rows, scrollbackMax int, env []string, dir string, args ...string) (*Terminal, error) {
	resolved, err := resolveShell(shell)
	if err != nil {
		return nil, err
	}
	shell = resolved

	if scrollbackMax <= 0 {
		scrollbackMax = 1000
	}

	t := &Terminal{
		cols:   cols,
		rows:   rows,
		done:   make(chan struct{}),
		waited: make(chan struct{}),
	}

	pt, err := pty.New()
	if err != nil {
		return nil, err
	}
	pollable, err := makePtyPollable(pt)
	if err != nil {
		_ = pt.Close()
		return nil, err
	}
	pt = pollable

	t.term = xterm.New(
		xterm.WithCols(cols),
		xterm.WithRows(rows),
		xterm.WithScrollback(scrollbackMax),
	)
	t.watchPromptMarks()
	t.watchClipboard()
	t.term.OnData(func(s string) {
		if _, err := io.WriteString(pt, s); err != nil {
			slog.Debug("terminal response write", "error", err)
		}
	})

	cmd := pt.Command(shell, args...)
	// Verify dir exists before setting it — chaos monkey and random commands can
	// delete the workspace dir, causing Start to fail with "no such file or directory"
	if dir != "" {
		if _, err := os.Stat(dir); err == nil {
			cmd.Dir = dir
		}
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	for _, entry := range env {
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "=") {
			cmd.Env = append(cmd.Env, entry)
		} else {
			cmd.Env = slices.DeleteFunc(cmd.Env, func(s string) bool {
				name, _, _ := strings.Cut(s, "=")
				return name == entry || runtime.GOOS == "windows" && strings.EqualFold(name, entry)
			})
		}
	}

	if err := pt.Resize(cols, rows); err != nil {
		_ = pt.Close()
		return nil, err
	}

	restoreHangup := defaultHangupForChild()
	err = cmd.Start()
	restoreHangup()
	if err != nil {
		_ = pt.Close()
		return nil, err
	}
	t.pt = pt
	t.cmd = cmd

	return t, nil
}

func defaultShell() string {
	if runtime.GOOS == "windows" {
		if comspec := os.Getenv("COMSPEC"); comspec != "" {
			return comspec
		}
		return "powershell.exe"
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

// resolveShell normalizes the shell program path. If shell contains no directory
// separators, it is resolved against PATH using exec.LookPath so that callers
// supplying a working directory (e.g. workspace folder on Windows) do not have
// the shell mistakenly looked up relative to that directory.
func resolveShell(shell string) (string, error) {
	if shell == "" {
		shell = defaultShell()
	}
	if !strings.ContainsAny(shell, `/\`) && filepath.VolumeName(shell) == "" {
		if resolved, err := exec.LookPath(shell); err == nil {
			return filepath.Abs(resolved)
		} else {
			return "", err
		}
	}
	return shell, nil
}

func (t *Terminal) Run() {
	t.mu.Lock()
	t.started = true
	t.mu.Unlock()
	go t.waitLoop()
	go t.readLoop()
}

func (t *Terminal) Exited() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.exited
}

func (t *Terminal) waitLoop() {
	if t.cmd == nil {
		close(t.waited)
		return
	}
	_ = t.cmd.Wait()

	t.mu.Lock()
	t.exited = true
	unixPty, isUnix := t.pt.(pty.UnixPty)
	if isUnix {
		// go-pty retains the parent's slave fd. Release it so the reader can
		// drain to EOF without closing the master and discarding queued output.
		_ = unixPty.Slave().Close()
		t.lastRead = time.Now()
	}
	t.mu.Unlock()
	close(t.waited)

	if isUnix {
		t.waitForDrain()
	}

	t.mu.Lock()
	t.closePty()
	t.mu.Unlock()

	// Close() already tears the tab down; firing OnExit there would close it twice.
	t.cbMu.Lock()
	defer t.cbMu.Unlock()
	if !t.closed && t.OnExit != nil {
		t.OnExit()
	}
}

func (t *Terminal) waitForDrain() {
	timer := time.NewTimer(readLoopGrace)
	defer timer.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-timer.C:
			t.mu.Lock()
			remaining := readLoopGrace - time.Since(t.lastRead)
			t.mu.Unlock()
			// Bound an idle slave holder without cutting off an active drain.
			if remaining <= 0 {
				return
			}
			timer.Reset(remaining)
		}
	}
}

func (t *Terminal) readLoop() {
	defer close(t.done)
	buf := make([]byte, 4096)
	for {
		n, err := t.pt.Read(buf)
		if n > 0 {
			t.mu.Lock()
			if !t.closed {
				_, _ = t.term.Write(buf[:n])
				t.appendRawTail(buf[:n])
			}
			t.lastRead = time.Now()
			t.mu.Unlock()
			t.cbMu.Lock()
			if !t.closed && t.OnUpdate != nil && t.updatePending.CompareAndSwap(false, true) {
				t.OnUpdate()
			}
			t.cbMu.Unlock()
		}
		if err != nil {
			t.mu.Lock()
			t.exited = true
			t.mu.Unlock()
			return
		}
	}
}

func (t *Terminal) WriteString(s string) {
	if _, err := io.WriteString(t.pt, s); err != nil {
		slog.Debug("terminal input write", "error", err)
	}
}

func (t *Terminal) Resize(cols, rows int) {
	// xterm clamps below these itself; matching it here keeps t.cols/t.rows in
	// step with the emulator.
	cols = max(cols, xterm.MinimumCols)
	rows = max(rows, xterm.MinimumRows)
	t.mu.Lock()
	defer t.mu.Unlock()
	if cols == t.cols && rows == t.rows {
		return
	}
	if !t.exited && !t.closed {
		if err := t.pt.Resize(cols, rows); err != nil {
			slog.Warn("resize terminal", "cols", cols, "rows", rows, "error", err)
			return
		}
	}
	t.resizeEmulator(cols, rows)
}

// resizeEmulator reports whether the size changed. An unchanged size must not
// clear the prompt: the pty sends no SIGWINCH for it, so nothing redraws it.
func (t *Terminal) resizeEmulator(cols, rows int) bool {
	if cols == t.cols && rows == t.rows {
		return false
	}
	// ConPTY repaints the screen itself on resize; the blanking is only for
	// Unix ptys, where the shell's SIGWINCH redraw is what brings it back.
	if runtime.GOOS != "windows" {
		t.clearPromptForRedraw()
	}
	t.cols = cols
	t.rows = rows
	t.term.Resize(cols, rows)
	return true
}

// AckUpdate must run before a frame reads the emulator so later output re-arms OnUpdate.
func (t *Terminal) AckUpdate() {
	t.updatePending.Store(false)
}

func (t *Terminal) Snapshot(fn func(term *xterm.Terminal)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fn(t.term)
}

func (t *Terminal) CursorPos() (x, y int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.term.CursorX(), t.term.CursorY()
}

func (t *Terminal) Size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cols, t.rows
}

// Close hangs up the shell the way a terminal emulator does when its window
// closes, and kills the shell's process group only if the shell outlives the
// hangup. Jobs that ignore SIGHUP (nohup) survive a shell that exits, as they
// would under a real terminal.
func (t *Terminal) Close() {
	t.cbMu.Lock()
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		t.cbMu.Unlock()
		return
	}
	t.closed = true
	started := t.started
	t.mu.Unlock()
	t.cbMu.Unlock()

	shellRunning := t.cmd != nil && t.cmd.Process != nil
	if started {
		select {
		case <-t.waited:
			shellRunning = false
		default:
		}
	}
	t.signalShell(sigHangup, started)
	// Closing the pty while bash handles SIGHUP can make it exit without
	// hanging up its jobs, so the pty stays open until the shell is gone.
	if started {
		select {
		case <-t.waited:
		case <-time.After(hangupGrace):
		}
	}
	t.mu.Lock()
	t.closePty()
	t.mu.Unlock()
	// PTY hangup wakes a shell that did not act on the explicit SIGHUP.
	// Let it finish hanging up its jobs before escalating to SIGKILL.
	if started {
		select {
		case <-t.waited:
		case <-time.After(hangupGrace):
		}
	}
	t.signalShell(sigKill, started)
	if started {
		<-t.waited
		// Jobs of a shell that exited on its own are not ours to hang up.
		if shellRunning {
			hangupSessionJobs(t.cmd.Process.Pid)
		}
		select {
		case <-t.done:
		case <-time.After(readLoopGrace):
		}
	}
}

func (t *Terminal) closePty() {
	// Caller holds t.mu.
	if t.ptyClosed {
		return
	}
	t.ptyClosed = true
	_ = t.pt.Close()
}

func (t *Terminal) signalShell(sig shellSignal, started bool) {
	if t.cmd == nil || t.cmd.Process == nil {
		return
	}
	if started {
		// Once reaped, the pid (and its group id) may belong to another process.
		select {
		case <-t.waited:
			return
		default:
		}
	}
	signalProcessGroup(t.cmd.Process, sig)
}

func (t *Terminal) ScrollbackLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.term.Buffer().YBase
}

func (t *Terminal) IsAltBufferActive() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.term.IsAltBufferActive()
}

func (t *Terminal) DecPrivateModes() xterm.DecPrivateModes {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.term.DecPrivateModes()
}

// appendRawTail must be called with t.mu held.
func (t *Terminal) appendRawTail(b []byte) {
	if len(b) >= rawTailMax {
		t.rawTail = append(t.rawTail[:0], b[len(b)-rawTailMax:]...)
		return
	}
	if excess := len(t.rawTail) + len(b) - rawTailMax; excess > 0 {
		copy(t.rawTail, t.rawTail[excess:])
		t.rawTail = t.rawTail[:len(t.rawTail)-excess]
	}
	t.rawTail = append(t.rawTail, b...)
}

// RawTail returns the most recent bytes read from the PTY, unparsed by xterm.
func (t *Terminal) RawTail() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]byte, len(t.rawTail))
	copy(out, t.rawTail)
	return out
}

// ScreenText renders the visible screen as plain lines (trailing blanks
// trimmed). Unlike RawTail, this is terminal-emulator output: real rows, no
// ANSI escapes — what a human sees. Plugins use it for pattern watches.
func (t *Terminal) ScreenText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	buf := t.term.NormalBuffer()
	if t.term.IsAltBufferActive() {
		// a TUI (pi, lazygit, vim) renders in the alternate screen: that is
		// the text a human sees
		buf = t.term.AltBuffer()
	}
	rows := t.rows
	var lines []string
	for y := 0; y < rows; y++ {
		idx := buf.YBase + y
		if idx >= buf.Lines.Length() {
			break
		}
		lines = append(lines, buf.Lines.Get(idx).TranslateToString(true, 0, -1))
	}
	return strings.Join(lines, "\n")
}

func (t *Terminal) PID() int { return t.cmd.Process.Pid }
