//go:build !windows

package app

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

// macOS limits socket paths to 104 bytes, which t.TempDir can exceed.
func setupForwardTest(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "tttf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	t.Setenv(forwardSocketEnv, "")
	saved := config.OverrideConfigDir
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = saved })
	if err := os.Mkdir(forwardDirectory(), 0700); err != nil {
		t.Fatal(err)
	}
}

func fakeForwardReceiver(t *testing.T, start time.Time, result any, reply error) string {
	t.Helper()
	path := filepath.Join(forwardDirectory(), forwardSocketName(start, os.Getpid()))
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			jsonrpc.NewConn(conn, conn, jsonrpc.Options{
				OnClose:   func(error) { _ = conn.Close() },
				OnRequest: func(string, json.RawMessage) (any, error) { return result, reply },
			})
		}
	}()
	return path
}

func TestForwardSocketNameLengthAndOrder(t *testing.T) {
	t.Setenv("TMPDIR", "/"+strings.Repeat("t", 59))
	var previous string
	for _, start := range []int64{35, 36, 2176782335, 2176782336, 1793050000000, 1793050000001} {
		name := forwardSocketName(time.UnixMilli(start), 2147483647)
		if path := filepath.Join(forwardDirectory(), name); len(path) > 100 {
			t.Errorf("socket path is %d bytes, want at most 100: %s", len(path), path)
		}
		if name <= previous {
			t.Errorf("newer socket %q does not sort after %q", name, previous)
		}
		previous = name
	}
}

