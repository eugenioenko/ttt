package lsp

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
)

// ServerState is what the editor can honestly say about a language server.
// Anything derived from the config alone (the binary exists on disk) is not a
// state: it says nothing about whether the server started or is still alive.
type ServerState int

const (
	ServerStopped ServerState = iota
	ServerStarting
	ServerReady
	ServerFailed
)

type serverStart struct {
	done   chan struct{}
	cancel context.CancelFunc
	client *Client
	// starting holds the client while startup is still running, so a stop can
	// close its stdin and release a blocked startup notification.
	starting atomic.Pointer[Client]
	err      error
	exited   bool
}

type Manager struct {
	servers map[string]*serverStart
	config  *config.LSPSettings
	// base is the persisted configuration last supplied by the caller;
	// config is the effective view (base plus synthetic entries).
	base      *config.LSPSettings
	synthetic map[string]config.LSPServerConfig
	configMu  sync.RWMutex
	mu        sync.Mutex

	// One entry per running client, keyed like servers. State() aggregates
	// them, since the editor shows a single indicator per server.
	states map[string]ServerState
	closed bool

	// OnDiagnostics receives the root of the client that published, so a
	// result can be rejected once the document has moved to another root.
	OnDiagnostics  func(server, root string, client *Client, params PublishDiagnosticsParams)
	OnApplyEdit    func(server string, edit WorkspaceEdit) ApplyWorkspaceEditResult
	OnEditRejected func(server string)
	// OnDiagnosticRefresh is called off the UI goroutine.
	OnDiagnosticRefresh func(server string)
	OnInlayHintRefresh  func(server string)
	// OnSemanticTokensRefresh is called off the UI goroutine.
	OnSemanticTokensRefresh func(server string)

	// OnLog receives server-reported messages. Called from the client's stderr
	// and read-loop goroutines, so the handler must be goroutine-safe.
	OnLog func(server, level, message string)

	// OnStateChange fires when a server's state changes, so the UI can refresh
	// without polling. Called from client goroutines; must be goroutine-safe.
	OnStateChange func()
	OnRootFailed  func(server, root string)

	// LanguageOf names the language of a file no document lookup has named
	// yet. Called from client goroutines; must be goroutine-safe.
	LanguageOf func(path string) string

	// Excludes reports whether the server must ignore a file. Called from
	// client goroutines; must be goroutine-safe.
	Excludes func(server, path string) bool

	languagesMu sync.Mutex
	languages   map[string]string

	// Guarded by mu.
	folders     []string
	sharedRoots map[string]string
	projects    map[string][]string

	markerHints func(config.LSPServerConfig) []string
}

func NewManager(cfg *config.LSPSettings) *Manager {
	// The manager owns a detached copy: callers keep mutating the
	// persisted settings struct in place (ApplySettings), and goroutines
	// reading the effective config must not race those writes.
	base := cloneLSPConfig(cfg)
	return &Manager{
		servers: make(map[string]*serverStart),
		states:  make(map[string]ServerState),
		config:  effectiveLSPConfig(base, nil),
		base:    base,

		sharedRoots: make(map[string]string),
		projects:    make(map[string][]string),
		markerHints: langtools.RootMarkerHints,
	}
}

func cloneLSPConfig(cfg *config.LSPSettings) *config.LSPSettings {
	if cfg == nil {
		return nil
	}
	clone := *cfg
	clone.Servers = maps.Clone(cfg.Servers)
	return &clone
}

// SetSyntheticServers records bundled fallback entries (such as fastnav)
// that belong to the effective configuration only, never to the persisted
// settings. An entry is used only when the persisted settings have no
// server under the same key.
func (m *Manager) SetSyntheticServers(synthetic map[string]config.LSPServerConfig) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.synthetic = maps.Clone(synthetic)
	m.config = effectiveLSPConfig(m.base, m.synthetic)
}

// UpdateConfig replaces the persisted configuration the manager serves
// from. Synthetic entries are re-merged, so a server the user removed
// leaves provider selection while bundled fallbacks stay available.
func (m *Manager) UpdateConfig(cfg *config.LSPSettings) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.base = cloneLSPConfig(cfg)
	m.config = effectiveLSPConfig(m.base, m.synthetic)
}

