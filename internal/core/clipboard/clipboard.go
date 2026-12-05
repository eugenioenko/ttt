package clipboard

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	clipboardTimeout     = time.Second
	clipboardWaitDelay   = 100 * time.Millisecond
	clipboardBackoffBase = 5 * time.Second
	clipboardBackoffMax  = 30 * time.Second
)

type helperBackoff struct {
	consecutive int
	until       time.Time
}

func (b *helperBackoff) active(now time.Time) bool {
	return !b.until.IsZero() && now.Before(b.until)
}

func (b *helperBackoff) reset() {
	b.consecutive = 0
	b.until = time.Time{}
}

func (b *helperBackoff) record(now time.Time, base, maxWait time.Duration) {
	b.consecutive++
	shift := min(b.consecutive-1, 4)
	delay := maxWait
	if base <= maxWait>>shift {
		delay = base << shift
	}
	b.until = now.Add(delay)
}

type pendingWrite struct {
	text string
	name string
	args []string
	done chan struct{}
}

type inflightRead struct {
	done   chan struct{}
	cancel context.CancelFunc
}

type storeConfig struct {
	now         func() time.Time
	timeout     time.Duration
	backoffBase time.Duration
	backoffMax  time.Duration
	findCopy    func() (string, []string)
	findPaste   func() (string, []string)
	runCopy     func(ctx context.Context, name string, args []string, text string) error
	runPaste    func(ctx context.Context, name string, args []string) (string, bool, error)
}

type storeState struct {
	content        string
	useSystem      bool
	writeSeq       uint64
	readSeq        uint64
	lastReadDoneID uint64
	pasteBackoff   helperBackoff
	cfg            storeConfig
}

type store struct {
	lifecycleMu sync.Mutex
	mu          sync.Mutex
	draining    bool
	storeState

	// oscMu is never nested with mu so DisableSystem and SetOSCWriter(nil)
	// never return while an OSC 52 write is in progress.
	oscMu      sync.Mutex
	oscEnabled bool
	oscWriter  io.Writer
	oscEpoch   uint64
	oscSeq     uint64

	writeEpoch    uint64
	pending       *pendingWrite
	writeRunning  bool
	writeCancel   context.CancelFunc
	workerDone    chan struct{}
	lastWriteDone <-chan struct{}
	activeReads   map[*inflightRead]struct{}
}

func defaultStoreConfig() storeConfig {
	return storeConfig{
		now:         time.Now,
		timeout:     clipboardTimeout,
		backoffBase: clipboardBackoffBase,
		backoffMax:  clipboardBackoffMax,
		findCopy:    findCopyCmd,
		findPaste:   findPasteCmd,
		runCopy:     defaultRunCopy,
		runPaste:    defaultRunPaste,
	}
}

var defaultStore = &store{
	oscEnabled: true,
	storeState: storeState{
		useSystem: true,
		cfg:       defaultStoreConfig(),
	},
}

func DisableSystem()               { defaultStore.disableSystem() }
func SetOSCWriter(w io.Writer)     { defaultStore.setOSCWriter(w) }
func Set(s string)                 { defaultStore.set(s) }
func Get() string                  { return defaultStore.get() }
func Seq() uint64                  { return defaultStore.seq() }
func WriteDone() <-chan struct{}   { return defaultStore.writeDoneChan() }
func Shutdown(grace time.Duration) { defaultStore.shutdown(grace) }

// SetSync updates the clipboard and waits for that write's system publication
// attempt (or cancellation if superseded). Bounded return time requires the
// active backend's Write callback to return promptly when ctx is canceled.
func SetSync(s string) {
	if done := defaultStore.set(s); done != nil {
		<-done
	}
}

// SystemBackend overrides the native clipboard helpers. Both Write and Read
// must return promptly when ctx is canceled so SetSync and Shutdown stay bounded.
type SystemBackend struct {
	Write       func(ctx context.Context, text string) error
	Read        func(ctx context.Context) (string, bool, error)
	Timeout     time.Duration
	BackoffBase time.Duration
	BackoffMax  time.Duration
	Now         func() time.Time
}

func SetSystemBackend(b *SystemBackend) func() { return defaultStore.setSystemBackend(b) }

