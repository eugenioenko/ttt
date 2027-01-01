// Package langtools is the built-in catalog of language tools.
package langtools

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
)

//go:embed catalog.json
var catalogJSON []byte

type Kind int

const (
	KindLSP Kind = iota
	KindDebug
	KindFormatter
)

type lspEntry struct {
	Label    string                 `json:"label"`
	Language string                 `json:"language"`
	Priority int                    `json:"priority,omitempty"`
	Docs     string                 `json:"docs"`
	Detect   []string               `json:"detect,omitempty"`
	Server   config.LSPServerConfig `json:"server"`
	// SemanticTokenTypes stays out of Server, which is copied to settings when
	// the tool is enabled, so existing setups get catalog updates.
	SemanticTokenTypes map[string]string `json:"semanticTokenTypes,omitempty"`
	// RootMarkerHints stays out of Server too: markers in settings also split an
	// open folder into one server per root.
	RootMarkerHints []string `json:"rootMarkerHints,omitempty"`
	// DefaultSettings are for servers that fail when a settings section they ask
	// for is null. They apply only while the user has configured no settings.
	DefaultSettings map[string]any `json:"defaultSettings,omitempty"`
}

type debugEntry struct {
	Label   string              `json:"label"`
	Adapter string              `json:"adapter"`
	Docs    string              `json:"docs"`
	Detect  []string            `json:"detect,omitempty"`
	Config  debugadapter.Config `json:"config"`
}

type formatterEntry struct {
	Label      string   `json:"label"`
	Extensions []string `json:"extensions"`
	Priority   int      `json:"priority,omitempty"`
	Docs       string   `json:"docs"`
	Command    string   `json:"command"`
}

type catalogFile struct {
	Formatters map[string]formatterEntry `json:"formatters"`
	LSP        map[string]lspEntry       `json:"lsp"`
	Debug      map[string]debugEntry     `json:"debug"`
}

// Tool is one catalog entry. Key is where it lives in settings: the language
// key under lsp.servers, the adapter name under debug.adapters, or the first formatter extension.
type Tool struct {
	ID         string
	Label      string
	Kind       Kind
	Key        string
	Priority   int
	Docs       string
	Detect     []string
	Server     config.LSPServerConfig
	Adapter    debugadapter.Config
	Formatter  string
	Extensions []string

	SemanticTokenTypes map[string]string
	RootMarkerHints    []string
	DefaultSettings    map[string]any
}

func (t Tool) Command() []string {
	if t.Kind == KindFormatter {
		return strings.Fields(t.Formatter)
	}
	if t.Kind == KindLSP {
		return t.Server.Command
	}
	return t.Adapter.Command
}

// DetectCommand is either one executable to find on PATH or a command that
// exits zero when the tool is installed. A configured tool is looked up by the
// executable in settings, which may be an absolute path outside PATH.
func (t Tool) DetectCommand(s *config.Settings) []string {
	if len(t.Detect) > 0 {
		return t.Detect
	}
	cmd := t.Command()
	if s != nil {
		if configured := t.configuredCommand(s); len(configured) > 0 {
			cmd = configured
		}
	}
	if len(cmd) > 0 {
		return cmd[:1]
	}
	return nil
}

func (t Tool) configuredCommand(s *config.Settings) []string {
	if t.Kind == KindFormatter {
		for _, ext := range t.Extensions {
			if cmd := strings.Fields(s.Formatters[ext]); sameExecutable(cmd, t.Command()) {
				return cmd
			}
		}
		return nil
	}
	if t.Kind == KindLSP {
		if srv, ok := s.LSP.Servers[t.Key]; ok && sameExecutable(srv.Command, t.Command()) {
			return srv.Command
		}
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(s.Debug.Adapters)) {
		if a := s.Debug.Adapters[name]; sameExecutable(a.Command, t.Command()) {
			return a.Command
		}
	}
	return nil
}

// Serves mirrors how ttt picks tools for a file: language servers by file
// extension and then by language name, debug adapters by language ID.
func (t Tool) Serves(ext, languageName, languageID string) bool {
	if t.Kind == KindFormatter {
		return slices.Contains(t.Extensions, strings.TrimPrefix(ext, "."))
	}
	if t.Kind == KindDebug {
		return languageID != "" && slices.Contains(t.Adapter.Languages, languageID)
	}
	if _, ok := t.Server.Languages[ext]; ok {
		return true
	}
	return t.Key == strings.ToLower(languageName) || (languageID != "" && t.Key == languageID)
}

var (
	loadOnce sync.Once
	loaded   []Tool
	loadErr  error
)

func Tools() ([]Tool, error) {
	loadOnce.Do(func() { loaded, loadErr = parse(catalogJSON) })
	return loaded, loadErr
}

func parse(data []byte) ([]Tool, error) {
	var f catalogFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("language tools catalog: %w", err)
	}
	tools := make([]Tool, 0, len(f.LSP)+len(f.Debug)+len(f.Formatters))
	for id, e := range f.LSP {
		tools = append(tools, Tool{ID: id, Label: e.Label, Kind: KindLSP, Key: e.Language, Priority: e.Priority, Docs: e.Docs, Detect: e.Detect, Server: e.Server, SemanticTokenTypes: e.SemanticTokenTypes, RootMarkerHints: e.RootMarkerHints, DefaultSettings: e.DefaultSettings})
	}
	for id, e := range f.Debug {
		tools = append(tools, Tool{ID: id, Label: e.Label, Kind: KindDebug, Key: e.Adapter, Docs: e.Docs, Detect: e.Detect, Adapter: e.Config})
	}
	for id, e := range f.Formatters {
		if len(e.Extensions) == 0 || len(strings.Fields(e.Command)) == 0 {
			return nil, fmt.Errorf("formatter %s needs extensions and a command", id)
		}
		tools = append(tools, Tool{ID: id, Label: e.Label, Kind: KindFormatter, Key: e.Extensions[0], Priority: e.Priority, Docs: e.Docs, Formatter: e.Command, Extensions: e.Extensions})
	}

	slices.SortFunc(tools, func(a, b Tool) int {
		if c := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); c != 0 {
			return c
		}
		if a.Kind != b.Kind {
			return int(a.Kind) - int(b.Kind)
		}
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return strings.Compare(a.ID, b.ID)
	})
	return tools, nil
}

