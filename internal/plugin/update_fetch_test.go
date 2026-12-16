package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fetchGitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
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
	if !isGitCheckout(dir) {
		t.Error("replaced installation should be a git checkout for the next update")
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
	if isGitCheckout(dir) {
		t.Error("subdirectory installation should stay a plain copy, without .git")
	}
}