func (s *store) disableSystem() {
	s.mu.Lock()
	s.useSystem = false
	s.lastWriteDone = nil
	var dropDone chan struct{}
	if s.pending != nil {
		dropDone = s.pending.done
		s.pending = nil
	}
	writeCancel := s.writeCancel
	readCancels := make([]context.CancelFunc, 0, len(s.activeReads))
	for r := range s.activeReads {
		if r.cancel != nil {
			readCancels = append(readCancels, r.cancel)
		}
	}
	s.mu.Unlock()

	s.oscMu.Lock()
	s.oscEnabled = false
	s.oscMu.Unlock()

	if dropDone != nil {
		close(dropDone)
	}
	if writeCancel != nil {
		writeCancel()
	}
	for _, cancel := range readCancels {
		cancel()
	}
}

func (s *store) setOSCWriter(w io.Writer) {
	s.oscMu.Lock()
	s.oscWriter = w
	s.oscMu.Unlock()
}

func (s *store) seq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeSeq
}

func (s *store) writeDoneChan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastWriteDone
}

// Set retains a process-local copy immediately and publishes to native
// clipboard helpers on a background worker so stalled helpers never block the UI.
func (s *store) set(text string) <-chan struct{} {
	var (
		cancelSuperseded context.CancelFunc
		supersededDone   chan struct{}
		writeDone        chan struct{}
	)
	s.mu.Lock()
	s.content = text
	s.writeSeq++
	epoch, seq := s.writeEpoch, s.writeSeq
	s.lastWriteDone = nil
	emitOSC := s.useSystem && !s.draining
	if emitOSC {
		if s.pending != nil {
			supersededDone = s.pending.done
			s.pending = nil
		}
		if s.writeRunning {
			// Cancel any superseded in-flight write immediately, even when no
			// native helper is available for the newer Set (e.g. OSC 52 only).
			cancelSuperseded = s.writeCancel
		}
		if name, args := s.cfg.findCopy(); name != "" {
			writeDone = make(chan struct{})
			s.pending = &pendingWrite{text: text, name: name, args: args, done: writeDone}
			s.lastWriteDone = writeDone
			if !s.writeRunning {
				s.writeRunning = true
				wDone := make(chan struct{})
				s.workerDone = wDone
				go s.writeLoop(wDone)
			}
		}
	}
	s.mu.Unlock()

	if supersededDone != nil {
		close(supersededDone)
	}
	if cancelSuperseded != nil {
		cancelSuperseded()
	}
	if emitOSC {
		s.oscMu.Lock()
		if s.oscEnabled && s.oscWriter != nil && epoch == s.oscEpoch && seq > s.oscSeq {
			s.oscSeq = seq
			encoded := base64.StdEncoding.EncodeToString([]byte(text))
			_, _ = fmt.Fprintf(s.oscWriter, "\033]52;c;%s\a", encoded)
		}
		s.oscMu.Unlock()
	}
	return writeDone
}

func (s *store) localAuthoritativeLocked() bool {
	return s.writeRunning || s.pending != nil
}

func (s *store) get() string {
	s.mu.Lock()
	if !s.useSystem || s.draining || s.pasteBackoff.active(s.cfg.now()) || s.localAuthoritativeLocked() {
		text := s.content
		s.mu.Unlock()
		return text
	}
	name, args := s.cfg.findPaste()
	if name == "" {
		text := s.content
		s.mu.Unlock()
		return text
	}
	s.readSeq++
	readID := s.readSeq
	seq := s.writeSeq
	cfg := s.cfg
	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	r := &inflightRead{done: make(chan struct{}), cancel: cancel}
	if s.activeReads == nil {
		s.activeReads = make(map[*inflightRead]struct{})
	}
	s.activeReads[r] = struct{}{}
	s.mu.Unlock()

	var (
		text      string
		ok        bool
		err       error
		completed bool
		out       string
	)
	func() {
		defer func() {
			ctxErr := ctx.Err()
			cancel()
			canceled := errors.Is(ctxErr, context.Canceled)
			timedOut := !canceled && isTimeoutErr(ctxErr, err)

			s.mu.Lock()
			delete(s.activeReads, r)
			if completed && !canceled && readID >= s.lastReadDoneID {
				if err == nil {
					s.lastReadDoneID = readID
					s.pasteBackoff.reset()
				} else if timedOut {
					s.lastReadDoneID = readID
					s.pasteBackoff.record(s.cfg.now(), s.cfg.backoffBase, s.cfg.backoffMax)
				}
			}
			if !s.useSystem || s.draining || s.writeSeq != seq || s.localAuthoritativeLocked() {
				out = s.content
			} else if ok {
				out = text
			} else {
				out = s.content
			}
			s.mu.Unlock()
			close(r.done)
		}()
		text, ok, err = cfg.runPaste(ctx, name, args)
		completed = true
	}()
	return out
}

