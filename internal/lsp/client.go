package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
)

type Client struct {
	cmd        *exec.Cmd
	conn       *jsonrpc.Conn
	stdin      io.Closer
	closing    atomic.Bool
	waitOnce   sync.Once
	stderrDone chan struct{}
	waitDone   chan struct{}

	// Per server from lsp.servers, sent during initialize.
	initializationOptions any
	settings              any

	folderSyncMu        sync.Mutex
	foldersMu           sync.Mutex
	folderRegistrations map[string]bool
	workspaceFolders    []WorkspaceFolder
	folderChanges       bool

	initializationTimeout time.Duration

	hover              bool
	codeActions        CodeActionOptions
	locationProviders  map[string]BoolOrObject
	references         bool
	documentSymbols    bool
	completionProvider *CompletionOptions
	completionRejected atomic.Bool
	signatureHelp      *SignatureHelpOptions
	diagnosticProvider *DiagnosticOptions
	inlayHints         bool
	inlayHintResolve   bool
	codeLens           bool
	codeLensResolve    bool
	semanticTokens     *SemanticTokensOptions
	formatting         bool
	rangeFormatting    bool

	hooks ClientHooks

	OnDiagnostics       func(params PublishDiagnosticsParams)
	OnDiagnosticRefresh func()
	OnInlayHintRefresh  func()
	OnCodeLensRefresh   func()
	// OnSemanticTokensRefresh fires when a server asks for its semantic tokens
	// to be requested again, usually after its configuration changed.
	OnSemanticTokensRefresh func()
	OnApplyEdit             func(edit WorkspaceEdit) ApplyWorkspaceEditResult
}

// ClientHooks are passed to NewClient rather than assigned afterwards: the
// stderr and read-loop goroutines start inside NewClient, and a server that
// dies immediately would otherwise report its exit before the caller had a
// chance to install the handler.
type ClientHooks struct {
	// OnLog receives server-reported messages.
	OnLog func(level, message string)
	// OnExit fires when the server goes away without ttt asking it to.
	OnExit func()
}

const CodeServerCancelled = -32802

func NewClient(command []string, workDir string, hooks ClientHooks) (*Client, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = workDir

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", command[0], err)
	}

	c := &Client{
		cmd:        cmd,
		hooks:      hooks,
		stderrDone: make(chan struct{}),
		waitDone:   make(chan struct{}),
	}
	c.connect(stdout, stdin)
	go func() {
		defer close(c.stderrDone)
		c.drainStderr(stderr)
	}()
	return c, nil
}

func newClient(r io.Reader, w io.Writer, hooks ClientHooks) *Client {
	c := &Client{hooks: hooks}
	c.connect(r, w)
	return c
}

// Time only the write, so waiting for a slow reply never kills the server.
type serverInput struct {
	io.Writer
	client  *Client
	timeout time.Duration
}

func (w serverInput) Write(p []byte) (int, error) {
	timer := time.AfterFunc(w.timeout, w.abort)
	n, err := w.Writer.Write(p)
	if !timer.Stop() {
		return n, os.ErrDeadlineExceeded
	}
	if err != nil {
		w.abort()
	}
	return n, err
}

func (w serverInput) abort() {
	// A broken pipe can leave stdout open. Make the manager observe the exit.
	if c := w.client; c.cmd != nil {
		_ = c.cmd.Process.Kill()
		c.wait()
	} else {
		w.client.Close()
	}
}

func (c *Client) connect(r io.Reader, w io.Writer) {
	c.configure(nil, nil)
	// Closing stdin is the only way to release a write blocked on a server
	// that stopped reading, so keep it when the transport supports it.
	if closer, ok := w.(io.Closer); ok {
		c.stdin = closer
		w = serverInput{w, c, requestTimeout}
	}
	c.conn = jsonrpc.NewConn(r, w, jsonrpc.Options{
		OnNotification: c.handleNotification,
		OnRequest:      c.answer,
		OnCancel:       c.cancelRequest,
		OnClose:        c.handleClose,
		MaxMessageSize: maxMessageSize,
		MaxBadMessages: 10,
		OnBadMessage: func(err error) {
			c.log("warn", "skipped "+err.Error())
		},
	})
}

