package clipboard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func enableRealSystemClipboard(t *testing.T, initial string) {
	t.Helper()
	defaultStore.lifecycleMu.Lock()
	defaultStore.drain(0)
	defaultStore.mu.Lock()
	prev := defaultStore.storeState
	defaultStore.writeEpoch++
	newEpoch := defaultStore.writeEpoch
	defaultStore.storeState = storeState{useSystem: true, content: initial, cfg: defaultStoreConfig()}
	defaultStore.lastWriteDone = nil
	defaultStore.mu.Unlock()
	defaultStore.oscMu.Lock()
	defaultStore.oscEpoch = newEpoch
	defaultStore.oscSeq = 0
	defaultStore.oscMu.Unlock()
	defaultStore.mu.Lock()
	defaultStore.draining = false
	defaultStore.mu.Unlock()
	defaultStore.lifecycleMu.Unlock()

	t.Cleanup(func() {
		defaultStore.lifecycleMu.Lock()
		defaultStore.drain(0)
		defaultStore.mu.Lock()
		defaultStore.writeEpoch++
		restoreEpoch := defaultStore.writeEpoch
		defaultStore.storeState = prev
		defaultStore.lastWriteDone = nil
		defaultStore.mu.Unlock()
		defaultStore.oscMu.Lock()
		defaultStore.oscEpoch = restoreEpoch
		defaultStore.oscSeq = 0
		defaultStore.oscMu.Unlock()
		defaultStore.mu.Lock()
		defaultStore.draining = false
		defaultStore.mu.Unlock()
		defaultStore.lifecycleMu.Unlock()
	})
}

func TestSystemClipboardTimeout(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux clipboard command selection")
	}

	for _, tc := range []struct {
		name    string
		command string
		script  string
		copy    bool
	}{
		{"copy", "wl-copy", "cat > \"$0.text.tmp\" && mv \"$0.text.tmp\" \"$0.text\"\necho started > \"$0.pid\"\nexec sleep 5\n", true},
		{"list types", "wl-paste", "echo started > \"$0.pid\"\nprintf partial\nexec sleep 5\n", false},
		{"paste", "wl-paste", "if [ \"$1\" = --list-types ]; then echo text/plain; exit 0; fi\necho started > \"$0.pid\"\nprintf partial\nexec sleep 5\n", false},
		{"paste with inherited pipe", "wl-paste", "sleep 5 &\necho $! > \"$0.pid\"\nprintf partial\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.command)
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("WAYLAND_DISPLAY", "clipboard-test")
			t.Setenv("DISPLAY", "")
			enableRealSystemClipboard(t, "fallback")
			t.Cleanup(func() {
				if data, err := os.ReadFile(path + ".pid"); err == nil {
					if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
						if process, err := os.FindProcess(pid); err == nil {
							_ = process.Kill()
						}
					}
				}
			})

			start := time.Now()
			if tc.copy {
				Set("previous")
				Set("fallback")
				if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
					t.Errorf("Set blocked for %s, want non-blocking write", elapsed)
				}
				if got := Get(); got != "fallback" {
					t.Errorf("clipboard = %q, want local fallback", got)
				}
				done := WriteDone()
				if done == nil {
					t.Fatal("WriteDone() = nil for system copy")
				}
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Fatal("background copy helper did not time out within 3s")
				}
				if _, err := os.Stat(path + ".pid"); err != nil {
					t.Fatalf("clipboard helper did not start: %v", err)
				}
				gotText, err := os.ReadFile(path + ".text")
				if err != nil {
					t.Fatalf("reading helper stdin record: %v", err)
				}
				if string(gotText) != "fallback" {
					t.Fatalf("helper received %q, want %q", string(gotText), "fallback")
				}
				return
			}

			got := Get()
			if elapsed := time.Since(start); elapsed > 3*time.Second {
				t.Errorf("clipboard blocked for %s", elapsed)
			}
			if got != "fallback" {
				t.Errorf("clipboard = %q, want local fallback", got)
			}
			if _, err := os.Stat(path + ".pid"); err != nil {
				t.Fatalf("clipboard helper did not start: %v", err)
			}
		})
	}
}