func (s *store) writeLoop(wDone chan struct{}) {
	defer func() {
		s.mu.Lock()
		var dropDone chan struct{}
		if s.workerDone == wDone {
			if s.pending != nil {
				dropDone = s.pending.done
				s.pending = nil
			}
			s.writeRunning = false
			s.writeCancel = nil
			s.workerDone = nil
		}
		s.mu.Unlock()
		if dropDone != nil {
			close(dropDone)
		}
		close(wDone)
	}()

	for {
		s.mu.Lock()
		if !s.useSystem || s.pending == nil {
			var dropDone chan struct{}
			if s.pending != nil {
				dropDone = s.pending.done
				s.pending = nil
			}
			if s.workerDone == wDone {
				s.writeRunning = false
				s.writeCancel = nil
				s.workerDone = nil
			}
			s.mu.Unlock()
			if dropDone != nil {
				close(dropDone)
			}
			return
		}
		pw := s.pending
		s.pending = nil
		cfg := s.cfg
		ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
		s.writeCancel = cancel
		s.mu.Unlock()

		var exiting bool
		var dropDone chan struct{}
		func() {
			defer func() {
				cancel()
				s.mu.Lock()
				s.writeCancel = nil
				exiting = !s.useSystem || s.pending == nil
				if exiting {
					if s.pending != nil {
						dropDone = s.pending.done
						s.pending = nil
					}
					if s.workerDone == wDone {
						s.writeRunning = false
						s.workerDone = nil
					}
				}
				s.mu.Unlock()
				close(pw.done)
				if dropDone != nil {
					close(dropDone)
				}
			}()
			_ = cfg.runCopy(ctx, pw.name, pw.args, pw.text)
		}()
		if exiting {
			return
		}
	}
}

func (s *store) drain(grace time.Duration) {
	s.mu.Lock()
	s.draining = true
	reads := make([]*inflightRead, 0, len(s.activeReads))
	for r := range s.activeReads {
		reads = append(reads, r)
	}
	wDone := s.workerDone
	s.mu.Unlock()

	for _, r := range reads {
		if r.cancel != nil {
			r.cancel()
		}
	}
	if wDone != nil {
		if grace <= 0 {
			s.cancelWrite()
			<-wDone
		} else {
			timer := time.NewTimer(grace)
			select {
			case <-wDone:
				timer.Stop()
			case <-timer.C:
				s.cancelWrite()
				<-wDone
			}
		}
	}
	for _, r := range reads {
		<-r.done
	}
}

func (s *store) shutdown(grace time.Duration) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.drain(grace)
}

func (s *store) cancelWrite() {
	s.mu.Lock()
	var dropDone chan struct{}
	if s.pending != nil {
		dropDone = s.pending.done
		s.pending = nil
	}
	cancel := s.writeCancel
	s.mu.Unlock()
	if dropDone != nil {
		close(dropDone)
	}
	if cancel != nil {
		cancel()
	}
}

