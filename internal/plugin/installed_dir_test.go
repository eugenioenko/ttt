package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeNamedPlugin(t *testing.T, dir, name, extra string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, contents := range map[string]string{
		"plugin.ttt.json": `{"name":"` + name + `","version":"1.0.0","entry":"main.ttt.lua"` + extra + `}`,
		"main.ttt.lua":    "-- noop\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// serveRepo makes Install's https-only clone of url read a local repository.
func serveRepo(t *testing.T, url, name string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	writeNamedPlugin(t, repo, name, "")
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "1.0.0")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(repo)+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", url)
	return repo
}

func TestClonedPluginWithDifferentRepoNameUpdatesAndReinstalls(t *testing.T) {
	const url = "https://example.invalid/ttt-vim"
	upstream := serveRepo(t, url, "vim")
	m, pluginsDir := newTestManager(t)
	t.Cleanup(m.Shutdown)
	dir := filepath.Join(pluginsDir, "ttt-vim")

	for range 2 {
		p, err := m.Install(url, "")
		if err != nil {
			t.Fatal(err)
		}
		if p.Name != "vim" || p.Dir != dir {
			t.Fatalf("installed %q in %q", p.Name, p.Dir)
		}
		if err := m.ApproveAndLoad(p); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(upstream, "new.txt"), []byte("new"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, upstream, "add", ".")
		gitRun(t, upstream, "commit", "-q", "--allow-empty", "-m", "update")
		if err := m.PrepareUpdate("vim").Fetch(); err != nil {
			t.Fatalf("update: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "new.txt")); err != nil {
			t.Fatalf("update did not reach the installed folder: %v", err)
		}

		if err := m.Uninstall("vim"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("plugin folder survived uninstall: %v", err)
		}
	}
}

func TestUninstallRemovesUnloadedPluginFolder(t *testing.T) {
	for name, extra := range map[string]string{
		"disabled":        "",
		"unsupported API": `,"api":999`,
	} {
		t.Run(name, func(t *testing.T) {
			m, pluginsDir := newTestManager(t)
			dir := filepath.Join(pluginsDir, "ttt-vim")
			writeNamedPlugin(t, dir, "vim", extra)
			m.registry.AddOrUpdate("vim", "", "", "", "1.0.0", PermissionSet{})
			m.registry.SetEnabled("vim", false)

			if err := m.Uninstall("vim"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("plugin folder survived uninstall: %v", err)
			}
		})
	}
}

func TestUninstallRemovesFolderWithBrokenManifest(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	dir := writePluginDir(t, pluginsDir, "vim")
	if err := os.WriteFile(filepath.Join(dir, "plugin.ttt.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Uninstall("vim"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("plugin folder survived uninstall: %v", err)
	}
}

func TestUninstallKeepsFoldersOfOtherPlugins(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	other := filepath.Join(pluginsDir, "vim")
	writeNamedPlugin(t, other, "other", "")
	outside := filepath.Join(t.TempDir(), "workspace-vim")
	writeNamedPlugin(t, outside, "vim", "")
	m.plugins = append(m.plugins, &Plugin{Name: "vim", Dir: outside})
	unnamed := filepath.Join(pluginsDir, "unnamed")
	writeNamedPlugin(t, unnamed, "", "")

	for _, name := range []string{"vim", "", "..", "../x", "vim/main.ttt.lua"} {
		if err := m.Uninstall(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{other, outside, unnamed} {
		for _, file := range []string{"plugin.ttt.json", "main.ttt.lua"} {
			if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
				t.Errorf("uninstall removed %s from %s: %v", file, dir, err)
			}
		}
	}
}

func TestUninstallRemovesLoadedPluginRenamedByUpdate(t *testing.T) {
	m, pluginsDir := newTestManager(t)
	dir := filepath.Join(pluginsDir, "ttt-vim")
	writeNamedPlugin(t, dir, "renamed", "")
	m.plugins = append(m.plugins, &Plugin{Name: "vim", Dir: dir})

	if err := m.Uninstall("vim"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("plugin folder survived uninstall: %v", err)
	}
}