// effectiveLSPConfig returns a fresh detached copy of base with synthetic
// entries merged under keys the persisted settings do not configure.
func effectiveLSPConfig(base *config.LSPSettings, synthetic map[string]config.LSPServerConfig) *config.LSPSettings {
	if base == nil {
		return nil
	}
	effective := cloneLSPConfig(base)
	if len(synthetic) == 0 {
		return effective
	}
	if effective.Servers == nil {
		effective.Servers = make(map[string]config.LSPServerConfig, len(synthetic))
	}
	for name, srv := range synthetic {
		if _, configured := effective.Servers[name]; !configured {
			effective.Servers[name] = srv
		}
	}
	return effective
}

// serverConfigs returns the effective server map. Installed maps are
// never mutated, so callers may read the snapshot without holding the lock.
func (m *Manager) serverConfigs() map[string]config.LSPServerConfig {
	m.configMu.RLock()
	defer m.configMu.RUnlock()
	if m.config == nil {
		return nil
	}
	return m.config.Servers
}

// clientKey identifies one server process by the root it was initialized in.
// Files under different project roots need their own process: a server roots
// itself at that directory, so a file from another root opened there would be
// analyzed with the wrong project's configuration.
func clientKey(server, workDir string) string {
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}
	return strings.ToLower(server) + "\x00" + filepath.Clean(workDir)
}

func serverForKey(key string) string {
	if i := strings.IndexByte(key, 0); i >= 0 {
		return key[:i]
	}
	return key
}

// State reports the current state of a server. Safe to call from the UI.
func (m *Manager) State(server string) ServerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.serverStateLocked(strings.ToLower(server))
}

// serverStateLocked combines the states of every root of a server: a root
// still starting is the most informative state, then a ready root (the server
// works for that project), then a failure.
func (m *Manager) serverStateLocked(server string) ServerState {
	state := ServerStopped
	for key, s := range m.states {
		if serverForKey(key) != server {
			continue
		}
		switch s {
		case ServerStarting:
			return ServerStarting
		case ServerReady:
			state = ServerReady
		case ServerFailed:
			if state == ServerStopped {
				state = ServerFailed
			}
		}
	}
	return state
}

func (m *Manager) setStateLocked(key string, state ServerState) bool {
	server := serverForKey(key)
	before := m.serverStateLocked(server)
	m.states[key] = state
	return m.serverStateLocked(server) != before
}

func (m *Manager) notifyStateChange(changed bool) {
	if changed && m.OnStateChange != nil {
		m.OnStateChange()
	}
}

func (m *Manager) log(server, level, message string) {
	if m.OnLog != nil {
		m.OnLog(server, level, message)
	}
}

func (m *Manager) ServerConfig(key string) config.LSPServerConfig {
	if cfg, ok := m.serverConfigs()[strings.ToLower(key)]; ok {
		return cfg
	}
	return config.LSPServerConfig{}
}

func (m *Manager) ClientForLanguage(lang, workDir string) (*Client, error) {
	return m.clientForLanguage(lang, workDir, nil)
}

// ClientForLanguageCurrent refuses to start a server once current reports the
// request as stale. The check runs under the manager lock, so a caller whose
// context can change concurrently cannot have a server started for it in
// between. current must not call back into the manager.
func (m *Manager) ClientForLanguageCurrent(lang, workDir string, current func() bool) (*Client, error) {
	return m.clientForLanguage(lang, workDir, current)
}

func (m *Manager) clientForLanguage(lang, workDir string, current func() bool) (*Client, error) {
	server := strings.ToLower(lang)
	key := clientKey(server, workDir)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, fmt.Errorf("language server manager is closed")
	}
	if current != nil && !current() {
		m.mu.Unlock()
		return nil, context.Canceled
	}
	if start, ok := m.servers[key]; ok {
		m.mu.Unlock()
		<-start.done
		m.mu.Lock()
		client, err := start.client, start.err
		if m.servers[key] != start {
			client, err = nil, context.Canceled
		}
		m.mu.Unlock()
		if client != nil {
			m.syncFolders(client, server, workDir)
		}
		return client, err
	}
	serverCfg, ok := m.serverConfigs()[server]
	if !ok || len(serverCfg.Command) == 0 {
		m.mu.Unlock()
		return nil, fmt.Errorf("no LSP server command configured for %q", lang)
	}
	ctx, cancel := context.WithCancel(context.Background())
	start := &serverStart{done: make(chan struct{}), cancel: cancel}
	m.servers[key] = start
	changed := m.setStateLocked(key, ServerStarting)
	m.mu.Unlock()
	m.notifyStateChange(changed)

	client, err := m.startClient(ctx, server, key, lang, workDir, serverCfg, start)
	m.mu.Lock()
	if m.servers[key] != start || m.closed {
		err = context.Canceled
	} else if err == nil && start.exited {
		err = fmt.Errorf("LSP server exited during initialization")
	}
	if err != nil && client != nil {
		m.mu.Unlock()
		client.Close()
		<-client.conn.Done()
		client = nil
		m.mu.Lock()
	}
	start.starting.Store(nil)
	start.client, start.err = client, err
	changed = false
	failed := false
	if m.servers[key] == start && !m.closed {
		state := ServerReady
		if err != nil {
			state = ServerFailed
			failed = true
		}
		changed = m.setStateLocked(key, state)
	}
	close(start.done)
	m.mu.Unlock()
	cancel()
	m.notifyStateChange(changed)
	if failed && m.OnRootFailed != nil {
		m.OnRootFailed(server, workDir)
	}
	if client != nil {
		m.syncFolders(client, server, workDir)
	}
	return client, err
}

