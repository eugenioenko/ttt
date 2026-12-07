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
			git := func(dir string, args ...string) string {
				t.Helper()
				out, err := remoteGitOutput(t.Context(), append([]string{"-C", dir}, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(string(out))
			}
			write := func(dir, path, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, path), []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
			}
			assertFile := func(path, want string) {
				t.Helper()
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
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
			write(repo, "a-first.txt", "before")
			write(repo, ".gitattributes", "es.json filter=holdcheckout\n")
			commit(repo)
			git(installed, "clone", "-q", repo, ".")
			oldHead := git(installed, "rev-parse", "HEAD")
			localManifest := strings.Replace(manifest, `"1"`, `"local"`, 1)
			write(installed, "plugin.ttt.json", localManifest)
			write(repo, "es.json", `{"general.save":"Guardar"}`)
			write(repo, "a-first.txt", "after")
			commit(repo)

			t.Setenv("TTT_CHECKOUT_GATE", filepath.ToSlash(gates))
			git(installed, "config", "filter.holdcheckout.smudge", `touch "$TTT_CHECKOUT_GATE/ready"; while test ! -f "$TTT_CHECKOUT_GATE/release"; do sleep 0.02; done; cat`)
			git(installed, "config", "filter.holdcheckout.clean", "cat")
			git(installed, "config", "filter.holdcheckout.required", "true")
			update := &PluginUpdate{name: "pack", dir: installed}
			if verified {
				update.RequireLanguages([]string{"es"})
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				done <- update.FetchContext(ctx)
			}()
			defer func() {
				cancel()
				_ = os.WriteFile(filepath.Join(gates, "release"), nil, 0644)
				select {
				case <-stopped:
				case <-time.After(10 * time.Second):
					t.Error("checkout did not stop after releasing the test filter")
				}
			}()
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
			foreign, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatalf("blocked checkout locked the live index: %v", err)
			}
			if _, err := foreign.WriteString("another Git operation"); err != nil {
				_ = foreign.Close()
				t.Fatal(err)
			}
			if err := foreign.Close(); err != nil {
				t.Fatal(err)
			}
			write(installed, "local-notes.txt", "edited while checkout was blocked")
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled checkout returned %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("cancellation left a stalled smudge filter blocking the update")
			}
			assertFile(lock, "another Git operation")
			assertFile(filepath.Join(installed, "a-first.txt"), "before")
			assertFile(filepath.Join(installed, "es.json"), "{}")
			assertFile(filepath.Join(installed, "plugin.ttt.json"), localManifest)
			assertFile(filepath.Join(installed, "local-notes.txt"), "edited while checkout was blocked")
			if got := git(installed, "rev-parse", "HEAD"); got != oldHead {
				t.Fatalf("cancellation moved the installed HEAD from %s to %s", oldHead, got)
			}
			write(gates, "release", "")
			if err := update.FetchContext(t.Context()); err == nil {
				t.Fatal("retry replaced the checkout while another Git operation owned its index")
			}
			assertFile(lock, "another Git operation")
			if err := os.Remove(lock); err != nil {
				t.Fatal(err)
			}
			if err := update.FetchContext(t.Context()); err != nil || update.manifest.Version != "local" {
				t.Fatalf("retry: err=%v installed manifest=%+v", err, update.manifest)
			}
			assertFile(filepath.Join(installed, "a-first.txt"), "after")
			assertFile(filepath.Join(installed, "es.json"), `{"general.save":"Guardar"}`)
			assertFile(filepath.Join(installed, "local-notes.txt"), "edited while checkout was blocked")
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
