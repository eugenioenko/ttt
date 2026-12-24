package app

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
)

func TestVueTypeScriptTool(t *testing.T) {
	root := filepath.Join(t.TempDir(), "@vue", "language-server")
	bin := filepath.Join(root, "bin")
	name := "vue-language-server"
	if runtime.GOOS == "windows" {
		name += ".cmd"
		root = filepath.Join(bin, "node_modules", "@vue", "language-server")
	}
	requireNoError(t, os.MkdirAll(bin, 0755))
	requireNoError(t, os.WriteFile(filepath.Join(bin, name), nil, 0755))
	t.Setenv("PATH", bin)
	tools, err := langtools.Tools()
	requireNoError(t, err)
	if len(withVueTypeScript(tools)) != len(tools) {
		t.Fatal("offered Vue plugin without an installation")
	}
	plugin := filepath.Join(root, "node_modules", "@vue", "typescript-plugin")
	requireNoError(t, os.MkdirAll(plugin, 0755))
	requireNoError(t, os.WriteFile(filepath.Join(plugin, "package.json"), nil, 0644))
	root, err = filepath.EvalSymlinks(root)
	requireNoError(t, err)
	view := &languageToolsView{tools: withVueTypeScript(tools)}
	s := config.DefaultSettings()
	view.settings = func() *config.Settings { return &s }
	detected := map[string]bool{"vue-language-server": true, "vue-typescript-plugin": true}
	if view.enableDetected(detected) != 1 {
		t.Fatal("expected one Vue server")
	}
	got := s.LSP.Servers["vue"]
	want := map[string]any{"plugins": []any{map[string]any{"name": "@vue/typescript-plugin", "location": root, "languages": []any{"vue"}}}}
	if len(got.Command) != 2 || got.Command[0] != "typescript-language-server" || got.Languages[".vue"] != "vue" || !reflect.DeepEqual(got.InitializationOptions, want) {
		t.Fatalf("Vue config = %+v", got)
	}
	if view.enableDetected(detected) != 0 {
		t.Fatal("overwrote an existing setup")
	}
}