func (s *store) setSystemBackend(b *SystemBackend) func() {
	s.lifecycleMu.Lock()
	s.drain(0)

	s.mu.Lock()
	prevState := s.storeState
	s.writeEpoch++
	newEpoch := s.writeEpoch
	s.storeState = storeState{useSystem: true, cfg: defaultStoreConfig()}
	s.lastWriteDone = nil
	if b != nil {
		if b.Timeout > 0 {
			s.cfg.timeout = b.Timeout
		}
		if b.BackoffBase > 0 {
			s.cfg.backoffBase = b.BackoffBase
		}
		if b.BackoffMax > 0 {
			s.cfg.backoffMax = b.BackoffMax
		}
		if b.Now != nil {
			s.cfg.now = b.Now
		}
		if b.Write != nil {
			writeFn := b.Write
			s.cfg.findCopy = func() (string, []string) { return "custom", nil }
			s.cfg.runCopy = func(ctx context.Context, _ string, _ []string, text string) error {
				return writeFn(ctx, text)
			}
		} else {
			s.cfg.findCopy = func() (string, []string) { return "", nil }
		}
		if b.Read != nil {
			readFn := b.Read
			s.cfg.findPaste = func() (string, []string) { return "custom", nil }
			s.cfg.runPaste = func(ctx context.Context, _ string, _ []string) (string, bool, error) {
				return readFn(ctx)
			}
		} else {
			s.cfg.findPaste = func() (string, []string) { return "", nil }
		}
	}
	s.mu.Unlock()

	s.oscMu.Lock()
	prevOSCEnabled, prevOSCWriter := s.oscEnabled, s.oscWriter
	s.oscEnabled = true
	s.oscEpoch = newEpoch
	s.oscSeq = 0
	s.oscMu.Unlock()

	s.mu.Lock()
	s.draining = false
	s.mu.Unlock()
	s.lifecycleMu.Unlock()

	return func() {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		s.drain(0)

		s.mu.Lock()
		s.writeEpoch++
		restoreEpoch := s.writeEpoch
		s.storeState = prevState
		s.lastWriteDone = nil
		s.mu.Unlock()

		s.oscMu.Lock()
		s.oscEnabled, s.oscWriter = prevOSCEnabled, prevOSCWriter
		s.oscEpoch = restoreEpoch
		s.oscSeq = 0
		s.oscMu.Unlock()

		s.mu.Lock()
		s.draining = false
		s.mu.Unlock()
	}
}

func isTimeoutErr(ctxErr, err error) bool {
	return errors.Is(ctxErr, context.DeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, exec.ErrWaitDelay)
}

func defaultRunCopy(ctx context.Context, name string, args []string, text string) error {
	c := exec.CommandContext(ctx, name, args...)
	configureCommand(c)
	c.WaitDelay = clipboardWaitDelay
	c.Stdin = strings.NewReader(text)
	return c.Run()
}

func defaultRunPaste(ctx context.Context, name string, args []string) (string, bool, error) {
	if filepath.Base(name) == "wl-paste" {
		types, err := pasteOutput(ctx, name, "--list-types")
		if err != nil {
			return "", false, err
		}
		offered := strings.TrimSpace(string(types))
		// wl-paste --type text can select image/svg+xml.
		mimeType := waylandTextType(offered)
		if mimeType == "" {
			return "", offered != "", nil
		}
		args = append(args, "--type", mimeType)
	}

	out, err := pasteOutput(ctx, name, args...)
	if err != nil || len(out) == 0 {
		return "", false, err
	}
	return string(out), true, nil
}

func pasteOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	configureCommand(c)
	c.WaitDelay = clipboardWaitDelay
	return c.Output()
}

func waylandTextType(offered string) string {
	var plain, other string
	for line := range strings.SplitSeq(offered, "\n") {
		mimeType := strings.TrimSpace(line)
		mediaType, _, _ := strings.Cut(strings.ToLower(mimeType), ";")
		switch {
		case strings.EqualFold(mimeType, "text/plain;charset=utf-8"):
			return mimeType
		case mediaType == "text/plain":
			plain = cmp.Or(plain, mimeType)
		case strings.HasPrefix(mediaType, "text/"), mimeType == "UTF8_STRING", mimeType == "TEXT", mimeType == "STRING":
			other = cmp.Or(other, mimeType)
		}
	}
	return cmp.Or(plain, other)
}

func findCopyCmd() (string, []string) {
	if runtime.GOOS == "darwin" {
		return "pbcopy", nil
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := exec.LookPath("wl-copy"); err == nil {
			return p, nil
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if p, err := exec.LookPath("xclip"); err == nil {
			return p, []string{"-selection", "clipboard"}
		}
		if p, err := exec.LookPath("xsel"); err == nil {
			return p, []string{"--clipboard", "--input"}
		}
	}
	return "", nil
}

func findPasteCmd() (string, []string) {
	if runtime.GOOS == "darwin" {
		return "pbpaste", nil
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p, err := exec.LookPath("wl-paste"); err == nil {
			return p, []string{"--no-newline"}
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if p, err := exec.LookPath("xclip"); err == nil {
			return p, []string{"-selection", "clipboard", "-o"}
		}
		if p, err := exec.LookPath("xsel"); err == nil {
			return p, []string{"--clipboard", "--output"}
		}
	}
	return "", nil
}