// Enabled matches by executable rather than key, so entries written by hand or
// by the dap-* plugins under other adapter names are recognized.
func Enabled(s *config.Settings, t Tool) bool {
	if t.Kind == KindFormatter {
		return len(t.configuredCommand(s)) > 0
	}
	if t.Kind == KindLSP {
		srv, ok := s.LSP.Servers[t.Key]
		return ok && sameExecutable(srv.Command, t.Command())
	}
	for _, a := range s.Debug.Adapters {
		if sameExecutable(a.Command, t.Command()) {
			return true
		}
	}
	return false
}

// Enable replaces the language's server: each language resolves to one.
func Enable(s *config.Settings, t Tool) {
	if t.Kind == KindFormatter {
		enableFormatter(s, t, true)
		return
	}
	if t.Kind == KindLSP {
		if s.LSP.Servers == nil {
			s.LSP.Servers = map[string]config.LSPServerConfig{}
		}
		cfg := clone(t.Server)
		// These are user-only: re-enabling must not wipe them.
		if prev, ok := s.LSP.Servers[t.Key]; ok {
			cfg.Ignore = prev.Ignore
			if sameExecutable(prev.Command, t.Command()) {
				cfg.SemanticTokenTypes = prev.SemanticTokenTypes
				if prev.RootMarkers != nil {
					cfg.RootMarkers = slices.Clone(prev.RootMarkers)
				}
			}
		}
		s.LSP.Servers[t.Key] = cfg
		return
	}
	if Enabled(s, t) {
		return
	}
	if s.Debug.Adapters == nil {
		s.Debug.Adapters = map[string]debugadapter.Config{}
	}
	key := t.Key
	if DebugKeyTaken(s, t) {
		key = t.ID
	}
	s.Debug.Adapters[key] = clone(t.Adapter)
}

// SemanticTokenTypes returns the catalog's mapping for the server's executable
// with the user's own entries on top.
func SemanticTokenTypes(server config.LSPServerConfig) map[string]string {
	types := map[string]string{}
	tools, _ := Tools()
	for _, t := range tools {
		if t.Kind == KindLSP && sameExecutable(server.Command, t.Command()) {
			maps.Copy(types, t.SemanticTokenTypes)
		}
	}
	maps.Copy(types, server.SemanticTokenTypes)
	return types
}

// DebugKeyTaken reports whether t's adapter name holds a different adapter,
// such as a hand-written wrapper, which enabling t must not overwrite.
func DebugKeyTaken(s *config.Settings, t Tool) bool {
	_, taken := s.Debug.Adapters[t.Key]
	return taken
}

func Disable(s *config.Settings, t Tool) {
	if t.Kind == KindFormatter {
		for _, ext := range t.Extensions {
			if sameExecutable(strings.Fields(s.Formatters[ext]), t.Command()) {
				delete(s.Formatters, ext)
			}
		}
		return
	}
	if t.Kind == KindLSP {
		if Enabled(s, t) {
			delete(s.LSP.Servers, t.Key)
		}
		return
	}
	for name, a := range s.Debug.Adapters {
		if sameExecutable(a.Command, t.Command()) {
			delete(s.Debug.Adapters, name)
		}
	}
}

// RootMarkerHints returns the catalog's project markers for the server's
// executable.
func RootMarkerHints(server config.LSPServerConfig) []string {
	command := server.Command
	if len(server.Languages) == 1 && server.Languages[".vue"] == "vue" && sameExecutable(command, []string{"typescript-language-server"}) {
		command = []string{"vue-language-server"}
	}
	tools, _ := Tools()
	for _, t := range tools {
		if t.Kind == KindLSP && len(t.RootMarkerHints) > 0 && sameExecutable(command, t.Command()) {
			return slices.Clone(t.RootMarkerHints)
		}
	}
	return nil
}

// ServerSettings returns the configured settings of a server, or the catalog's
// defaults for its executable when there are none.
func ServerSettings(server config.LSPServerConfig) any {
	if server.Settings != nil {
		return server.Settings
	}
	tools, _ := Tools()
	for _, t := range tools {
		if t.Kind == KindLSP && t.DefaultSettings != nil && sameExecutable(server.Command, t.Command()) {
			return t.DefaultSettings
		}
	}
	return nil
}

func sameExecutable(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return executableName(a[0]) == executableName(b[0])
}

func executableName(path string) string {
	base := strings.ToLower(filepath.Base(path))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		if strings.HasSuffix(base, ext) {
			return strings.TrimSuffix(base, ext)
		}
	}
	return base
}

func clone[T any](v T) T {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return out
}

// EnableMissingFormatter fills unconfigured extensions without replacing custom commands.
func EnableMissingFormatter(s *config.Settings, t Tool) bool {
	return enableFormatter(s, t, false)
}

func enableFormatter(s *config.Settings, t Tool, replace bool) bool {
	if s.Formatters == nil {
		s.Formatters = map[string]string{}
	}
	changed := false
	for _, ext := range t.Extensions {
		if _, taken := s.Formatters[ext]; replace || !taken {
			s.Formatters[ext] = t.Formatter
			changed = true
		}
	}
	return changed
}