func (c *Client) log(level, message string) {
	if c.hooks.OnLog != nil {
		c.hooks.OnLog(level, message)
	}
}

// drainStderr surfaces what a server reports about itself. A server that fails
// to start, crashes, or rejects its config explains why on stderr and nowhere
// else, so without this the user sees only silent absence of LSP features.
// Level is "info" because servers vary in how much routine chatter they emit
// here; genuine failures are reported by handleClose.
func (c *Client) drainStderr(r io.ReadCloser) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			c.log("info", line)
		}
	}
}

func (c *Client) handleClose(err error) {
	if c.closing.Load() {
		return
	}
	c.log("error", "server exited unexpectedly: "+err.Error())
	if c.cmd != nil {
		_ = c.cmd.Process.Kill()
		// Wait closes the stderr pipe, so reap only once drainStderr has
		// logged the server's last lines.
		go func() {
			if c.stderrDone != nil {
				// A descendant may keep stderr open after the server is
				// killed; do not let that block reaping forever.
				select {
				case <-c.stderrDone:
				case <-time.After(5 * time.Second):
				}
			}
			c.wait()
		}()
	}
	if c.hooks.OnExit != nil {
		c.hooks.OnExit()
	}
}

func (c *Client) handleNotification(method string, params json.RawMessage) {
	slog.Debug("lsp notification", "method", method)
	if method == "textDocument/publishDiagnostics" && c.OnDiagnostics != nil {
		var p PublishDiagnosticsParams
		if err := json.Unmarshal(params, &p); err == nil {
			c.OnDiagnostics(p)
		}
	}
}

// answer replies to a server request; TypeScript 7's native server handles
// nothing else until its requests are answered.
func (c *Client) answer(method string, params json.RawMessage) (any, error) {
	slog.Debug("lsp server request", "method", method)
	switch method {
	case "workspace/workspaceFolders":
		return c.currentWorkspaceFolders(), nil
	case "workspace/configuration":
		var p ConfigurationParams
		_ = json.Unmarshal(params, &p)
		result := make([]any, len(p.Items))
		for i, item := range p.Items {
			result[i] = configurationSection(c.settings, item.Section)
		}
		return result, nil
	case "workspace/applyEdit":
		var p ApplyWorkspaceEditParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("parse workspace/applyEdit params: %w", err)
		}
		if c.OnApplyEdit == nil {
			return ApplyWorkspaceEditResult{FailureReason: "workspace edits are not supported"}, nil
		}
		return c.OnApplyEdit(p.Edit), nil
	case "client/registerCapability":
		c.registerCapabilities(params)
		return nil, nil
	case "client/unregisterCapability":
		c.unregisterCapabilities(params)
		return nil, nil
	case "workspace/diagnostic/refresh":
		if c.OnDiagnosticRefresh != nil {
			c.OnDiagnosticRefresh()
		}
		return nil, nil
	case "workspace/inlayHint/refresh":
		if c.OnInlayHintRefresh != nil {
			c.OnInlayHintRefresh()
		}
		return nil, nil
	case "workspace/codeLens/refresh":
		if c.OnCodeLensRefresh != nil {
			c.OnCodeLensRefresh()
		}
		return nil, nil
	case "workspace/semanticTokens/refresh":
		if c.OnSemanticTokensRefresh != nil {
			c.OnSemanticTokensRefresh()
		}
		return nil, nil
	}
	return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "method not supported: " + method}
}

func (c *Client) cancelRequest(id int) {
	// A server not reading stdin must not prevent cancellation from returning.
	go func() {
		_ = c.notify("$/cancelRequest", struct {
			ID int `json:"id"`
		}{ID: id})
	}()
}

func (c *Client) call(method string, params any) (json.RawMessage, error) {
	return c.callContext(context.Background(), method, params)
}