func (m *Manager) startClient(ctx context.Context, server, key, lang, workDir string, serverCfg config.LSPServerConfig, start *serverStart) (*Client, error) {
	slog.Info("lsp starting server", "language", lang, "root", workDir, "command", serverCfg.Command)
	m.log(server, "info", "starting "+strings.Join(serverCfg.Command, " "))

	client, err := NewClient(serverCfg.Command, workDir, ClientHooks{
		OnProjectStateChange: func() { m.notifyStateChange(true) },
		OnLog:                func(level, message string) { m.log(server, level, message) },
		OnExit: func() {
			if m.forget(key, start) && m.OnRootFailed != nil {
				m.OnRootFailed(server, workDir)
			}
		},
	})
	if err != nil {
		m.log(server, "error", err.Error())
		return nil, fmt.Errorf("start LSP for %s: %w", lang, err)
	}
	start.starting.Store(client)
	client.configure(serverCfg.InitializationOptions, langtools.ServerSettings(serverCfg))
	if ms := int64(serverCfg.InitializationTimeout); ms > 0 && ms <= int64((1<<63-1)/time.Millisecond) {
		client.initializationTimeout = time.Duration(ms) * time.Millisecond
	}
	client.OnDiagnostics = func(params PublishDiagnosticsParams) {
		if m.OnDiagnostics != nil && m.acceptsDiagnostics(server, URIToPath(params.URI)) {
			m.OnDiagnostics(server, workDir, client, params)
		}
	}
	client.OnApplyEdit = func(edit WorkspaceEdit) ApplyWorkspaceEditResult {
		if !m.OwnsEdit(server, edit) {
			if m.OnEditRejected != nil {
				m.OnEditRejected(server)
			}
			return ApplyWorkspaceEditResult{FailureReason: "server does not own every edited file"}
		}
		if m.OnApplyEdit != nil {
			return m.OnApplyEdit(server, edit)
		}
		return ApplyWorkspaceEditResult{FailureReason: "workspace edits are not supported"}
	}
	client.OnDiagnosticRefresh = func() {
		if m.OnDiagnosticRefresh != nil {
			m.OnDiagnosticRefresh(server)
		}
	}
	client.OnInlayHintRefresh = func() {
		if m.OnInlayHintRefresh != nil {
			m.OnInlayHintRefresh(server)
		}
	}
	client.OnSemanticTokensRefresh = func() {
		if m.OnSemanticTokensRefresh != nil {
			m.OnSemanticTokensRefresh(server)
		}
	}

	client.workspaceFolders = workspaceFoldersOf(m.startFolders(server, workDir))
	rootURI := FileURI(workDir)
	if err := client.initialize(ctx, rootURI); err != nil {
		m.log(server, "error", "initialize failed: "+err.Error())
		return client, fmt.Errorf("initialize LSP for %s: %w", lang, err)
	}
	if isRoslynServer(server, serverCfg.Command) {
		// Discovery walks the whole tree, so a stop during startup must end it
		// rather than wait for the walk to finish.
		if err := client.OpenRoslynWorkspace(ctx, workDir); err != nil {
			m.log(server, "error", "open workspace: "+err.Error())
			return client, fmt.Errorf("open Roslyn workspace for %s: %w", lang, err)
		}
	}

	m.log(server, "info", "ready")
	return client, nil
}

