package app

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/core/clipboard"
	"github.com/eugenioenko/ttt/internal/terminal"
	"github.com/eugenioenko/ttt/internal/ui"

	"github.com/gdamore/tcell/v3"
)

func waitForTerminalOutput(t *testing.T, term *terminal.Terminal, expected string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(string(term.RawTail()), expected) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for terminal output %q", expected)
}

func TestAppCopyAndPaste_TerminalFocused(t *testing.T) {
	clipboard.DisableSystem()
	a := buildTestApp(t, config.DefaultSettings())

	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	tw := ui.NewTerminalWidget(term, nil)
	tw.SetRect(ui.Rect{X: 0, Y: 0, W: 20, H: 5})

	a.TerminalPanel.AddTerminal(tw)
	a.Root.SetFocus(a.TerminalPanel)

	if got := a.focusedTerminalWidget(); got != tw {
		t.Fatalf("focusedTerminalWidget() = %v, want %v", got, tw)
	}

	clipboard.Set("hello from clipboard")
	a.Paste()

	waitForTerminalOutput(t, term, "hello from clipboard")

	clipboard.Set("keep this")
	a.Copy()
	if got := clipboard.Get(); got != "keep this" {
		t.Errorf("clipboard.Get() = %q, want %q (should not copy editor content when terminal focused)", got, "keep this")
	}
}

func TestHandleRightClick_FocusesTerminal(t *testing.T) {
	originalConfigDir := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = originalConfigDir })

	clipboard.DisableSystem()
	a := buildTestApp(t, config.DefaultSettings())
	a.Reg = command.NewRegistry()
	RegisterCommands(a)

	term, err := terminal.New("/bin/cat", 20, 5, 1000, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Run()

	tw := ui.NewTerminalWidget(term, nil)
	tw.SetRect(ui.Rect{X: 0, Y: 0, W: 80, H: 10})
	a.TerminalPanel.AddTerminal(tw)

	a.SplitPanel.SetRect(ui.Rect{X: 0, Y: 0, W: 80, H: 24})
	a.ContentSplit.SetRect(ui.Rect{X: 0, Y: 0, W: 80, H: 24})
	a.ContentSplit.ShowBottom = true
	a.BottomPanel.SetActivePanel("terminal")

	a.Root.SetFocus(a.EditorGroup)

	divY := a.ContentSplit.DividerScreenY()
	handleRightClick(a, 10, divY+2)

	if a.menuReturnFocus != a.TerminalPanel {
		t.Errorf("menuReturnFocus = %v, want %v", a.menuReturnFocus, a.TerminalPanel)
	}

	w := a.Root.TopOverlayWidget()
	if w == nil {
		t.Fatal("expected menu overlay to be open")
	}
	menu, ok := w.(*ui.ContextMenuWidget)
	if !ok {
		t.Fatalf("expected ContextMenuWidget, got %T", w)
	}
	menu.OnExec("editor.paste")

	if got := a.focusedTerminalWidget(); got != tw {
		t.Errorf("focusedTerminalWidget() = %v, want %v", got, tw)
	}
}

func openClipboardTestEditor(t *testing.T, content string) (*App, string) {
	t.Helper()
	a := prepareListenTestApp(t)
	filePath := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.EditorGroup.OpenFile(filePath); err != nil {
		t.Fatal(err)
	}
	kbs := config.DefaultKeybindings()
	if err := config.ParseKeyBindings(kbs); err != nil {
		t.Fatal(err)
	}
	BindKeys(a.Root, a.Reg, kbs)
	a.Root.SetFocus(a.EditorGroup)
	startListenTestEventLoop(t, a)
	return a, filePath
}