func (c *Client) callContext(ctx context.Context, method string, params any) (json.RawMessage, error) {
	timeout := requestTimeout
	if method == "initialize" {
		timeout = defaultInitializationTimeout
		if c.initializationTimeout > 0 {
			timeout = c.initializationTimeout
		}
	}
	timeoutCtx, cancel := context.WithTimeoutCause(ctx, timeout, errRequestTimeout)
	defer cancel()
	result, err := c.conn.Call(timeoutCtx, method, params)
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(timeoutCtx), errRequestTimeout) {
		return nil, fmt.Errorf("LSP request %s timed out", method)
	}
	return result, err
}

var requestTimeout = 10 * time.Second

// Above what real servers send, so a normal message is never rejected, while a
// bogus Content-Length ends the connection instead of crashing the editor.
const maxMessageSize = 64 << 20

func WithRequestTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, requestTimeout)
}

var defaultInitializationTimeout = 30 * time.Second

var errRequestTimeout = errors.New("lsp request timeout")

func (c *Client) notify(method string, params any) error {
	return c.conn.Notify(method, params)
}

// notifyContext sends a notification unless ctx ends first. A server that stops
// reading stdin leaves the write blocked on a full pipe, which no context can
// interrupt, so cancellation closes the client to release it.
func (c *Client) notifyContext(ctx context.Context, method string, params any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sent := make(chan error, 1)
	go func() { sent <- c.notify(method, params) }()
	select {
	case err := <-sent:
		return err
	case <-ctx.Done():
		c.Close()
		if err := <-sent; err != nil {
			slog.Debug("lsp notification failed after cancellation", "method", method, "error", err)
		}
		return ctx.Err()
	}
}

func isNullResult(result json.RawMessage) bool {
	return len(result) == 0 || string(result) == "null"
}

func (c *Client) Initialize(rootURI string) error {
	return c.initialize(context.Background(), rootURI)
}

// configure sets the server specific initializationOptions and settings from
// lsp.servers. It must run before initialize, which sends both.
func (c *Client) configure(initializationOptions, settings any) {
	c.initializationOptions = initializationOptions
	c.settings = settings
}

// configurationSection answers one workspace/configuration item: the dotted
// section path is looked up in settings, an empty section is all of them, and a
// missing section is null so the server falls back to its own defaults.
func configurationSection(settings any, section string) any {
	if settings == nil {
		return nil
	}
	if section == "" {
		return settings
	}
	cur := settings
	for _, part := range strings.Split(section, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = obj[part]; !ok {
			return nil
		}
	}
	return cur
}

