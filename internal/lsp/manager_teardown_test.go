package lsp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/jsonrpc"
)

// TestManagerOversizedFrameTearsDownAndReapsServer: an oversized incoming
// frame stops the shared read loop (fail-closed), and the manager must then
// tear the client down — closing its pipes and reaping the still-running
// server process — and surface the size-limit reason instead of a bare
// "exited" error. The fake server blocks forever after sending the oversized
// header, so only teardown can reap it.
func TestManagerOversizedFrameTearsDownAndReapsServer(t *testing.T) {
	m := fakeServerManager(t, "oversized-frame")
	t.Cleanup(m.Shutdown)
	dir := t.TempDir()
	client, err := m.ClientForLanguage("fake", dir)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := client.callContext(context.Background(), "workspace/symbol", map[string]any{"query": "x"})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, jsonrpc.ErrClosed) {
			t.Fatalf("pending call err = %v, want ErrClosed from the fail-closed framing rejection", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("call did not return after the oversized frame")
	}
	select {
	case <-client.conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("read loop did not exit after the oversized frame")
	}
	if client.cmd == nil || client.cmd.ProcessState == nil {
		t.Fatal("server process was not reaped after the oversized frame (ProcessState nil)")
	}
	t.Logf("teardown: process reaped, processState=%v", client.cmd.ProcessState)
	if got := m.ReadyClient("fake", dir); got != nil {
		t.Fatal("manager still hands out the torn-down client")
	}
	_, err = m.ClientForLanguage("fake", dir)
	if err == nil {
		t.Fatal("restart after teardown unexpectedly succeeded without a fresh start")
	}
	t.Logf("teardown reason: %v", err)
	if !strings.Contains(err.Error(), "byte limit") && !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error %q does not surface the size-limit reason", err.Error())
	}
	if got := m.State("fake"); got != ServerFailed {
		t.Fatalf("state = %v, want ServerFailed", got)
	}
}
