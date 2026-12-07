package plugin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
