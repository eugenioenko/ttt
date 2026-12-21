package lsp

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type clientLog struct {
	mu       sync.Mutex
	messages []string
}

func (l *clientLog) add(_, message string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.messages = append(l.messages, message)
}

func (l *clientLog) contains(want string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, message := range l.messages {
		if strings.Contains(message, want) {
			return true
		}
	}
	return false
}

func startFakeClient(t *testing.T, mode string, hooks ClientHooks) *Client {
	t.Helper()
	t.Setenv(fakeServerEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient([]string{exe}, t.TempDir(), hooks)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func waitFor(t *testing.T, what string, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestUnexpectedCloseKillsAndReapsServer(t *testing.T) {
	exited := make(chan struct{}, 1)
	client := startFakeClient(t, "garbage-and-hang", ClientHooks{
		OnExit: func() { exited <- struct{}{} },
	})

	waitFor(t, "unexpected exit", exited)
	waitFor(t, "server process to be killed and reaped", client.waitDone)
}

func TestUnexpectedCloseLogsFinalStderr(t *testing.T) {
	logs := &clientLog{}
	exited := make(chan struct{}, 1)
	client := startFakeClient(t, "stderr-and-exit", ClientHooks{
		OnLog:  logs.add,
		OnExit: func() { exited <- struct{}{} },
	})

	waitFor(t, "unexpected exit", exited)

	deadline := time.Now().Add(5 * time.Second)
	for !logs.contains("final stderr marker") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !logs.contains("final stderr marker") {
		t.Fatal("server's final stderr line was not logged")
	}
	waitFor(t, "server process to be reaped", client.waitDone)
}

func TestNormalShutdownDoesNotReportUnexpectedExit(t *testing.T) {
	logs := &clientLog{}
	exited := make(chan struct{}, 1)
	client := startFakeClient(t, "ok", ClientHooks{
		OnLog:  logs.add,
		OnExit: func() { exited <- struct{}{} },
	})

	if err := client.Shutdown(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
		t.Fatal("normal shutdown reported an unexpected exit")
	default:
	}
	if logs.contains("server exited unexpectedly") {
		t.Fatal("normal shutdown logged an unexpected exit")
	}
	select {
	case <-client.waitDone:
	default:
		t.Fatal("normal shutdown did not reap the server process")
	}
}
