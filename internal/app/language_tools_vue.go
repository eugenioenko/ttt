package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
)

// @vue/language-server 3.x waits for a separate tsserver bridge. Its bundled
// plugin can instead serve .vue documents through typescript-language-server.
func withVueTypeScript(tools []langtools.Tool) []langtools.Tool {
	path, err := exec.LookPath("vue-language-server")
	if err != nil || !filepath.IsAbs(path) {
		return tools
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return tools
	}
	root := filepath.Dir(filepath.Dir(path))
	// npm on Windows installs a command shim beside node_modules.
	if filepath.Ext(path) == ".cmd" {
		root = filepath.Join(filepath.Dir(path), "node_modules", "@vue", "language-server")
	}
	if filepath.Base(root) != "language-server" || filepath.Base(filepath.Dir(root)) != "@vue" {
		return tools
	}
	if info, err := os.Stat(filepath.Join(root, "node_modules", "@vue", "typescript-plugin", "package.json")); err != nil || !info.Mode().IsRegular() {
		return tools
	}
	for i, t := range tools {
		if t.ID != "vue-language-server" {
			continue
		}
		t.ID = "vue-typescript-plugin"
		t.Server.Command = []string{"typescript-language-server", "--stdio"}
		t.Server.InitializationOptions = map[string]any{"plugins": []any{map[string]any{
			"name": "@vue/typescript-plugin", "location": root, "languages": []string{"vue"},
		}}}
		return slices.Insert(slices.Clone(tools), i, t)
	}
	return tools
}