func (c *Client) initialize(ctx context.Context, rootURI string) error {
	// Pyright ignores rootUri and otherwise opens a default workspace without project settings.
	c.foldersMu.Lock()
	if len(c.workspaceFolders) == 0 && rootURI != "" {
		c.workspaceFolders = []WorkspaceFolder{{URI: rootURI, Name: filepath.Base(URIToPath(rootURI))}}
	}
	c.foldersMu.Unlock()
	result, err := c.callContext(ctx, "initialize", InitializeParams{
		WorkspaceFolders:      c.currentWorkspaceFolders(),
		ProcessID:             os.Getpid(),
		RootURI:               rootURI,
		InitializationOptions: c.initializationOptions,
		Capabilities: ClientCapabilities{
			TextDocument: &TextDocumentClientCapabilities{
				Hover: &HoverClientCapabilities{ContentFormat: []string{"markdown", "plaintext"}},
				SignatureHelp: &SignatureHelpClientCapabilities{
					SignatureInformation: SignatureInformationClientCapabilities{
						ParameterInformation: ParameterInformationClientCapabilities{LabelOffsetSupport: true},
					},
				},
				References:     &ReferenceClientCapabilities{},
				Definition:     LocationClientCapabilities{LinkSupport: true},
				Implementation: LocationClientCapabilities{LinkSupport: true},
				TypeDefinition: LocationClientCapabilities{LinkSupport: true},
				Completion: &CompletionClientCapabilities{
					CompletionItem: &CompletionItemClientCapabilities{
						SnippetSupport: false,
						ResolveSupport: &CompletionItemResolveSupport{
							Properties: []string{"additionalTextEdits"},
						},
					},
				},
				PublishDiagnostics: &PublishDiagnosticsClientCapabilities{},
				DocumentSymbol: &DocumentSymbolClientCapabilities{
					HierarchicalDocumentSymbolSupport: true,
				},
				CodeAction: &CodeActionClientCapabilities{
					CodeActionLiteralSupport: &CodeActionLiteralSupport{
						CodeActionKind: CodeActionKindCapabilities{ValueSet: []string{
							"", "quickfix", "refactor", "refactor.extract", "refactor.inline",
							"refactor.rewrite", "source", "source.organizeImports", "source.fixAll",
						}},
					},
				},
				Diagnostic: &DiagnosticClientCapabilities{},
				InlayHint: &InlayHintClientCapabilities{
					ResolveSupport: &InlayHintResolveSupport{Properties: []string{"tooltip", "label.tooltip"}},
				},
				SemanticTokens: &SemanticTokensClientCapabilities{
					Requests:       SemanticTokensRequests{Full: true},
					TokenTypes:     SemanticTokenTypes(),
					TokenModifiers: []string{"readonly", "defaultLibrary"},
					Formats:        []string{"relative"},
				},
				CodeLens: &CodeLensClientCapabilities{
					ResolveSupport: &CodeLensResolveSupport{Properties: []string{"command"}},
				},
			},
			Workspace: &WorkspaceClientCapabilities{
				WorkspaceFolders: true,
				ApplyEdit:        true,
				Configuration:    true,
				ExecuteCommand: &ExecuteCommandClientCapabilities{
					DynamicRegistration: false,
				},
				Diagnostics:    &DiagnosticWorkspaceClientCapabilities{RefreshSupport: true},
				InlayHint:      &InlayHintWorkspaceClientCapabilities{RefreshSupport: true},
				SemanticTokens: &SemanticTokensWorkspaceClientCapabilities{RefreshSupport: true},
				CodeLens:       &CodeLensWorkspaceClientCapabilities{RefreshSupport: true},
			},
		},
	})
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	var initResult InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		return fmt.Errorf("parse initialize result: %w", err)
	}
	slog.Debug("lsp initialized", "capabilities", initResult.Capabilities)

	caps := initResult.Capabilities
	c.locationProviders = map[string]BoolOrObject{
		"textDocument/definition":     caps.DefinitionProvider,
		"textDocument/implementation": caps.ImplementationProvider,
		"textDocument/typeDefinition": caps.TypeDefinitionProvider,
	}
	c.foldersMu.Lock()
	c.folderChanges = bool(caps.Workspace.WorkspaceFolders.ChangeNotifications)
	c.foldersMu.Unlock()
	c.hover = bool(caps.HoverProvider)
	c.codeActions = caps.CodeActionProvider
	c.references = bool(caps.ReferencesProvider)
	c.documentSymbols = bool(caps.DocumentSymbolProvider)
	c.completionProvider = caps.CompletionProvider
	c.signatureHelp = caps.SignatureHelpProvider
	c.diagnosticProvider = caps.DiagnosticProvider
	c.inlayHints = caps.InlayHintProvider.Supported
	c.inlayHintResolve = caps.InlayHintProvider.ResolveProvider
	c.codeLens = caps.CodeLensProvider.Enabled
	c.codeLensResolve = c.codeLens && caps.CodeLensProvider.ResolveProvider
	c.semanticTokens = nil
	if p := caps.SemanticTokensProvider; p != nil && bool(p.Full) && len(p.Legend.TokenTypes) > 0 {
		c.semanticTokens = p
	}
	c.formatting = bool(caps.DocumentFormattingProvider)
	c.rangeFormatting = bool(caps.DocumentRangeFormattingProvider)

	if err := c.notify("initialized", struct{}{}); err != nil {
		return err
	}
	// Servers that read settings only on this notification (for example
	// typescript-language-server) need it before the first document opens.
	if c.settings != nil {
		return c.notify("workspace/didChangeConfiguration", DidChangeConfigurationParams{Settings: c.settings})
	}
	return nil
}

func (c *Client) DidOpen(uri, languageID, text string) error {
	return c.notify("textDocument/didOpen", DidOpenTextDocumentParams{
		TextDocument: TextDocumentItem{
			URI:        uri,
			LanguageID: languageID,
			Version:    1,
			Text:       text,
		},
	})
}