func TestWaylandClipboardText(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux clipboard command selection")
	}

	for _, tc := range []struct {
		name     string
		offered  string
		mimeType string
		response string
		want     string
	}{
		{name: "PNG", offered: "image/png\n"},
		{name: "SVG", offered: "image/svg+xml\n"},
		{name: "UTF-8 plain text", offered: "text/html\nimage/png\ntext/plain\ntext/plain;charset=utf-8\n", mimeType: "text/plain;charset=utf-8", response: "café", want: "café"},
		{name: "plain text with parameters", offered: "text/html\ntext/plain; charset=utf-8\n", mimeType: "text/plain; charset=utf-8", response: "café", want: "café"},
		{name: "other text", offered: "text/csv\n", mimeType: "text/csv", response: "a,b", want: "a,b"},
		{name: "XWayland text", offered: "UTF8_STRING\n", mimeType: "UTF8_STRING", response: "café", want: "café"},
		{name: "empty", want: "fallback"},
		{name: "unavailable", offered: "unavailable", want: "fallback"},
		{name: "text read fails", offered: "text/plain\nimage/png\n", mimeType: "text/plain", response: "unavailable", want: "fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\n" +
				"if [ \"$1\" = --list-types ]; then\n" +
				"    [ \"$TTT_TEST_CLIPBOARD_TYPES\" = unavailable ] && exit 1\n" +
				"    printf '%s' \"$TTT_TEST_CLIPBOARD_TYPES\"\n" +
				"    exit 0\n" +
				"fi\n" +
				"if [ \"$1\" != --no-newline ] || [ \"$2\" != --type ] || [ \"$3\" != \"$TTT_TEST_CLIPBOARD_TYPE\" ] || [ -z \"$3\" ]; then\n" +
				"    printf 'unexpected paste request'\n" +
				"    exit 0\n" +
				"fi\n" +
				"[ \"$TTT_TEST_CLIPBOARD_RESPONSE\" = unavailable ] && exit 1\n" +
				"printf '%s' \"$TTT_TEST_CLIPBOARD_RESPONSE\"\n"
			if err := os.WriteFile(filepath.Join(dir, "wl-paste"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Setenv("WAYLAND_DISPLAY", "clipboard-test")
			t.Setenv("DISPLAY", "")
			t.Setenv("TTT_TEST_CLIPBOARD_TYPES", tc.offered)
			t.Setenv("TTT_TEST_CLIPBOARD_TYPE", tc.mimeType)
			t.Setenv("TTT_TEST_CLIPBOARD_RESPONSE", tc.response)
			enableRealSystemClipboard(t, "fallback")

			if got := Get(); got != tc.want {
				t.Fatalf("Get() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWrappedCopyHelperCancellationKillsChildAndPreservesSuccessfulDaemon(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux clipboard command selection")
	}

	t.Run("canceling wrapped helper kills publishing child", func(t *testing.T) {
		dir := t.TempDir()
		childPID := filepath.Join(dir, "child.pid")
		release := filepath.Join(dir, "release")
		published := filepath.Join(dir, "published")
		wlCopy := filepath.Join(dir, "wl-copy")
		script := "#!/bin/sh\n" +
			"sh -c 'echo $$ > \"" + childPID + "\"; while [ ! -f \"" + release + "\" ]; do sleep 0.01; done; printf one > \"" + published + "\"' &\n" +
			"wait\n"
		if err := os.WriteFile(wlCopy, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("WAYLAND_DISPLAY", "clipboard-test")
		t.Setenv("DISPLAY", "")
		enableRealSystemClipboard(t, "")
		t.Cleanup(func() {
			if data, err := os.ReadFile(childPID); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					if p, err := os.FindProcess(pid); err == nil {
						_ = p.Kill()
					}
				}
			}
		})

		Set("one")
		firstDone := WriteDone()
		var pid int
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(childPID); err == nil {
				if parsed, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					pid = parsed
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		if pid == 0 {
			t.Fatal("wrapped child did not record its PID")
		}

		if err := os.Remove(wlCopy); err != nil {
			t.Fatal(err)
		}
		Set("two")
		select {
		case <-firstDone:
		case <-time.After(2 * time.Second):
			t.Fatal("superseded wrapped copy did not finish")
		}
		goneDeadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(goneDeadline) && !processGone(pid) {
			time.Sleep(10 * time.Millisecond)
		}
		if !processGone(pid) {
			t.Fatalf("canceled wrapped helper child %d still exists", pid)
		}
		if err := os.WriteFile(release, []byte("go\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(published); err == nil {
			t.Fatal("canceled wrapped helper child still published")
		}
	})

	t.Run("successful copy preserves background selection daemon", func(t *testing.T) {
		dir := t.TempDir()
		daemonPID := filepath.Join(dir, "daemon.pid")
		probe := filepath.Join(dir, "probe")
		alive := filepath.Join(dir, "alive")
		wlCopy := filepath.Join(dir, "wl-copy")
		script := "#!/bin/sh\n" +
			"cat >/dev/null\n" +
			"sh -c 'while [ ! -f \"" + probe + "\" ]; do sleep 0.01; done; printf alive > \"" + alive + "\"' </dev/null >/dev/null 2>&1 &\n" +
			"echo $! > \"" + daemonPID + "\"\n"
		if err := os.WriteFile(wlCopy, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("WAYLAND_DISPLAY", "clipboard-test")
		t.Setenv("DISPLAY", "")
		enableRealSystemClipboard(t, "")
		t.Cleanup(func() {
			if data, err := os.ReadFile(daemonPID); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					if p, err := os.FindProcess(pid); err == nil {
						_ = p.Kill()
					}
				}
			}
		})

		SetSync("ok")
		if err := os.WriteFile(probe, []byte("ping\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(alive); err == nil && string(data) == "alive" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("selection daemon did not respond after successful copy")
	})

	t.Run("cancellation during exit-to-reap window preserves selection daemon", func(t *testing.T) {
		dir := t.TempDir()
		daemonPIDFile := filepath.Join(dir, "daemon.pid")
		probe := filepath.Join(dir, "probe")
		alive := filepath.Join(dir, "alive")
		wlCopy := filepath.Join(dir, "wl-copy")
		script := "#!/bin/sh\n" +
			"cat >/dev/null\n" +
			"sh -c 'while [ ! -f \"" + probe + "\" ]; do sleep 0.01; done; printf alive > \"" + alive + "\"' </dev/null >/dev/null 2>&1 &\n" +
			"echo $! > \"" + daemonPIDFile + "\"\n"
		if err := os.WriteFile(wlCopy, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c := exec.CommandContext(ctx, wlCopy)
		configureCommand(c)
		origCancel := c.Cancel
		cancelDone := make(chan struct{})
		c.Cancel = func() error {
			defer close(cancelDone)
			return origCancel()
		}
		c.WaitDelay = clipboardWaitDelay
		c.Stdin = strings.NewReader("published")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if data, err := os.ReadFile(daemonPIDFile); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					if p, err := os.FindProcess(pid); err == nil {
						_ = p.Kill()
					}
				}
			}
		})

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if processHasExited(c.Process.Pid) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !processHasExited(c.Process.Pid) {
			t.Fatal("launcher process did not exit before cancel")
		}

		cancel()
		select {
		case <-cancelDone:
		case <-time.After(time.Second):
			t.Fatal("configured c.Cancel did not run before Wait")
		}
		if err := c.Wait(); err != nil {
			t.Fatalf("Wait() after exit-to-reap cancel = %v, want nil", err)
		}

		if err := os.WriteFile(probe, []byte("ping\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		deadline = time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			if data, err := os.ReadFile(alive); err == nil && string(data) == "alive" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("selection daemon did not survive exit-to-reap cancellation")
	})
}