func TestCutAndImmediatePasteStayResponsiveWithStalledCopyHelper(t *testing.T) {
	restore := clipboard.SetSystemBackend(&clipboard.SystemBackend{
		Timeout: time.Second,
		Write:   func(ctx context.Context, _ string) error { <-ctx.Done(); return ctx.Err() },
		Read:    func(ctx context.Context) (string, bool, error) { <-ctx.Done(); return "", false, ctx.Err() },
	})
	defer restore()

	a, filePath := openClipboardTestEditor(t, "one\ntwo\nthree\nfour\n")
	start := time.Now()
	for _, key := range []tcell.Key{tcell.KeyCtrlX, tcell.KeyCtrlX, tcell.KeyCtrlX, tcell.KeyCtrlV, tcell.KeyCtrlS} {
		if err := a.Screen.PostEvent(tcell.NewEventKey(key, "", tcell.ModCtrl)); err != nil {
			t.Fatal(err)
		}
	}
	var bufText string
	if err := runExecMain(a, func() error {
		bufText = strings.Join(a.EditorGroup.ActiveBuffer().Lines, "\n")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("3x Ctrl+X + Ctrl+V + Ctrl+S blocked UI for %s", elapsed)
	}
	saved, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if bufText != "three\nfour\n" || string(saved) != "three\nfour\n" {
		t.Fatalf("buf=%q disk=%q, want %q", bufText, string(saved), "three\nfour\n")
	}
}

func TestExecCopyWaitsForPublicationAndSurvivesConcurrentQuit(t *testing.T) {
	var (
		mu       sync.Mutex
		external string
	)
	writeStarted := make(chan struct{})
	releaseWrite := make(chan struct{})
	restore := clipboard.SetSystemBackend(&clipboard.SystemBackend{
		Timeout: time.Second,
		Write: func(ctx context.Context, text string) error {
			select {
			case <-writeStarted:
			default:
				close(writeStarted)
			}
			select {
			case <-releaseWrite:
				mu.Lock()
				external = text
				mu.Unlock()
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer restore()

	a, _ := openClipboardTestEditor(t, "copied line\n")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stopServer := serveExec(a, ln)
	defer stopServer()

	respCh := make(chan *http.Response, 1)
	errCh := make(chan error, 1)
	go func() {
		resp, reqErr := http.Post("http://"+ln.Addr().String()+"/exec", "text/plain", strings.NewReader("copy"))
		if reqErr != nil {
			errCh <- reqErr
			return
		}
		respCh <- resp
	}()

	<-writeStarted
	// Hold past RunExecScriptSep's 50ms inter-command sleep to prove /exec
	// actually waits on clipboard publication before replying.
	select {
	case resp := <-respCh:
		_ = resp.Body.Close()
		t.Fatal("/exec copy returned while clipboard publication was still blocked")
	case reqErr := <-errCh:
		t.Fatalf("/exec copy failed early: %v", reqErr)
	case <-time.After(120 * time.Millisecond):
	}

	if err := a.Screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlQ, "", tcell.ModCtrl)); err != nil {
		t.Fatal(err)
	}
	<-a.eventLoopDoneSignal()
	shutdownDone := make(chan struct{})
	go func() {
		stopServer()
		close(shutdownDone)
	}()
	// Wait until server.Shutdown has closed the listener and entered its active-connection wait.
	shutdownStarted := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, dialErr := net.DialTimeout("tcp", ln.Addr().String(), 50*time.Millisecond)
		if dialErr != nil {
			shutdownStarted = true
			break
		}
		_ = conn.Close()
		time.Sleep(5 * time.Millisecond)
	}
	if !shutdownStarted {
		t.Fatal("server listener remained open during shutdown")
	}
	close(releaseWrite)

	select {
	case reqErr := <-errCh:
		t.Fatalf("/exec copy failed: %v", reqErr)
	case resp := <-respCh:
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != "ok" {
			t.Fatalf("/exec copy = %d %q, want 200 ok", resp.StatusCode, string(body))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("/exec copy did not complete")
	}
	<-shutdownDone
	mu.Lock()
	got := external
	mu.Unlock()
	if got != "copied line\n" {
		t.Fatalf("external clipboard = %q, want %q", got, "copied line\n")
	}
}

func TestExecCopyUnblocksWhenSupersededByLaterCopy(t *testing.T) {
	writes := make(chan string, 4)
	restore := clipboard.SetSystemBackend(&clipboard.SystemBackend{
		Timeout: 2 * time.Second,
		Write: func(ctx context.Context, text string) error {
			writes <- text
			<-ctx.Done()
			return ctx.Err()
		},
	})
	defer restore()

	a, _ := openClipboardTestEditor(t, "line1\n")
	done := make(chan error, 1)
	go func() {
		done <- runExecAction(a, "copy", "")
	}()
	<-writes

	start := time.Now()
	if err := a.Screen.PostEvent(tcell.NewEventKey(tcell.KeyCtrlC, "", tcell.ModCtrl)); err != nil {
		t.Fatal(err)
	}
	<-writes

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runExecAction(copy) = %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("/exec copy remained blocked after a later Ctrl+C superseded it")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("/exec copy took %s after superseding copy", elapsed)
	}
}

func TestPluginClipboardWritesPublishBeforeReturning(t *testing.T) {
	var (
		mu       sync.Mutex
		external = "previous"
	)
	restore := clipboard.SetSystemBackend(&clipboard.SystemBackend{
		Timeout: time.Second,
		Write: func(ctx context.Context, text string) error {
			select {
			case <-time.After(50 * time.Millisecond):
				mu.Lock()
				external = text
				mu.Unlock()
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer restore()

	a, _ := openClipboardTestEditor(t, "from-editor\n")
	p := wiredInputTestPlugin(t, a)

	if err := runExecMain(a, func() error {
		p.ClipboardWrite("updated")
		mu.Lock()
		gotDirect := external
		mu.Unlock()
		if gotDirect != "updated" {
			t.Errorf("external after ClipboardWrite = %q, want %q", gotDirect, "updated")
		}
		if !p.ExecCommand("editor.copy") {
			t.Error("ExecCommand(editor.copy) returned false")
		}
		mu.Lock()
		gotCmd := external
		mu.Unlock()
		if gotCmd != "from-editor\n" {
			t.Errorf("external after ExecCommand(editor.copy) = %q, want %q", gotCmd, "from-editor\n")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