func (c *Client) DidChange(uri, text string, version int) error {
	return c.notify("textDocument/didChange", DidChangeTextDocumentParams{
		TextDocument: VersionedTextDocumentIdentifier{
			URI:     uri,
			Version: version,
		},
		ContentChanges: []TextDocumentContentChangeEvent{{Text: text}},
	})
}

func (c *Client) DidSave(uri, text string) error {
	return c.notify("textDocument/didSave", DidSaveTextDocumentParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Text:         text,
	})
}

func (c *Client) DidClose(uri string) error {
	return c.notify("textDocument/didClose", DidCloseTextDocumentParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
	})
}

// AcceptsCompletion is true until the server rejects a request. The HTML, CSS
// and JSON servers answer but do not advertise completion to a client without
// snippet support.
func (c *Client) AcceptsCompletion() bool {
	return !c.completionRejected.Load()
}

func (c *Client) CompletionTriggerCharacters() []string {
	if c.completionProvider == nil {
		return nil
	}
	return c.completionProvider.TriggerCharacters
}

func (c *Client) TriggersSignatureHelp(ch string, active bool) bool {
	opts := c.signatureHelp
	if opts == nil {
		return false
	}
	if len(opts.TriggerCharacters) == 0 && (ch == "(" || ch == ",") {
		return true
	}
	return slices.Contains(opts.TriggerCharacters, ch) || active && slices.Contains(opts.RetriggerCharacters, ch)
}

func (c *Client) SupportsPullDiagnostics() bool {
	return c.diagnosticProvider != nil
}

func (c *Client) InterFileDependencies() bool {
	return c.diagnosticProvider != nil && c.diagnosticProvider.InterFileDependencies
}

func (c *Client) SupportsInlayHints() bool {
	return c.inlayHints
}

// SupportsSemanticTokens reports whether the server offers full-document
// semantic tokens with a usable legend.
func (c *Client) SupportsSemanticTokens() bool {
	return c.semanticTokens != nil
}

func (c *Client) SemanticTokenLegend() SemanticTokensLegend {
	if c.semanticTokens == nil {
		return SemanticTokensLegend{}
	}
	return c.semanticTokens.Legend
}

// SemanticTokens asks for every token of the document. A server that did not
// advertise support is never asked, as the protocol requires.
func (c *Client) SemanticTokens(ctx context.Context, uri string) (SemanticTokens, error) {
	if c.semanticTokens == nil {
		return SemanticTokens{}, nil
	}
	result, err := c.callContext(ctx, "textDocument/semanticTokens/full", SemanticTokensParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
	})
	if err != nil || isNullResult(result) {
		return SemanticTokens{}, err
	}
	var tokens SemanticTokens
	if err := json.Unmarshal(result, &tokens); err != nil {
		return SemanticTokens{}, fmt.Errorf("parse semanticTokens result: %w", err)
	}
	return tokens, nil
}

func (c *Client) SupportsInlayHintResolve() bool {
	return c.inlayHints && c.inlayHintResolve
}

func (c *Client) SupportsCodeLens() bool {
	return c.codeLens
}

func (c *Client) SupportsCodeLensResolve() bool {
	return c.codeLensResolve
}

func (c *Client) SupportsHover() bool             { return c.hover }
func (c *Client) SupportsCodeActions() bool       { return c.codeActions.Enabled }
func (c *Client) SupportsCodeActionResolve() bool { return c.codeActions.ResolveProvider }

func (c *Client) SupportsReferences() bool      { return c.references }
func (c *Client) SupportsDocumentSymbols() bool { return c.documentSymbols }

func (c *Client) SupportsFormatting() bool {
	return c.formatting
}

func (c *Client) SupportsRangeFormatting() bool {
	return c.rangeFormatting
}