func TestForwardTargetsRoundTrip(t *testing.T) {
	setupForwardTest(t)
	a := newListenTestApp(t)
	if err := runExecMain(a, func() error { a.Root.SetFocus(a.Search); return nil }); err != nil {
		t.Fatal(err)
	}
	defer StartForward(a)()
	fakeForwardReceiver(t, time.Now().Add(time.Second), nil, errors.New("newer editor must not receive these files"))
	t.Setenv(forwardSocketEnv, a.forwardSocket)

	dir := t.TempDir()
	first := filepath.Join(dir, "first-\xff.txt")
	second := filepath.Join(dir, "second.txt")
	if err := os.WriteFile(second, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", filepath.Join(os.TempDir(), "missing"))
	if pid, err := ForwardTargets([]FileTarget{{Path: first}, {Path: second, Line: 3, Col: 2}}, nil); err != nil || pid != os.Getpid() {
		t.Fatalf("ForwardTargets = (%d, %v), want pid %d", pid, err, os.Getpid())
	}
	if err := runExecMain(a, func() error {
		if paths := a.EditorGroup.OpenFilePaths(); !slices.Contains(paths, first) || !slices.Contains(paths, second) {
			t.Errorf("open paths = %v, want both forwarded files", paths)
		}
		if cursor := a.EditorGroup.Editor.Cursor; cursor.Line != 2 || cursor.Col != 1 {
			t.Errorf("cursor = %v, want line 2 col 1", cursor)
		}
		if a.Root.Focused != a.Search {
			t.Error("forwarding moved focus with editor.focusOnOpen off")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRunEventLoopStartsForwardAfterStartupWork(t *testing.T) {
	setupForwardTest(t)
	a := prepareListenTestApp(t)
	startupPath := filepath.Join(t.TempDir(), "startup.txt")
	if err := os.WriteFile(startupPath, []byte("first\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.EditorGroup.OpenFile(startupPath); err != nil {
		t.Fatal(err)
	}
	a.PendingFileTargets = []FileTarget{{Path: startupPath, Line: 2, Col: 3}}
	forwardStarted := make(chan struct{})
	var stopForward func()
	startListenTestEventLoop(t, a, func() {
		if len(a.PendingFileTargets) != 0 {
			t.Errorf("pending file targets = %v, want startup targets applied before forwarding starts", a.PendingFileTargets)
		}
		if !slices.Contains(a.EditorGroup.OpenFilePaths(), startupPath) {
			t.Errorf("startup file %q was not open before forwarding started", startupPath)
		}
		if cursor := a.EditorGroup.Editor.Cursor; cursor.Line != 1 || cursor.Col != 2 {
			t.Errorf("startup cursor = %v, want line 1 col 2 before forwarding starts", cursor)
		}
		stopForward = StartForward(a)
		close(forwardStarted)
	})
	select {
	case <-forwardStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("event loop did not finish startup")
	}
	t.Cleanup(func() {
		if stopForward != nil {
			stopForward()
		}
	})

	forwardedPath := filepath.Join(t.TempDir(), "forwarded.txt")
	if err := os.WriteFile(forwardedPath, []byte("forwarded"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ForwardTargets([]FileTarget{{Path: forwardedPath}}, nil); err != nil {
		t.Fatalf("ForwardTargets() after startup = %v", err)
	}
	if err := runExecMain(a, func() error {
		if !slices.Contains(a.EditorGroup.OpenFilePaths(), forwardedPath) {
			t.Errorf("forwarded file %q was not opened", forwardedPath)
		}
		return nil
	}); err != nil {
		t.Fatalf("checking forwarded file = %v", err)
	}
}

func TestForwardTargetsSilentReceiver(t *testing.T) {
	setupForwardTest(t)
	saved := forwardCallTimeout
	forwardCallTimeout = 50 * time.Millisecond
	t.Cleanup(func() { forwardCallTimeout = saved })
	ln, err := net.Listen("unix", filepath.Join(forwardDirectory(), forwardSocketName(time.Now(), os.Getpid())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	fakeForwardReceiver(t, time.Now().Add(time.Second), nil, errors.New("newer editor must not receive these files"))
	t.Setenv(forwardSocketEnv, ln.Addr().String())
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	result := make(chan error, 1)
	targets := make([]FileTarget, 1400)
	for i := range targets {
		targets[i].Path = strings.Repeat("x", 500)
	}
	go func() {
		_, err := ForwardTargets(targets, nil)
		result <- err
	}()
	select {
	case conn := <-accepted:
		t.Cleanup(func() { _ = conn.Close() })
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not accept the connection")
	}
	select {
	case err := <-result:
		if err == nil || err.Error() != "the running editor did not respond" || errors.Is(err, ErrForwardUnavailable) {
			t.Fatalf("ForwardTargets = %v, want non-fallback timeout error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ForwardTargets blocked on a connected silent receiver past the call deadline")
	}
}

func TestForwardTargetsPartialFailure(t *testing.T) {
	a := newListenTestApp(t)

	dir := t.TempDir()
	good := filepath.Join(dir, "good.txt")
	if err := os.WriteFile(good, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad")
	if err := os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	err := runExecMain(a, func() error {
		return a.openForwarded([]FileTarget{{Path: bad}, {Path: good}, {Path: bad, Line: 3, Col: 2}}, nil)
	})
	if err == nil || !strings.Contains(err.Error(), bad) {
		t.Fatalf("forward error = %v, want failed path %s", err, bad)
	}
	if err := runExecMain(a, func() error {
		if paths := a.EditorGroup.OpenFilePaths(); !slices.Contains(paths, good) || slices.Contains(paths, bad) {
			t.Errorf("open paths = %v, want only %s", paths, good)
		}
		if cursor := a.EditorGroup.Editor.Cursor; cursor.Line != 0 || cursor.Col != 0 {
			t.Errorf("rejected target moved cursor to %v", cursor)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestForwardTargetsReceiverChoice(t *testing.T) {
	for _, tc := range []struct {
		name      string
		preferred string
		want      string
		moveTemp  bool
	}{
		{"newest wins by one millisecond", "", "newer", false},
		{"parent wins over newer editor", "parent", "older", false},
		{"parent survives TMPDIR change", "parent", "older", true},
		{"missing parent falls back", "missing", "newer", true},
		{"stale parent falls back", "stale", "newer", true},
		{"other config is not selected", "other", "newer", true},
		{"unsafe parent directory is rejected", "unsafe", "newer", true},
		{"symlink parent directory is rejected", "symlink", "newer", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupForwardTest(t)
			parent := fakeForwardReceiver(t, time.UnixMilli(1793050000000), nil, errors.New("older"))
			if tc.moveTemp {
				t.Setenv("TMPDIR", filepath.Join(os.TempDir(), "child"))
				if err := os.MkdirAll(forwardDirectory(), 0700); err != nil {
					t.Fatal(err)
				}
			}
			fakeForwardReceiver(t, time.UnixMilli(1793050000001), nil, errors.New("newer"))
			paths := map[string]string{"parent": parent, "missing": filepath.Join(filepath.Dir(parent), forwardSocketName(time.UnixMilli(0), os.Getpid()))}
			switch tc.preferred {
			case "other":
				saved := config.OverrideConfigDir
				config.OverrideConfigDir = t.TempDir()
				paths["other"] = fakeForwardReceiver(t, time.UnixMilli(1793050000002), nil, errors.New("other"))
				config.OverrideConfigDir = saved
			case "stale":
				path := filepath.Join(filepath.Dir(parent), forwardSocketName(time.UnixMilli(1793049999999), os.Getpid()))
				ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
				if err != nil {
					t.Fatal(err)
				}
				ln.SetUnlinkOnClose(false)
				requireNoError(t, ln.Close())
				paths["stale"] = path
			case "unsafe":
				if err := os.Chmod(filepath.Dir(parent), 0777); err != nil {
					t.Fatal(err)
				}
				paths["unsafe"] = parent
			case "symlink":
				link := filepath.Join(os.TempDir(), "link")
				if err := os.Symlink(filepath.Dir(parent), link); err != nil {
					t.Fatal(err)
				}
				paths["symlink"] = filepath.Join(link, filepath.Base(parent))
			}
			t.Setenv(forwardSocketEnv, paths[tc.preferred])
			if _, err := ForwardTargets([]FileTarget{{Path: filepath.Join(t.TempDir(), "file.txt")}}, nil); err == nil || err.Error() != tc.want {
				t.Fatalf("ForwardTargets = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestForwardTargetsReceiverResult(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result any
		pid    int
	}{
		{"pid", os.Getpid(), os.Getpid()},
		{"legacy null", nil, 0},
		{"object", map[string]int{"pid": os.Getpid()}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupForwardTest(t)
			parent := fakeForwardReceiver(t, time.UnixMilli(1), tc.result, nil)
			fakeForwardReceiver(t, time.UnixMilli(2), nil, errors.New("must not retry a successful request"))
			t.Setenv(forwardSocketEnv, parent)
			if pid, err := ForwardTargets([]FileTarget{{Path: filepath.Join(t.TempDir(), "file.txt")}}, nil); err != nil || pid != tc.pid {
				t.Fatalf("ForwardTargets = (%d, %v), want (%d, nil)", pid, err, tc.pid)
			}
		})
	}
}

func TestForwardTargetsLeftoverSockets(t *testing.T) {
	setupForwardTest(t)
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i, pid := range []int{dead.Process.Pid, os.Getpid()} {
		path := filepath.Join(forwardDirectory(), forwardSocketName(time.UnixMilli(int64(i)), pid))
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		requireNoError(t, ln.Close())
		paths = append(paths, path)
	}
	t.Setenv(forwardSocketEnv, paths[0])
	if _, err := ForwardTargets([]FileTarget{{Path: filepath.Join(t.TempDir(), "file.txt")}}, nil); !errors.Is(err, ErrForwardUnavailable) {
		t.Fatalf("no live receiver: %v", err)
	}
	if _, err := os.Lstat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dead-pid socket was not removed: %v", err)
	}
	if _, err := os.Lstat(paths[1]); err != nil {
		t.Errorf("live-pid socket was removed: %v", err)
	}
}

func TestForwardUnsafeDirectory(t *testing.T) {
	setupForwardTest(t)
	a := prepareListenTestApp(t)
	if err := os.Chmod(forwardDirectory(), 0777); err != nil {
		t.Fatal(err)
	}
	defer StartForward(a)()
	if _, err := ForwardTargets([]FileTarget{{Path: filepath.Join(t.TempDir(), "file.txt")}}, nil); !errors.Is(err, ErrForwardUnavailable) {
		t.Fatalf("unsafe directory: %v", err)
	}
	if !strings.Contains(a.Status.Notification, "unsafe forwarding directory") {
		t.Fatalf("missing status notice: %q", a.Status.Notification)
	}
	if entries, err := os.ReadDir(forwardDirectory()); err != nil || len(entries) != 0 {
		t.Fatalf("listened in unsafe directory: %v, %v", entries, err)
	}
}
