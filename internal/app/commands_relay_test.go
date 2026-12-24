package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
)

func TestRelayEndpointLoopbackOnly(t *testing.T) {
	if _, err := RelayEndpoint("http://example.com:8765"); err == nil {
		t.Fatal("expected non-loopback refusal")
	}
	got, err := RelayEndpoint("http://127.0.0.1:8765")
	if err != nil || got != "http://127.0.0.1:8765/v1/chat/completions" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestPostRelayReadsServedModelAndContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		var body struct {
			Messages []map[string]string `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Messages) != 1 || body.Messages[0]["content"] != "hi" {
			t.Errorf("body = %+v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"served_model": "local-small",
			"response": map[string]any{
				"choices": []any{map[string]any{
					"message": map[string]any{"content": "hello back"},
				}},
			},
		})
	}))
	defer server.Close()
	result, err := PostRelay(context.Background(), server.URL+"/v1/chat/completions", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if result.content != "hello back" || result.model != "local-small" {
		t.Fatalf("result = %+v", result)
	}
}

func TestUIConfigHidesSidebarAtStartup(t *testing.T) {
	cfg := config.AppConfig{
		Keybindings: config.DefaultKeybindings(),
		Settings:    config.DefaultSettings(),
		Theme:       config.DefaultTheme(),
		UIConfig:    config.DefaultUIConfig(),
	}
	cfg.UIConfig.Buttons.Hidden = []string{"explorer"}
	borders := BuildBorderSet(cfg.Theme.Borders)
	app := BuildAppFromConfig(&cfg, &borders, workspace.New([]string{t.TempDir()}), nil)
	if app.Sidebar.Visible {
		t.Fatal("sidebar should be hidden by ui config")
	}
}

func TestUIConfigSidebarWidthBounds(t *testing.T) {
	if got := uiConfigSidebarWidth(100, 0.3); got != 30 {
		t.Fatalf("width = %d, want 30", got)
	}
	if got := uiConfigSidebarWidth(100, 0); got != 0 {
		t.Fatalf("unset ratio width = %d, want 0", got)
	}
	if got := uiConfigSidebarWidth(100, 0.01); got != 15 {
		t.Fatalf("clamped width = %d, want 15", got)
	}
}
