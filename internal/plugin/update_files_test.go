package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestIsGitCheckout(t *testing.T) {
	origin := makeUpstreamPlugin(t, "", "1.0.0")
	parent := t.TempDir()
	clone := filepath.Join(parent, "clone")
	worktree := filepath.Join(parent, "worktree")
	fetchGitRun(t, parent, "clone", "-q", origin, clone)
	fetchGitRun(t, clone, "worktree", "add", "-q", "-b", "linked", worktree)
	fetchGitRun(t, clone, "-c", "protocol.file.allow=always", "submodule", "add", origin, "submodule")

	plain := filepath.Join(clone, "plain")
	empty := filepath.Join(clone, "empty")
	invalid := filepath.Join(clone, "invalid")
	for _, dir := range []string{plain, filepath.Join(empty, ".git"), invalid} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(invalid, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir  string
		want bool
	}{
		{plain, false},
		{empty, false},
		{invalid, false},
		{clone, true},
		{worktree, true},
		{filepath.Join(clone, "submodule"), true},
		{filepath.Join(parent, "missing"), false},
	} {
		got, err := isGitCheckout(tc.dir)
		if err != nil || got != tc.want {
			t.Errorf("isGitCheckout(%q) = %v, %v; want %v, nil", tc.dir, got, err, tc.want)
		}
	}
}

// stubOwnershipRefusal makes the rev-parse probe fail the way git refuses a
// repository owned by someone else. Real ownership cannot be staged portably
// in a test, and GIT_TEST_ASSUME_DIFFERENT_OWNER is not honored by every git.
func stubOwnershipRefusal(t *testing.T) {
	t.Helper()
	orig := revParseCheckout
	t.Cleanup(func() { revParseCheckout = orig })
	revParseCheckout = func(string) ([]byte, error) {
		return []byte("fatal: detected dubious ownership in repository at 'plugin'\n"), errors.New("exit status 128")
	}
}

func TestIsGitCheckoutOwnershipRefusalIsAnError(t *testing.T) {
	origin := makeUpstreamPlugin(t, "", "1.0.0")
	parent := t.TempDir()
	clone := filepath.Join(parent, "clone")
	fetchGitRun(t, parent, "clone", "-q", origin, clone)

	stubOwnershipRefusal(t)
	checkout, err := isGitCheckout(clone)
	if checkout {
		t.Error("checkout = true under an ownership refusal, want false")
	}
	if err == nil || !strings.Contains(err.Error(), "dubious ownership") {
		t.Fatalf("error = %v, want dubious ownership refusal", err)
	}
}

func TestCopyDirPreservesModesAndSymlinks(t *testing.T) {
	src := t.TempDir()
	write := func(name, text string, perm os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), perm); err != nil {
			t.Fatal(err)
		}
	}
	write("plain.txt", "plain", 0o644)
	write("helper.sh", "#!/bin/sh\n", 0o755)
	if err := os.Mkdir(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join("bin", "data.txt"), "data", 0o644)
	if runtime.GOOS != "windows" {
		if err := os.Symlink("bin", filepath.Join(src, "tools")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("plain.txt", filepath.Join(src, "alias.txt")); err != nil {
			t.Fatal(err)
		}
	}

	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "bin", "data.txt")); err != nil || string(data) != "data" {
		t.Errorf("bin/data.txt = %q, %v", data, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if info, err := os.Stat(filepath.Join(dst, "helper.sh")); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("helper.sh is not executable after copy: %v", err)
	}
	for _, link := range []string{"tools", "alias.txt"} {
		info, err := os.Lstat(filepath.Join(dst, link))
		if err != nil {
			t.Fatalf("lstat %s: %v", link, err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is not a symbolic link after copy", link)
		}
	}
	if target, err := os.Readlink(filepath.Join(dst, "tools")); err != nil || target != "bin" {
		t.Errorf("tools -> %q, %v; want bin", target, err)
	}
}

func TestReplacePluginDirectory(t *testing.T) {
	for _, mode := range []string{"success", "copy-failure", "backup-failure", "replace-failure", "rollback-failure"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			dst := writePluginDir(t, parent, "p")
			src := writePluginDir(t, t.TempDir(), "p")
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dst, "main.ttt.lua"), "old code")
			write(filepath.Join(dst, "obsolete.lua"), "old only")
			write(filepath.Join(src, "main.ttt.lua"), "new code")
			write(filepath.Join(src, "added.lua"), "new only")
			if mode == "copy-failure" {
				src = filepath.Join(src, "main.ttt.lua")
			}
			injected := errors.New("rename failed")
			calls := 0
			backup := ""
			rename := func(from, to string) error {
				calls++
				if calls == 1 {
					backup = to
				}
				if (mode == "backup-failure" && calls == 1) || ((mode == "replace-failure" || mode == "rollback-failure") && calls == 2) || (mode == "rollback-failure" && calls == 3) {
					return injected
				}
				return os.Rename(from, to)
			}
			err := replacePluginDirectoryWithRename(dst, func(next string) error {
				return copyDir(src, next)
			}, rename)
			if mode == "success" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("failed update reported success")
			}
			if strings.Contains(mode, "failure") && mode != "copy-failure" && !errors.Is(err, injected) {
				t.Fatalf("error = %v, want rename failure", err)
			}
			check := func(dir, name, want string) {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(data) != want {
					t.Fatalf("%s/%s = %q, error %v, want %q", dir, name, data, err, want)
				}
			}
			switch mode {
			case "success":
				check(dst, "main.ttt.lua", "new code")
				check(dst, "added.lua", "new only")
				if _, err := os.Stat(filepath.Join(dst, "obsolete.lua")); !os.IsNotExist(err) {
					t.Fatalf("obsolete file remains: %v", err)
				}
			case "rollback-failure":
				check(backup, "main.ttt.lua", "old code")
				check(backup, "obsolete.lua", "old only")
				if !strings.Contains(err.Error(), backup) {
					t.Fatalf("error omits recovery path: %v", err)
				}
			default:
				check(dst, "main.ttt.lua", "old code")
				check(dst, "obsolete.lua", "old only")
				if _, err := os.Stat(filepath.Join(dst, "added.lua")); !os.IsNotExist(err) {
					t.Fatalf("failed update mixed new files into installation: %v", err)
				}
			}
			if mode != "rollback-failure" {
				entries, err := os.ReadDir(parent)
				if err != nil || len(entries) != 1 || entries[0].Name() != "p" {
					t.Fatalf("staging files remain: %v, error %v", entries, err)
				}
			}
		})
	}
}
