package plugin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCancelLanguagePackGitTransfer(t *testing.T) {
	for _, mode := range []string{"install", "subdir-update", "root-update"} {
		t.Run(mode, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			disconnected := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case started <- struct{}{}:
				case <-release:
					return
				}
				select {
				case <-r.Context().Done():
					close(disconnected)
				case <-release:
				}
			}))
			defer server.Close()
			defer close(release)
			t.Setenv("GIT_CONFIG_COUNT", "1")
			t.Setenv("GIT_CONFIG_KEY_0", "url."+server.URL+"/.insteadOf")
			t.Setenv("GIT_CONFIG_VALUE_0", "https://test.invalid/")
			const repo = "https://test.invalid/language"
			dir := t.TempDir()
			update := &PluginUpdate{name: "language", repo: repo, dir: dir, repoPath: "pack", requiredLanguages: []string{"es"}}
			if mode == "root-update" {
				update.repoPath = ""
				for _, args := range [][]string{{"init"}, {"remote", "add", "origin", repo}} {
					if _, err := remoteGitOutput(t.Context(), append([]string{"-C", dir}, args...)...); err != nil {
						t.Fatal(err)
					}
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if mode == "install" {
					m := NewManager(dir, filepath.Join(dir, "registry.json"))
					_, err := m.InstallContext(ctx, repo, "")
					done <- err
				} else {
					done <- update.FetchContext(ctx)
				}
			}()
			select {
			case <-started:
			case err := <-done:
				t.Fatalf("transfer failed to start: %v", err)
			case <-time.After(10 * time.Second):
				t.Fatal("transfer did not contact the repository")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled transfer returned %v", err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("canceled transfer still waiting for Git")
			}
			select {
			case <-disconnected:
			case <-time.After(4 * time.Second):
				t.Fatal("Git still has an open connection after cancellation")
			}
			if mode == "install" {
				if _, err := os.Stat(filepath.Join(dir, "language")); !os.IsNotExist(err) {
					t.Fatalf("canceled install left a partial clone: %v", err)
				}
			}
		})
	}
}

func TestCancelDuringPluginCheckoutKeepsIndexRetryable(t *testing.T) {
	for _, verified := range []bool{false, true} {
		name := "ordinary"
		if verified {
			name = "language-pack"
		}
		t.Run(name, func(t *testing.T) {
			repo, installed, gates := t.TempDir(), t.TempDir(), t.TempDir()
			git := func(dir string, args ...string) {
				t.Helper()
				if _, err := remoteGitOutput(t.Context(), append([]string{"-C", dir}, args...)...); err != nil {
					t.Fatal(err)
				}
			}
			write := func(dir, path, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, path), []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			commit := func(dir string) {
				git(dir, "add", ".")
				git(dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "update")
			}
			git(repo, "init", "-b", "main")
			manifest := `{"name":"pack","version":"1","languages":[{"locale":"es","name":"Español","path":"es.json"}]}`
			write(repo, "plugin.ttt.json", manifest)
			write(repo, "es.json", "{}")
			write(repo, ".gitattributes", "es.json filter=holdcheckout\n")
			commit(repo)
			git(installed, "clone", "-q", repo, ".")
			write(installed, "plugin.ttt.json", strings.Replace(manifest, `"1"`, `"local"`, 1))
			write(repo, "es.json", `{"general.save":"Guardar"}`)
			commit(repo)

			t.Setenv("TTT_CHECKOUT_GATE", filepath.ToSlash(gates))
			git(installed, "config", "filter.holdcheckout.smudge", `touch "$TTT_CHECKOUT_GATE/ready"; while test ! -f "$TTT_CHECKOUT_GATE/release"; do sleep 0.02; done; cat`)
			defer func() { _ = os.WriteFile(filepath.Join(gates, "release"), nil, 0644) }()
			update := &PluginUpdate{name: "pack", dir: installed}
			if verified {
				update.RequireLanguages([]string{"es"})
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- update.FetchContext(ctx) }()
			timeout := time.After(10 * time.Second)
			for {
				if _, err := os.Stat(filepath.Join(gates, "ready")); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("checkout returned before acquiring the index: %v", err)
				case <-timeout:
					t.Fatal("checkout did not reach the smudge filter")
				case <-time.After(10 * time.Millisecond):
				}
			}
			lock := filepath.Join(installed, ".git", "index.lock")
			if _, err := os.Stat(lock); err != nil {
				t.Fatalf("Git did not hold the index: %v", err)
			}
			cancel()
			write(gates, "release", "")
			select {
			case err := <-done:
				if err != nil || update.manifest.Version != "local" {
					t.Fatalf("committed checkout: err=%v manifest=%+v", err, update.manifest)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("checkout did not finish after releasing the index")
			}
			if _, err := os.Stat(lock); !os.IsNotExist(err) {
				t.Fatalf("checkout left index.lock: %v", err)
			}
			if err := update.FetchContext(t.Context()); err != nil || update.manifest.Version != "local" {
				t.Fatalf("retry: err=%v installed manifest=%+v", err, update.manifest)
			}
			if !verified {
				commit(installed)
				write(repo, "new-file", "remote change")
				commit(repo)
				git(installed, "config", "branch.main.rebase", "true")
				git(installed, "config", "user.name", "test")
				git(installed, "config", "user.email", "test@example.com")
				if err := update.FetchContext(t.Context()); err != nil {
					t.Fatalf("configured pull rebase failed: %v", err)
				}
				git(installed, "merge-base", "--is-ancestor", "origin/main", "HEAD")
				if heads, err := remoteGitOutput(t.Context(), "-C", installed, "log", "-1", "--format=%P"); err != nil || len(strings.Fields(string(heads))) != 1 {
					t.Fatalf("pull did not rebase the local commit: parents=%s error=%v", heads, err)
				}
				git(installed, "branch", "--unset-upstream")
				if err := update.FetchContext(t.Context()); err == nil || !strings.Contains(err.Error(), "upstream") {
					t.Fatalf("missing upstream: %v", err)
				}
			}
		})
	}
}
