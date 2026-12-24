package langtools

import (
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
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
		if tool.Label == "" || tool.Key == "" || len(tool.Command()) == 0 || len(tool.DetectCommand(nil)) == 0 {
			t.Errorf("%s: needs a label, a settings key, a command and something to detect", tool.ID)
		}
		if u, err := url.Parse(tool.Docs); err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("%s: docs must be an https URL, got %q", tool.ID, tool.Docs)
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
		key := strconv.Itoa(int(tool.Kind)) + ":" + tool.Key
		if priorities[key] == nil {
			priorities[key] = map[int]string{}
		}
		if other, ok := priorities[key][tool.Priority]; ok {
			t.Errorf("%s and %s are alternatives for %q with the same priority", tool.ID, other, tool.Key)
		}
		priorities[key][tool.Priority] = tool.ID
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

func TestEnablingKeepsTheUsersIgnorePatterns(t *testing.T) {
	s := config.DefaultSettings()
	pyright := catalogTool(t, "pyright")

	Enable(&s, pyright)
	cfg := s.LSP.Servers[pyright.Key]
	cfg.Ignore = []string{"generated/**"}
	s.LSP.Servers[pyright.Key] = cfg
	Enable(&s, pyright)
	if got := s.LSP.Servers[pyright.Key].Ignore; len(got) != 1 || got[0] != "generated/**" {
		t.Fatalf("re-enabling dropped Ignore: %v", got)
	}
}

func TestEnablingGoplsRequestsSemanticTokens(t *testing.T) {
	s := config.DefaultSettings()
	gopls := catalogTool(t, "gopls")

	Enable(&s, gopls)
	options, _ := s.LSP.Servers[gopls.Key].InitializationOptions.(map[string]any)
	if options["semanticTokens"] != true {
		t.Fatalf("initializationOptions = %v, want semanticTokens to be true", options)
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

func TestEnableKeepsACustomAdapterUnderTheSameName(t *testing.T) {
	s := config.DefaultSettings()
	s.Debug.Adapters["go"] = debugadapter.Config{Command: []string{"my-delve-wrapper"}}
	dlv := catalogTool(t, "dlv")
	if !DebugKeyTaken(&s, dlv) {
		t.Fatal("a custom adapter named go should take dlv's adapter name")
	}

	Enable(&s, dlv)
	if got := s.Debug.Adapters["go"].Command[0]; got != "my-delve-wrapper" {
		t.Errorf("enabling dlv overwrote the custom adapter with %s", got)
	}
	if got := s.Debug.Adapters["dlv"].Command[0]; got != "dlv" {
		t.Errorf("dlv should be added under its own name, got %q", got)
	}
}

func TestDetectCommandUsesTheConfiguredExecutable(t *testing.T) {
	s := config.DefaultSettings()
	gopls := catalogTool(t, "gopls")
	if got := gopls.DetectCommand(&s); len(got) != 1 || got[0] != "gopls" {
		t.Errorf("an unconfigured tool is looked up by its catalog command, got %v", got)
	}
	s.LSP.Servers["go"] = config.LSPServerConfig{Command: []string{"/opt/tools/gopls"}}
	if got := gopls.DetectCommand(&s); len(got) != 1 || got[0] != "/opt/tools/gopls" {
		t.Errorf("a configured tool is looked up at its configured path, got %v", got)
	}
	if got := catalogTool(t, "debugpy").DetectCommand(&s); len(got) < 2 {
		t.Errorf("an explicit detect command wins, got %v", got)
	}
}

func TestEnabledIgnoresExecutablesThatOnlyShareAPrefix(t *testing.T) {
	s := config.DefaultSettings()
	gopls := catalogTool(t, "gopls")
	s.LSP.Servers["go"] = config.LSPServerConfig{Command: []string{"/opt/bin/gopls.debug"}}
	if Enabled(&s, gopls) {
		t.Error("gopls.debug is a different executable from gopls")
	}
	s.LSP.Servers["go"] = config.LSPServerConfig{Command: []string{"/tools/gopls.EXE"}}
	if !Enabled(&s, gopls) {
		t.Error("gopls.exe is gopls")
	}
}

func TestFormatterSettingsAndDetection(t *testing.T) {
	s := config.DefaultSettings()
	black, ruff := catalogTool(t, "black"), catalogTool(t, "ruff-format")
	Enable(&s, black)
	if got := s.FormatterForExt("py"); got != black.Formatter || !black.Serves(".py", "Python", "python") {
		t.Fatalf("Python formatter not configured: %q", got)
	}
	Enable(&s, ruff)
	Disable(&s, black)
	if !Enabled(&s, ruff) || Enabled(&s, black) {
		t.Fatal("switching formatters must replace the previous choice")
	}
	s.Formatters["py"] = "/opt/tools/ruff format --line-length 100 -"
	if got := ruff.DetectCommand(&s); len(got) != 1 || got[0] != "/opt/tools/ruff" {
		t.Fatalf("detection did not use configured executable: %v", got)
	}
	s.Formatters["pyi"] = "custom-formatter -"
	Disable(&s, ruff)
	if s.Formatters["pyi"] != "custom-formatter -" || s.Formatters["py"] != "" {
		t.Fatalf("disable should remove only matching commands: %v", s.Formatters)
	}
}

func TestFormatterAutoDetectPreservesCustomAndDisabledExtensions(t *testing.T) {
	s := config.DefaultSettings()
	s.Formatters = map[string]string{"js": "custom-prettier -", "jsx": ""}
	prettier := catalogTool(t, "prettier-js")
	if !EnableMissingFormatter(&s, prettier) {
		t.Fatal("auto-detect should configure unclaimed extensions")
	}
	if s.Formatters["js"] != "custom-prettier -" || s.Formatters["jsx"] != "" || s.Formatters["ts"] != prettier.Formatter {
		t.Fatalf("unexpected formatter commands: %v", s.Formatters)
	}
	if EnableMissingFormatter(&s, prettier) {
		t.Fatal("repeated auto-detect should leave settings alone")
	}
}

func TestSemanticTokenTypesReachExistingSetups(t *testing.T) {
	server := config.LSPServerConfig{
		Command:            []string{"/opt/bin/rust-analyzer"},
		SemanticTokenTypes: map[string]string{"const": "", "lifetime": "typeParameter"},
	}
	got := SemanticTokenTypes(server)
	for name, want := range map[string]string{"typeAlias": "type", "const": "", "lifetime": "typeParameter"} {
		if value, ok := got[name]; !ok || value != want {
			t.Errorf("%s = %q, %v, want %q", name, value, ok, want)
		}
	}
	if got := SemanticTokenTypes(config.LSPServerConfig{Command: []string{"custom-server"}}); len(got) != 0 {
		t.Errorf("unknown server mapping = %v, want none", got)
	}
	if got := SemanticTokenTypes(config.LSPServerConfig{Command: []string{"rust-analyzer"}})["const"]; got != "variable.readonly" {
		t.Errorf("user entries changed the catalog: const = %q", got)
	}
}

func TestEnablingDoesNotCopySemanticTokenTypesAndKeepsTheUsers(t *testing.T) {
	s := config.DefaultSettings()
	rust := catalogTool(t, "rust-analyzer")

	Enable(&s, rust)
	cfg := s.LSP.Servers[rust.Key]
	if cfg.SemanticTokenTypes != nil {
		t.Fatalf("enabling copied the catalog mapping to settings: %v", cfg.SemanticTokenTypes)
	}
	cfg.SemanticTokenTypes = map[string]string{"lifetime": "typeParameter"}
	s.LSP.Servers[rust.Key] = cfg
	Enable(&s, rust)
	if got := s.LSP.Servers[rust.Key].SemanticTokenTypes["lifetime"]; got != "typeParameter" {
		t.Fatalf("re-enabling dropped the user's mapping: %q", got)
	}
}

func TestEnableKeepsRootMarkersForSameServer(t *testing.T) {
	s := config.DefaultSettings()
	pyright := catalogTool(t, "pyright")
	Enable(&s, pyright)
	cfg := s.LSP.Servers[pyright.Key]
	if cfg.RootMarkers != nil {
		t.Fatalf("enabling wrote built-in markers to settings: %v", cfg.RootMarkers)
	}
	cfg.RootMarkers = []string{"project.marker"}
	s.LSP.Servers[pyright.Key] = cfg
	Enable(&s, pyright)
	if got := s.LSP.Servers[pyright.Key].RootMarkers; !slices.Equal(got, cfg.RootMarkers) {
		t.Errorf("re-enabling changed markers to %v", got)
	}
	Enable(&s, catalogTool(t, "ruff"))
	if got := s.LSP.Servers[pyright.Key].RootMarkers; got != nil {
		t.Errorf("switching to Ruff gave markers %v", got)
	}
}

func TestServerSettingsFallBackToCatalogDefaults(t *testing.T) {
	css := config.LSPServerConfig{Command: []string{"/opt/bin/vscode-css-language-server", "--stdio"}}
	want := map[string]any{"css": map[string]any{}, "scss": map[string]any{}, "less": map[string]any{}}
	if got := ServerSettings(css); !reflect.DeepEqual(got, want) {
		t.Errorf("without settings = %v, want %v", got, want)
	}
	for _, own := range []map[string]any{{}, {"css": map[string]any{"validate": false}}} {
		css.Settings = own
		if got := ServerSettings(css); !reflect.DeepEqual(got, own) {
			t.Errorf("configured settings = %v, want %v", got, own)
		}
	}
	if got := ServerSettings(config.LSPServerConfig{Command: []string{"gopls"}}); got != nil {
		t.Errorf("server without defaults = %v, want nil", got)
	}
}

func TestEnableDoesNotCopyDefaultSettings(t *testing.T) {
	s := config.DefaultSettings()
	tools, err := Tools()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tools, func(t Tool) bool { return t.ID == "vscode-css-language-server" })
	Enable(&s, tools[i])
	if got := s.LSP.Servers[tools[i].Key].Settings; got != nil {
		t.Errorf("settings written on enable = %v, want none", got)
	}
}
