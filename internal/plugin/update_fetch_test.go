package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fetchGitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// makeUpstreamPlugin builds a one-commit git repository holding plugin "p"
// at the given version, at the repository root or under a subdirectory.
func makeUpstreamPlugin(t *testing.T, subdir, version string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	fetchGitRun(t, repo, "init", "-q")
	pluginDir := repo
	if subdir != "" {
		pluginDir = filepath.Join(repo, subdir)
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	manifest := `{"name":"p","version":"` + version + `","entry":"main.ttt.lua"}`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.ttt.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "main.ttt.lua"), []byte("-- noop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fetchGitRun(t, repo, "add", ".")
	fetchGitRun(t, repo, "commit", "-q", "-m", version)
	return repo
}

// A plugin copied into the plugins directory by hand has no repository
// recorded and is not a git checkout, so there is nothing to pull from:
// Fetch must say so instead of reporting git's "not a git repository".
func TestFetchUpdatePlainCopyWithoutRepoFailsWithGuidance(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	dir := writePluginDir(t, pluginsDir, "p")
	m.registry.AddOrUpdate("p", "", "", "", "1.0.0", PermissionSet{})

	err := m.PrepareUpdate("p").Fetch()
	if err == nil {
		t.Fatal("update of a sourceless plain copy succeeded")
	}
	if !strings.Contains(err.Error(), "was not installed from a repository") {
		t.Fatalf("error = %q, want guidance about the missing repository", err)
	}
	if strings.Contains(err.Error(), "git pull failed") {
		t.Fatalf("error = %q, want no raw git pull failure", err)
	}
	manifest, loadErr := LoadManifest(dir)
	if loadErr != nil || manifest.Version != "1.0.0" {
		t.Errorf("installed copy changed after failed update: %v, %q", loadErr, manifest.Version)
	}
}

// A plain copy whose repository is recorded (but without a subdirectory)
// updates by cloning and replacing, like a subdirectory plugin, instead of
// running git pull in a directory that is not a checkout.
func TestFetchUpdatePlainCopyWithRepoClonesAndReplaces(t *testing.T) {
	upstream := makeUpstreamPlugin(t, "", "2.0.0")
	if err := os.Mkdir(filepath.Join(upstream, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	const script = "bin/helper.sh"
	if err := os.WriteFile(filepath.Join(upstream, script), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("bin", filepath.Join(upstream, "tools")); err != nil {
			t.Fatal(err)
		}
	}
	fetchGitRun(t, upstream, "add", ".")
	fetchGitRun(t, upstream, "update-index", "--chmod=+x", script)
	fetchGitRun(t, upstream, "commit", "-q", "-m", "add tools")

	m, pluginsDir := newTestManager(t)
	dir := writePluginDir(t, pluginsDir, "p")
	m.registry.AddOrUpdate("p", "", upstream, "", "1.0.0", PermissionSet{})

	u := m.PrepareUpdate("p")
	if err := u.Fetch(); err != nil {
		t.Fatal(err)
	}
	if u.manifest.Version != "2.0.0" {
		t.Errorf("manifest version = %q, want 2.0.0", u.manifest.Version)
	}
	manifest, err := LoadManifest(dir)
	if err != nil || manifest.Version != "2.0.0" {
		t.Errorf("installed manifest = %v, %q, want version 2.0.0", err, manifest.Version)
	}
	if checkout, err := isGitCheckout(dir); err != nil || !checkout {
		t.Fatalf("replaced installation should be a git checkout for the next update: %v, %v", checkout, err)
	}
	if status := fetchGitRun(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("checkout is dirty after replacement:\n%s", status)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, script))
		if err != nil || info.Mode()&0o100 == 0 {
			t.Errorf("helper script is not executable: %v", err)
		}
		info, err = os.Lstat(filepath.Join(dir, "tools"))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("tools is not a symbolic link: %v", err)
		}
	}

	// Modify the tracked executable upstream so a dirty copy can block the pull.
	if err := os.WriteFile(filepath.Join(upstream, script), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fetchGitRun(t, upstream, "add", script)
	fetchGitRun(t, upstream, "update-index", "--chmod=+x", script)
	fetchGitRun(t, upstream, "commit", "-q", "-m", "update helper")
	if err := m.PrepareUpdate("p").Fetch(); err != nil {
		t.Fatal(err)
	}
	if got, want := fetchGitRun(t, dir, "rev-parse", "HEAD"), fetchGitRun(t, upstream, "rev-parse", "HEAD"); got != want {
		t.Errorf("checkout HEAD after pull = %s, want %s", strings.TrimSpace(got), strings.TrimSpace(want))
	}
}

// The subdirectory path keeps updating by clone-and-replace.
func TestFetchUpdateSubdirPluginClonesAndReplaces(t *testing.T) {
	upstream := makeUpstreamPlugin(t, "p", "2.0.0")
	m, pluginsDir := newTestManager(t)
	dir := writePluginDir(t, pluginsDir, "p")
	m.registry.AddOrUpdate("p", "", upstream, "p", "1.0.0", PermissionSet{})

	u := m.PrepareUpdate("p")
	if err := u.Fetch(); err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadManifest(dir)
	if err != nil || manifest.Version != "2.0.0" {
		t.Errorf("installed manifest = %v, %q, want version 2.0.0", err, manifest.Version)
	}
	if checkout, err := isGitCheckout(dir); err != nil || checkout {
		t.Errorf("subdirectory installation should stay a plain copy, without .git: %v, %v", checkout, err)
	}
}

// A git ownership refusal on a real checkout must be reported, not treated
// as a plain copy: replacing the directory would discard local edits and
// untracked files that the recorded repository knows nothing about.
func TestFetchOwnershipRefusalPreservesCheckout(t *testing.T) {
	upstream := makeUpstreamPlugin(t, "", "2.0.0")
	m, pluginsDir := newTestManager(t)
	dir := filepath.Join(pluginsDir, "p")
	fetchGitRun(t, pluginsDir, "clone", "-q", upstream, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.ttt.lua"), []byte("-- local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.registry.AddOrUpdate("p", "", upstream, "", "1.0.0", PermissionSet{})

	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	err := m.PrepareUpdate("p").Fetch()
	if err == nil || !strings.Contains(err.Error(), "dubious ownership") {
		t.Fatalf("Fetch error = %v, want dubious ownership refusal", err)
	}
	if data, readErr := os.ReadFile(filepath.Join(dir, "main.ttt.lua")); readErr != nil || string(data) != "-- local edit\n" {
		t.Errorf("local edit = %q, %v; want preserved", data, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "untracked.txt")); statErr != nil {
		t.Errorf("untracked file lost: %v", statErr)
	}
}