func (m *Manager) forget(key string, start *serverStart) bool {
	failed := false
	m.mu.Lock()
	changed := false
	if m.servers[key] == start {
		start.exited = true
		if start.client != nil {
			failed = true
			start.client = nil
			start.err = fmt.Errorf("LSP server %s exited; restart it to retry", key)
			changed = m.setStateLocked(key, ServerFailed)
		}
	}
	m.mu.Unlock()
	m.notifyStateChange(changed)
	return failed
}

// A server can publish workspace diagnostics before initialization finishes.
func (m *Manager) IsCurrentClient(server, root string, client *Client) bool {
	key := clientKey(server, root)
	m.mu.Lock()
	defer m.mu.Unlock()
	start := m.servers[key]
	return client != nil && !m.closed && start != nil && !start.exited &&
		(start.client == client || start.starting.Load() == client)
}

// ReadyClient never starts a server or waits for initialization. With a
// workDir it returns that root's client; without one, any ready client of the
// server. Capabilities can vary by root.
func (m *Manager) ReadyClient(key string, workDir ...string) *Client {
	server := strings.ToLower(key)
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(workDir) > 0 && workDir[0] != "" {
		if start := m.servers[clientKey(server, workDir[0])]; start != nil {
			return start.client
		}
		return nil
	}
	keys := make([]string, 0, len(m.servers))
	for k := range m.servers {
		if serverForKey(k) == server {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if client := m.servers[k].client; client != nil {
			return client
		}
	}
	return nil
}

// CompletionTriggerCharacters returns the characters serverKey advertises as
// completion triggers, or none while it is not running.
func (m *Manager) CompletionTriggerCharacters(serverKey, root string) []string {
	if client := m.ReadyClient(serverKey, root); client != nil {
		return client.CompletionTriggerCharacters()
	}
	return nil
}

func (m *Manager) ResolveLanguage(filePath, languageName string) (serverKey, languageID string, ok bool) {
	providers := m.Providers(filePath, languageName)
	if len(providers) == 0 {
		return "", "", false
	}
	return providers[0].Server, providers[0].LanguageID, true
}

type Provider struct {
	Server, LanguageID string
}

// Providers lists the servers attached to a file, owner first. The owner
// answers every feature; the others contribute completions and diagnostics.
func (m *Manager) Providers(filePath, languageName string) []Provider {
	m.languagesMu.Lock()
	if languageName == "" {
		delete(m.languages, filePath)
	} else {
		if m.languages == nil {
			m.languages = map[string]string{}
		}
		m.languages[filePath] = languageName
	}
	m.languagesMu.Unlock()
	return m.providers(filePath, languageName)
}

func (m *Manager) ConfiguredServers() []string {
	configs := m.serverConfigs()
	servers := make([]string, 0, len(configs))
	for key, cfg := range configs {
		if len(cfg.Command) != 0 {
			servers = append(servers, key)
		}
	}
	sort.Slice(servers, func(i, j int) bool { return m.serverBefore(servers[i], servers[j]) })
	return servers
}

// documentProviders serves server messages, which name a file only by URI, so
// they reach the same servers the file's own requests do.
func (m *Manager) documentProviders(path string) []Provider {
	m.languagesMu.Lock()
	languageName, ok := m.languages[path]
	m.languagesMu.Unlock()
	if !ok && m.LanguageOf != nil {
		languageName = m.LanguageOf(path)
	}
	return m.providers(path, languageName)
}

// A server attaches through an extension it lists or a key equal to the
// language name, and both kinds share the file. Map iteration must not decide
// which server owns a file, so providers are sorted by order, then by key.
func (m *Manager) providers(filePath, languageName string) []Provider {
	ext := strings.ToLower(filepath.Ext(filePath))
	key := strings.ToLower(languageName)
	var providers []Provider
	for name, cfg := range m.serverConfigs() {
		if m.excludes(name, filePath) {
			continue
		}
		if langID, found := cfg.Languages[ext]; found && ext != "" {
			providers = append(providers, Provider{name, langID})
		} else if key != "" && name == key {
			providers = append(providers, Provider{name, key})
		}
	}
	sort.Slice(providers, func(i, j int) bool { return m.serverBefore(providers[i].Server, providers[j].Server) })
	return providers
}

func (m *Manager) serverBefore(a, b string) bool {
	configs := m.serverConfigs()
	first, second := configs[a].Order, configs[b].Order
	if first != second {
		return first < second
	}
	return a < b
}

func (m *Manager) acceptsDiagnostics(server, path string) bool {
	providers := m.documentProviders(path)
	for _, p := range providers {
		if p.Server == server {
			return true
		}
	}
	// Workspace diagnostics can include files with no configured extension,
	// but never files this server is configured to ignore.
	return len(providers) == 0 && !m.excludes(server, path)
}

func (m *Manager) ownsDocument(server, path string) bool {
	providers := m.documentProviders(path)
	return len(providers) == 0 || providers[0].Server == server
}

func (m *Manager) excludes(server, path string) bool {
	return m.Excludes != nil && m.Excludes(server, path)
}

// OwnsEdit follows WorkspaceEdit.TextEdits: Changes is ignored when
// DocumentChanges is present, so it must not decide ownership either.
func (m *Manager) OwnsEdit(server string, edit WorkspaceEdit) bool {
	if edit.DocumentChanges == nil {
		for uri := range edit.Changes {
			if !m.ownsDocument(server, URIToPath(uri)) {
				return false
			}
		}
		return true
	}
	for _, change := range edit.DocumentChanges {
		if change.Kind == "" && !m.ownsDocument(server, URIToPath(change.TextDocument.URI)) {
			return false
		}
	}
	return true
}

var shutdownTimeout = 3 * time.Second

// Stop returns only after the old read loop has exited, so callers can rely on
// no message from the stopped server being delivered afterwards.
func (m *Manager) Stop(key string) bool {
	server := strings.ToLower(key)
	m.mu.Lock()
	before := m.serverStateLocked(server)
	m.forgetSharedRootLocked(server)
	starts := make(map[string]*serverStart)
	for k, start := range m.servers {
		if serverForKey(k) != server {
			continue
		}
		starts[k] = start
		delete(m.servers, k)
		delete(m.states, k)
	}
	changed := m.serverStateLocked(server) != before
	m.mu.Unlock()
	if len(starts) == 0 {
		return false
	}
	stopStarts(starts)
	m.notifyStateChange(changed)
	m.log(server, "info", "stopped")
	return true
}

// StopIdle stops the client rooted at workDir if idle still reports it unused.
// idle runs under the manager lock, so a lookup cannot hand that client to a
// caller between the check and the stop; idle must not call back into the
// manager.
func (m *Manager) StopIdle(server, workDir string, idle func() bool) bool {
	key := clientKey(server, workDir)
	server = serverForKey(key)
	m.mu.Lock()
	start, ok := m.servers[key]
	if !ok || m.closed || !idle() {
		m.mu.Unlock()
		return false
	}
	before := m.serverStateLocked(server)
	if m.sharedRoots[server] == workDir {
		m.forgetSharedRootLocked(server)
	}
	delete(m.servers, key)
	delete(m.states, key)
	changed := m.serverStateLocked(server) != before
	m.mu.Unlock()
	stopStart(key, start)
	m.notifyStateChange(changed)
	m.log(server, "info", "stopped idle server for "+workDir)
	return true
}

func stopStarts(starts map[string]*serverStart) {
	var wg sync.WaitGroup
	for key, start := range starts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stopStart(key, start)
		}()
	}
	wg.Wait()
}

func stopStart(key string, start *serverStart) {
	start.cancel()
	// Cancellation releases initialize, but not a startup notification blocked
	// on a server that stopped reading stdin. Close the in-flight client so the
	// write fails before waiting for startup to finish.
	if client := start.starting.Load(); client != nil {
		select {
		case <-start.done:
			// Startup finished; its client is stopped gracefully below.
		default:
			client.Close()
		}
	}
	<-start.done
	if start.client != nil {
		stopClient(key, start.client)
	}
}

func stopClient(key string, client *Client) {
	done := make(chan struct{})
	go func() {
		if err := client.Shutdown(); err != nil {
			slog.Debug("lsp shutdown error", "language", key, "err", err)
			client.Close()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownTimeout):
		slog.Debug("lsp shutdown timeout, killing", "language", key)
		client.Close()
	}
	select {
	case <-client.conn.Done():
	case <-time.After(shutdownTimeout):
	}
}

func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.closed = true
	servers := m.servers
	m.servers = make(map[string]*serverStart)
	m.states = make(map[string]ServerState)
	m.mu.Unlock()
	stopStarts(servers)
	m.notifyStateChange(len(servers) > 0)
}