// InlayHints asks for the annotations the server draws inside r. A server that
// did not advertise support is never asked, as the protocol requires.
func (c *Client) InlayHints(ctx context.Context, uri string, r Range) ([]InlayHint, error) {
	if !c.inlayHints {
		return nil, nil
	}
	result, err := c.callContext(ctx, "textDocument/inlayHint", InlayHintParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Range:        r,
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var hints []InlayHint
	if err := json.Unmarshal(result, &hints); err != nil {
		return nil, fmt.Errorf("parse inlayHint result: %w", err)
	}
	return hints, nil
}

// ResolveInlayHint asks the server to fill in what it left out of a hint it
// returned, such as its label or tooltip. It is only sent to a server that
// advertised resolveProvider.
func (c *Client) ResolveInlayHint(ctx context.Context, hint InlayHint) (*InlayHint, error) {
	result, err := c.callContext(ctx, "inlayHint/resolve", hint)
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var resolved InlayHint
	if err := json.Unmarshal(result, &resolved); err != nil {
		return nil, fmt.Errorf("parse inlayHint resolve result: %w", err)
	}
	return &resolved, nil
}

// CodeLenses asks for the actions the server shows on the document's lines. A
// server that did not advertise support is never asked, as the protocol
// requires.
func (c *Client) CodeLenses(ctx context.Context, uri string) ([]CodeLens, error) {
	if !c.codeLens {
		return nil, nil
	}
	result, err := c.callContext(ctx, "textDocument/codeLens", CodeLensParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var lenses []CodeLens
	if err := json.Unmarshal(result, &lenses); err != nil {
		return nil, fmt.Errorf("parse codeLens result: %w", err)
	}
	return lenses, nil
}

// ResolveCodeLens asks the server to fill in the command of a lens it returned
// unresolved. It is only sent to a server that advertised resolveProvider.
func (c *Client) ResolveCodeLens(ctx context.Context, lens CodeLens) (*CodeLens, error) {
	result, err := c.callContext(ctx, "codeLens/resolve", lens)
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var resolved CodeLens
	if err := json.Unmarshal(result, &resolved); err != nil {
		return nil, fmt.Errorf("parse codeLens resolve result: %w", err)
	}
	return &resolved, nil
}

// ok is false for an "unchanged" report, whose diagnostics the caller should
// keep.
func (c *Client) Diagnostic(ctx context.Context, uri string) (diags []Diagnostic, ok bool, err error) {
	params := DocumentDiagnosticParams{TextDocument: TextDocumentIdentifier{URI: uri}}
	if c.diagnosticProvider != nil {
		params.Identifier = c.diagnosticProvider.Identifier
	}
	result, err := c.callContext(ctx, "textDocument/diagnostic", params)
	if err != nil {
		if shouldRetrigger(err) {
			return nil, false, fmt.Errorf("%w: %w", ErrRetriggerDiagnostic, err)
		}
		return nil, false, err
	}
	var report DocumentDiagnosticReport
	if err := json.Unmarshal(result, &report); err != nil {
		return nil, false, fmt.Errorf("parse diagnostic result: %w", err)
	}
	switch report.Kind {
	case "full":
		return report.Items, true, nil
	case "unchanged":
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("unknown diagnostic report kind %q", report.Kind)
	}
}

var ErrRetriggerDiagnostic = errors.New("server asked to retrigger the diagnostic pull")

func shouldRetrigger(err error) bool {
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != CodeServerCancelled {
		return false
	}
	var data struct {
		RetriggerRequest bool `json:"retriggerRequest"`
	}
	return json.Unmarshal(rpcErr.Data, &data) == nil && data.RetriggerRequest
}

func (c *Client) Completion(ctx context.Context, uri string, line, col int, trigger *CompletionContext) ([]CompletionItem, error) {
	result, err := c.callContext(ctx, "textDocument/completion", CompletionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
		Context:      trigger,
	})
	if rpcErr := (*jsonrpc.Error)(nil); errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeMethodNotFound {
		c.completionRejected.Store(true)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var list CompletionList
	if err := json.Unmarshal(result, &list); err != nil {
		var items []CompletionItem
		if err2 := json.Unmarshal(result, &items); err2 != nil {
			return nil, fmt.Errorf("parse completion result: %w", err)
		}
		return items, nil
	}
	return list.Items, nil
}

func (c *Client) SupportsCompletionResolve() bool {
	// Older servers can handle resolve without advertising the optional flag.
	opts := c.completionProvider
	return opts != nil && (opts.ResolveProvider == nil || *opts.ResolveProvider)
}

func (c *Client) ResolveCompletion(ctx context.Context, item CompletionItem) (*CompletionItem, error) {
	result, err := c.callContext(ctx, "completionItem/resolve", item)
	if err != nil {
		return nil, err
	}
	var resolved CompletionItem
	if err := json.Unmarshal(result, &resolved); err != nil {
		return nil, fmt.Errorf("parse resolve result: %w", err)
	}
	return &resolved, nil
}

func (c *Client) SignatureHelp(ctx context.Context, uri string, line, col int) (*SignatureHelp, error) {
	result, err := c.callContext(ctx, "textDocument/signatureHelp", SignatureHelpParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var sig SignatureHelp
	if err := json.Unmarshal(result, &sig); err != nil {
		return nil, fmt.Errorf("parse signatureHelp result: %w", err)
	}
	return &sig, nil
}

func (c *Client) Hover(uri string, line, col int) (*HoverResult, error) {
	return c.HoverContext(context.Background(), uri, line, col)
}

func (c *Client) HoverContext(ctx context.Context, uri string, line, col int) (*HoverResult, error) {
	result, err := c.callContext(ctx, "textDocument/hover", TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var hover HoverResult
	if err := json.Unmarshal(result, &hover); err != nil {
		return nil, fmt.Errorf("parse hover result: %w", err)
	}
	return &hover, nil
}

func (c *Client) Locations(ctx context.Context, method, uri string, line, col int) ([]Location, error) {
	if !c.locationProviders[method] {
		return nil, nil
	}
	result, err := c.callContext(ctx, method, TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
	})
	if err != nil || isNullResult(result) {
		return nil, err
	}
	return decodeLocations(result)
}

func (c *Client) CodeAction(uri string, r Range, kinds []string) ([]CodeAction, error) {
	return c.CodeActionWithDiagnostics(context.Background(), uri, r, kinds, nil)
}

func (c *Client) CodeActionWithDiagnostics(ctx context.Context, uri string, r Range, kinds []string, diagnostics []Diagnostic) ([]CodeAction, error) {
	if diagnostics == nil {
		diagnostics = []Diagnostic{}
	}
	result, err := c.callContext(ctx, "textDocument/codeAction", CodeActionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Range:        r,
		Context: CodeActionContext{
			Diagnostics: diagnostics,
			Only:        kinds,
			TriggerKind: CodeActionInvoked,
		},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var actions []CodeAction
	if err := json.Unmarshal(result, &actions); err != nil {
		return nil, fmt.Errorf("parse codeAction result: %w", err)
	}
	return actions, nil
}

func (c *Client) ExecuteCommand(command string, arguments []json.RawMessage) error {
	_, err := c.call("workspace/executeCommand", ExecuteCommandParams{
		Command: command, Arguments: arguments,
	})
	return err
}

// ResolveCodeAction asks the server to fill in a code action's edit. Roslyn
// returns most actions unresolved, with only their resolve data populated.
func (c *Client) ResolveCodeAction(action CodeAction) (*CodeAction, error) {
	result, err := c.call("codeAction/resolve", action)
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var resolved CodeAction
	if err := json.Unmarshal(result, &resolved); err != nil {
		return nil, fmt.Errorf("parse codeAction resolve result: %w", err)
	}
	return &resolved, nil
}

// ResolveFixAllCodeAction asks Roslyn for the fix-all action at one scope. The
// server replies with the same action carrying the edit it computed.
func (c *Client) ResolveFixAllCodeAction(title string, data json.RawMessage, scope string) (*CodeAction, error) {
	result, err := c.call("codeAction/resolveFixAll", struct {
		Title string          `json:"title"`
		Data  json.RawMessage `json:"data"`
		Scope string          `json:"scope"`
	}{Title: title, Data: data, Scope: scope})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var resolved CodeAction
	if err := json.Unmarshal(result, &resolved); err != nil {
		return nil, fmt.Errorf("parse codeAction resolveFixAll result: %w", err)
	}
	return &resolved, nil
}

func (c *Client) Rename(uri string, line, col int, newName string) (*WorkspaceEdit, error) {
	result, err := c.call("textDocument/rename", RenameParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
		NewName:      newName,
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var edit WorkspaceEdit
	if err := json.Unmarshal(result, &edit); err != nil {
		return nil, fmt.Errorf("parse rename result: %w", err)
	}
	return &edit, nil
}

func (c *Client) References(ctx context.Context, uri string, line, col int, includeDeclaration bool) ([]Location, error) {
	result, err := c.callContext(ctx, "textDocument/references", ReferenceParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: col},
		Context:      ReferenceContext{IncludeDeclaration: includeDeclaration},
	})
	if err != nil || isNullResult(result) {
		return nil, err
	}
	return decodeLocations(result)
}

// DocumentSymbols returns the symbol tree for a document. Servers reply with
// either hierarchical DocumentSymbol[] or flat SymbolInformation[]; flat
// results are converted so callers always get the hierarchical form.
func (c *Client) DocumentSymbols(ctx context.Context, uri string) ([]DocumentSymbol, error) {
	result, err := c.callContext(ctx, "textDocument/documentSymbol", DocumentSymbolParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	return parseDocumentSymbols(result)
}

func parseDocumentSymbols(result json.RawMessage) ([]DocumentSymbol, error) {
	var probe []struct {
		Location *Location `json:"location"`
	}
	if err := json.Unmarshal(result, &probe); err != nil {
		return nil, fmt.Errorf("parse documentSymbol result: %w", err)
	}
	if len(probe) == 0 {
		return nil, nil
	}
	if probe[0].Location == nil {
		var symbols []DocumentSymbol
		if err := json.Unmarshal(result, &symbols); err != nil {
			return nil, fmt.Errorf("parse documentSymbol result: %w", err)
		}
		return symbols, nil
	}
	var infos []SymbolInformation
	if err := json.Unmarshal(result, &infos); err != nil {
		return nil, fmt.Errorf("parse documentSymbol result: %w", err)
	}
	sort.SliceStable(infos, func(i, j int) bool {
		a, b := infos[i].Location.Range.Start, infos[j].Location.Range.Start
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Character < b.Character
	})
	symbols := make([]DocumentSymbol, len(infos))
	for i, si := range infos {
		symbols[i] = DocumentSymbol{
			Name:           si.Name,
			Kind:           si.Kind,
			Range:          si.Location.Range,
			SelectionRange: si.Location.Range,
		}
	}
	return symbols, nil
}

func (c *Client) Formatting(uri string, tabSize int, insertSpaces bool) ([]TextEdit, error) {
	result, err := c.call("textDocument/formatting", DocumentFormattingParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Options:      FormattingOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var edits []TextEdit
	if err := json.Unmarshal(result, &edits); err != nil {
		return nil, fmt.Errorf("parse formatting result: %w", err)
	}
	return edits, nil
}

func (c *Client) RangeFormatting(uri string, r Range, tabSize int, insertSpaces bool) ([]TextEdit, error) {
	result, err := c.call("textDocument/rangeFormatting", DocumentRangeFormattingParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Range:        r,
		Options:      FormattingOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	})
	if err != nil {
		return nil, err
	}
	if isNullResult(result) {
		return nil, nil
	}
	var edits []TextEdit
	if err := json.Unmarshal(result, &edits); err != nil {
		return nil, fmt.Errorf("parse rangeFormatting result: %w", err)
	}
	return edits, nil
}

func (c *Client) Shutdown() error {
	c.closing.Store(true)
	_, err := c.call("shutdown", nil)
	if err != nil {
		return err
	}
	_ = c.notify("exit", nil)
	c.wait()
	return nil
}

func (c *Client) Close() {
	c.closing.Store(true)
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.cmd != nil {
		_ = c.cmd.Process.Kill()
		c.wait()
	}
}

func (c *Client) wait() {
	if c.cmd == nil {
		return
	}
	c.waitOnce.Do(func() {
		_ = c.cmd.Wait()
		if c.waitDone != nil {
			close(c.waitDone)
		}
	})
}
