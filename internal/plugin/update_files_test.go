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
	revParseCheckout = func(string) ([]byte, []byte, error) {
		return nil, []byte("fatal: detected dubious ownership in repository at 'plugin'\n"), errors.New("exit status 128")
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

func TestIsGitCheckoutIgnoresStderrTrace(t *testing.T) {
	origin := makeUpstreamPlugin(t, "", "1.0.0")
	parent := t.TempDir()
	clone := filepath.Join(parent, "clone")
	fetchGitRun(t, parent, "clone", "-q", origin, clone)

	orig := revParseCheckout
	t.Cleanup(func() { revParseCheckout = orig })
	revParseCheckout = func(string) ([]byte, []byte, error) {
		return []byte("true\n\n"), []byte("trace: built-in: git rev-parse\n"), nil
	}
	checkout, err := isGitCheckout(clone)
	if err != nil || !checkout {
		t.Fatalf("isGitCheckout = %v, %v; want true, nil", checkout, err)
	}
}

// A .git directory the process cannot search makes the HEAD stat fail with
// permission denied while rev-parse only says "not a git repository". That
// must surface as an error, not a plain copy Fetch would replace.
func TestIsGitCheckoutUnreadableGitDirIsAnError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission bits do not restrict this process")
	}
	origin := makeUpstreamPlugin(t, "", "1.0.0")
	parent := t.TempDir()
	clone := filepath.Join(parent, "clone")
	fetchGitRun(t, parent, "clone", "-q", origin, clone)

	gitDir := filepath.Join(clone, ".git")
	if err := os.Chmod(gitDir, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(gitDir, 0o755) }()
	checkout, err := isGitCheckout(clone)
	if checkout {
		t.Error("checkout = true with an unreadable .git, want false")
	}
	if err == nil || !strings.Contains(err.Error(), "git HEAD") {
		t.Fatalf("error = %v, want git HEAD stat failure", err)
	}
}

func TestCopyDirPreservesModesAndSymlinks(t *testing.T) {
	parent := t.TempDir()
	src := filepath.Join(parent, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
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
		// Targets outside the copied subtree (siblings of src).
		if err := os.WriteFile(filepath.Join(parent, "outside.txt"), []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(parent, "outside-dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(parent, "outside-dir", "nested.txt"), []byte("nested"), 0o644); err != nil {
			t.Fatal(err)
		}
		for link, target := range map[string]string{
			"tools":     "bin",
			"alias.txt": "plain.txt",
			"ext.txt":   "../outside.txt",
			"extdir":    "../outside-dir",
		} {
			if err := os.Symlink(target, filepath.Join(src, link)); err != nil {
				t.Fatal(err)
			}
		}
	}

	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyDir(parent, src, dst); err != nil {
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
	// Links pointing outside the subtree are materialized: a preserved link
	// would dangle at the destination (e.g. a subdir plugin manifest linked
	// to a sibling file in the repository).
	if info, err := os.Lstat(filepath.Join(dst, "ext.txt")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("ext.txt should be a regular file after copy: %v, %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "ext.txt")); err != nil || string(data) != "outside" {
		t.Errorf("ext.txt = %q, %v; want outside", data, err)
	}
	if info, err := os.Lstat(filepath.Join(dst, "extdir")); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Errorf("extdir should be a real directory after copy: %v, %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "extdir", "nested.txt")); err != nil || string(data) != "nested" {
		t.Errorf("extdir/nested.txt = %q, %v; want nested", data, err)
	}
}

// p/plugin.ttt.json -> ../shared/manifest.json -> ../p/manifest.json ends
// inside the subtree, but preserving the text would dangle at the
// destination because shared/ is not installed. It must be materialized.
func TestCopyDirIndirectLinkThroughUninstalledDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink fixtures are exercised on unix")
	}
	clone := t.TempDir()
	subtree := filepath.Join(clone, "p")
	shared := filepath.Join(clone, "shared")
	for _, dir := range []string{subtree, shared} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(subtree, "manifest.json"), []byte("real manifest"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "p", "manifest.json"), filepath.Join(shared, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "shared", "manifest.json"), filepath.Join(subtree, "plugin.ttt.json")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyDir(clone, subtree, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(dst, "plugin.ttt.json"))
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("plugin.ttt.json should be a regular file after copy: %v, %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(dst, "plugin.ttt.json")); err != nil || string(data) != "real manifest" {
		t.Errorf("plugin.ttt.json = %q, %v; want real manifest", data, err)
	}
}

// A tracked link pointing at a host path outside the clone must fail the
// copy instead of importing host files into the plugin directory.
func TestCopyDirRejectsLinkOutsideClone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink fixtures are exercised on unix")
	}
	clone := t.TempDir()
	subtree := filepath.Join(clone, "p")
	if err := os.Mkdir(subtree, 0o755); err != nil {
		t.Fatal(err)
	}
	host := t.TempDir()
	if err := os.WriteFile(filepath.Join(host, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host, filepath.Join(subtree, "private")); err != nil {
		t.Fatal(err)
	}

	err := copyDir(clone, subtree, filepath.Join(t.TempDir(), "copy"))
	if err == nil || !strings.Contains(err.Error(), "outside the clone") {
		t.Fatalf("copyDir error = %v, want outside-the-clone rejection", err)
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
				return copyDir(src, src, next)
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
