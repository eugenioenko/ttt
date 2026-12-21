//go:build !windows

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/dap"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func TestRunDebugTerminalKeepsOutputAfterExit(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	sim := term.NewSimScreen()
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	run := &debugRun{
		ctx:    t.Context(),
		folder: t.TempDir(),
	}
	a.debugger.run = run

	pid, err := a.runDebugTerminal(t.Context(), run, run, dap.TerminalRequest{
		Title: "debug-out",
		Cwd:   run.folder,
		Args:  []string{"/bin/sh", "-c", "printf 'debug-exit-output\\n'"},
	}, func(fn func()) { fn() })
	if err != nil {
		t.Fatalf("runDebugTerminal: %v", err)
	}
	if pid <= 0 {
		t.Fatalf("pid = %d, want > 0", pid)
	}
	if len(run.terminalIDs) != 1 {
		t.Fatalf("terminalIDs = %v, want 1 entry", run.terminalIDs)
	}
	id := run.terminalIDs[0]
	tab := a.terminalByID(id)
	if tab == nil {
		t.Fatal("debug terminal not registered")
	}
	t.Cleanup(func() { a.CloseTerminal(id) })

	waitForTerminalOutput(t, tab.Term, "debug-exit-output")

	deadline := time.Now().Add(3 * time.Second)
	for !tab.Term.Exited() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !tab.Term.Exited() {
		t.Fatal("debug terminal process did not exit")
	}

	// Drain any interrupt events posted by OnExit and verify none of them ask
	// the event loop to close this terminal tab.
	drainDeadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(drainDeadline) {
		select {
		case ev := <-sim.EventQ():
			if ie, ok := ev.(*tcell.EventInterrupt); ok {
				if closedID, ok := ie.Data().(string); ok && closedID == id {
					t.Fatalf("OnExit posted close interrupt for debug terminal %q", id)
				}
			}
		case <-time.After(20 * time.Millisecond):
		}
	}

	a.closeDebugTerminals(run)
	if got := a.terminalByID(id); got == nil || !strings.Contains(got.Term.ScreenText(), "debug-exit-output") {
		t.Fatal("debug terminal output was not retained after exit")
	}
}

func TestRevealDebugLocationMovesFocusFromDebugTerminalToEditor(t *testing.T) {
	a := spawnTestApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte("package main\nfunc main() {\n\tprintln(1)\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	run := &debugRun{
		ctx:    t.Context(),
		folder: dir,
	}
	a.debugger.run = run

	_, err := a.runDebugTerminal(context.Background(), run, run, dap.TerminalRequest{
		Title: "debug-focus",
		Cwd:   dir,
		Args:  []string{"/bin/cat"},
	}, func(fn func()) { fn() })
	if err != nil {
		t.Fatalf("runDebugTerminal: %v", err)
	}
	debugID := run.terminalIDs[0]
	t.Cleanup(func() { a.CloseTerminal(debugID) })

	// Launching in the integrated terminal focuses TerminalPanel.
	if a.Root.Focused != a.TerminalPanel {
		t.Fatalf("focus after launch = %T, want TerminalPanel", a.Root.Focused)
	}

	// Stopping at a breakpoint should return focus to the editor so F5/F10/F11
	// control the debugger instead of being sent to the program's stdin.
	a.revealDebugLocation(file, 3)
	if a.Root.Focused != a.EditorGroup {
		t.Fatalf("focus after revealDebugLocation from debug terminal = %T, want EditorGroup", a.Root.Focused)
	}

	// A user-owned non-debug terminal should keep focus when revealDebugLocation runs.
	userID, err := a.SpawnTerminalSpec(TerminalSpec{Shell: "/bin/cat", Cwd: dir, Label: "user"})
	if err != nil {
		t.Fatalf("SpawnTerminalSpec: %v", err)
	}
	t.Cleanup(func() { a.CloseTerminal(userID) })
	if a.Root.Focused != a.TerminalPanel {
		t.Fatalf("focus after user terminal = %T, want TerminalPanel", a.Root.Focused)
	}
	a.revealDebugLocation(file, 3)
	if a.Root.Focused != a.TerminalPanel {
		t.Fatalf("focus after revealDebugLocation from user terminal = %T, want TerminalPanel", a.Root.Focused)
	}
}
