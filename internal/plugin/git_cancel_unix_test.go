//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package plugin

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestCancelRemoteGitAllowsCleanupAndStopsStubbornHelper(t *testing.T) {
	const helperAddr = "TTT_TEST_GIT_HELPER_ADDR"
	if addr := os.Getenv(helperAddr); addr != "" {
		signal.Ignore(syscall.SIGTERM)
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	dir := t.TempDir()
	script := "#!/bin/sh\ntrap ': > \"$TTT_TEST_GIT_CLEANED\"; exit 0' TERM\n\"$TTT_TEST_BINARY\" -test.run=^TestCancelRemoteGitAllowsCleanupAndStopsStubbornHelper$ &\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TTT_TEST_BINARY", binary)
	cleaned := filepath.Join(dir, "cleaned")
	t.Setenv("TTT_TEST_GIT_CLEANED", cleaned)
	t.Setenv(helperAddr, listener.Addr().String())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := remoteGitOutput(ctx, "fetch")
		done <- err
	}()
	_ = listener.SetDeadline(time.Now().Add(5 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled transfer returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Git did not finish after cancellation")
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatal("Git did not run its TERM cleanup", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("helper still connected after cancellation: %v", err)
	}
}
