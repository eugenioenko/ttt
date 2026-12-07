package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStagedPluginUpdateUsesRelativeRemote(t *testing.T) {
	for _, remote := range []string{"origin", "translations"} {
		t.Run(remote, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "plugins=local")
			if err := os.Mkdir(root, 0755); err != nil {
				t.Fatal(err)
			}
			repo, installed := filepath.Join(root, "local.git"), filepath.Join(root, "installed")
			git := func(dir string, args ...string) string {
				t.Helper()
				out, err := remoteGitOutput(t.Context(), append([]string{"-C", dir}, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(string(out))
			}
			git(root, "init", "-b", "main", repo)
			commit := func(version string) {
				t.Helper()
				manifest := `{"name":"pack","version":"` + version + `","languages":[{"locale":"es","name":"Español","path":"es.json"}]}`
				if err := os.WriteFile(filepath.Join(repo, "plugin.ttt.json"), []byte(manifest), 0644); err != nil {
					t.Fatal(err)
				}
				git(repo, "add", ".")
				git(repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", version)
			}
			commit("1")
			git(root, "clone", "-o", remote, repo, installed)
			git(installed, "remote", "set-url", remote, "../local.git")
			// Neither rule applies to the installed checkout's relative URL.
			wrong := "url." + filepath.ToSlash(filepath.Join(root, "wrong.git")) + ".insteadOf"
			git(installed, "config", "--add", wrong, filepath.ToSlash(installed)+"/")
			git(installed, "config", "--add", wrong, "file://")
			update := &PluginUpdate{name: "pack", dir: installed}
			if remote != "origin" {
				git(installed, "remote", "add", "origin", "../unused.git")
				update.RequireLanguages([]string{"es"})
			}
			commit("2")
			if err := update.FetchContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			if update.manifest.Version != "2" || git(installed, "remote", "get-url", remote) != "../local.git" ||
				git(installed, "rev-parse", "--abbrev-ref", "@{upstream}") != remote+"/main" {
				t.Fatal("update did not preserve the relative remote and upstream")
			}
		})
	}
}

func TestRelativeGitRemote(t *testing.T) {
	for _, remote := range []string{"../local.git", "./local.git", "repos/local.git", "local.git", "./a:b.git"} {
		if !relativeGitRemote(remote) {
			t.Errorf("%q should resolve from the installed checkout", remote)
		}
	}
	for _, remote := range []string{"", "/srv/git/local.git", "~/plugins/local.git", "~editor/plugins/local.git", "C:/repos/local.git", "https://example.org/repo.git", "file:///srv/git/local.git", "git@example.org:repo.git", "ssh://git@example.org/repo", "helper::address"} {
		if relativeGitRemote(remote) {
			t.Errorf("%q should pass through to Git", remote)
		}
	}
}
