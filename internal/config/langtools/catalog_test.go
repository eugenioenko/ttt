package langtools

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/config/debugadapter"
)

func TestCatalogEntriesAreComplete(t *testing.T) {
	tools, err := Tools()
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 {
		t.Fatal("catalog is empty")
	}
	for _, tool := range tools {
		if tool.Label == "" || tool.Key == "" || len(tool.Command()) == 0 || len(tool.DetectCommand()) == 0 {
			t.Errorf("%s: needs a label, a settings key, a command and something to detect", tool.ID)
		}
		if tool.Kind == KindDebug && len(tool.Adapter.Languages) == 0 {
			t.Errorf("%s: debug adapter lists no languages", tool.ID)
		}
	}
}

func TestCatalogAlternativesAreOrdered(t *testing.T) {
	tools, _ := Tools()
	priorities := map[string]map[int]string{}
	adapters := map[string]string{}
	extensions := map[string]string{}
	for _, tool := range tools {
		if tool.Kind == KindDebug {
			if other, ok := adapters[tool.Key]; ok {
				t.Errorf("%s and %s share the adapter name %q", tool.ID, other, tool.Key)
			}
			adapters[tool.Key] = tool.ID
			continue
		}
		if priorities[tool.Key] == nil {
			priorities[tool.Key] = map[int]string{}
		}
		if other, ok := priorities[tool.Key][tool.Priority]; ok {
			t.Errorf("%s and %s are alternatives for %q with the same priority", tool.ID, other, tool.Key)
		}
		priorities[tool.Key][tool.Priority] = tool.ID
		for ext := range tool.Server.Languages {
			if key, ok := extensions[ext]; ok && key != tool.Key {
				t.Errorf("%s claims %s, already served by %q", tool.ID, ext, key)
			}
			extensions[ext] = tool.Key
		}
	}
}

func catalogTool(t *testing.T, id string) Tool {
	t.Helper()
	tools, _ := Tools()
	for _, tool := range tools {
		if tool.ID == id {
			return tool
		}
	}
	t.Fatalf("no catalog tool %q", id)
	return Tool{}
}

func TestEnablingAnAlternativeReplacesTheLanguageServer(t *testing.T) {
	s := config.DefaultSettings()
	pyright, ruff := catalogTool(t, "pyright"), catalogTool(t, "ruff")

	Enable(&s, pyright)
	if !Enabled(&s, pyright) || Enabled(&s, ruff) {
		t.Fatal("pyright should be the only Python server")
	}
	Enable(&s, ruff)
	if Enabled(&s, pyright) || !Enabled(&s, ruff) {
		t.Fatal("enabling ruff should replace pyright")
	}
	Disable(&s, pyright)
	if !Enabled(&s, ruff) {
		t.Fatal("disabling pyright must not remove ruff")
	}
	Disable(&s, ruff)
	if _, ok := s.LSP.Servers["python"]; ok {
		t.Fatal("disabling ruff should remove the Python server")
	}
}

func TestEnabledRecognizesHandWrittenEntries(t *testing.T) {
	s := config.DefaultSettings()
	s.LSP.Servers["go"] = config.LSPServerConfig{Command: []string{"/usr/local/bin/gopls", "-remote=auto"}}
	s.Debug.Adapters["delve"] = debugadapter.Config{Command: []string{"dlv", "dap"}}

	if !Enabled(&s, catalogTool(t, "gopls")) {
		t.Error("gopls at an absolute path should count as enabled")
	}
	dlv := catalogTool(t, "dlv")
	if !Enabled(&s, dlv) {
		t.Error("an adapter running dlv under another name should count as enabled")
	}
	Enable(&s, dlv)
	if len(s.Debug.Adapters) != 1 {
		t.Errorf("enabling an already configured adapter added a duplicate: %v", s.Debug.Adapters)
	}
	Disable(&s, dlv)
	if len(s.Debug.Adapters) != 0 {
		t.Errorf("disabling dlv should remove every adapter that runs it: %v", s.Debug.Adapters)
	}
}

func TestEnableDoesNotShareCatalogState(t *testing.T) {
	s := config.DefaultSettings()
	codelldb := catalogTool(t, "codelldb")
	Enable(&s, codelldb)
	s.Debug.Adapters[codelldb.Key].Configurations[0]["program"] = "changed"

	if catalogTool(t, "codelldb").Adapter.Configurations[0]["program"] == "changed" {
		t.Fatal("editing settings changed the catalog")
	}
}
