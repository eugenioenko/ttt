package lsp

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
)

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

type TextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

type TextDocumentPositionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

type WorkspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

type WorkspaceFoldersChangeEvent struct {
	Added   []WorkspaceFolder `json:"added"`
	Removed []WorkspaceFolder `json:"removed"`
}

type Registration struct {
	ID     string `json:"id"`
	Method string `json:"method"`
}

type RegistrationParams struct {
	Registrations []Registration `json:"registrations"`
}

// The misspelled key is the one the protocol defines.
type UnregistrationParams struct {
	Unregistrations []Registration `json:"unregisterations"`
}

type DidChangeWorkspaceFoldersParams struct {
	Event WorkspaceFoldersChangeEvent `json:"event"`
}

type InitializeParams struct {
	WorkspaceFolders      []WorkspaceFolder  `json:"workspaceFolders"`
	ProcessID             int                `json:"processId"`
	RootURI               string             `json:"rootUri"`
	Capabilities          ClientCapabilities `json:"capabilities"`
	InitializationOptions any                `json:"initializationOptions,omitempty"`
}

type DidChangeConfigurationParams struct {
	Settings any `json:"settings"`
}

type ClientCapabilities struct {
	TextDocument *TextDocumentClientCapabilities `json:"textDocument,omitempty"`
	Workspace    *WorkspaceClientCapabilities    `json:"workspace,omitempty"`
}

type WorkspaceClientCapabilities struct {
	WorkspaceFolders bool                                       `json:"workspaceFolders,omitempty"`
	ApplyEdit        bool                                       `json:"applyEdit,omitempty"`
	Configuration    bool                                       `json:"configuration,omitempty"`
	ExecuteCommand   *ExecuteCommandClientCapabilities          `json:"executeCommand,omitempty"`
	Diagnostics      *DiagnosticWorkspaceClientCapabilities     `json:"diagnostics,omitempty"`
	InlayHint        *InlayHintWorkspaceClientCapabilities      `json:"inlayHint,omitempty"`
	SemanticTokens   *SemanticTokensWorkspaceClientCapabilities `json:"semanticTokens,omitempty"`
	CodeLens         *CodeLensWorkspaceClientCapabilities       `json:"codeLens,omitempty"`
}

type ExecuteCommandClientCapabilities struct {
	DynamicRegistration bool `json:"dynamicRegistration,omitempty"`
}

type DiagnosticWorkspaceClientCapabilities struct {
	RefreshSupport bool `json:"refreshSupport"`
}

type InlayHintWorkspaceClientCapabilities struct {
	RefreshSupport bool `json:"refreshSupport"`
}

type CodeLensWorkspaceClientCapabilities struct {
	RefreshSupport bool `json:"refreshSupport"`
}

type SemanticTokensWorkspaceClientCapabilities struct {
	RefreshSupport bool `json:"refreshSupport"`
}

type LocationClientCapabilities struct {
	LinkSupport bool `json:"linkSupport"`
}

type TextDocumentClientCapabilities struct {
	Hover              *HoverClientCapabilities              `json:"hover,omitempty"`
	SignatureHelp      *SignatureHelpClientCapabilities      `json:"signatureHelp,omitempty"`
	References         *ReferenceClientCapabilities          `json:"references,omitempty"`
	Definition         LocationClientCapabilities            `json:"definition"`
	Implementation     LocationClientCapabilities            `json:"implementation"`
	TypeDefinition     LocationClientCapabilities            `json:"typeDefinition"`
	Completion         *CompletionClientCapabilities         `json:"completion,omitempty"`
	PublishDiagnostics *PublishDiagnosticsClientCapabilities `json:"publishDiagnostics,omitempty"`
	DocumentSymbol     *DocumentSymbolClientCapabilities     `json:"documentSymbol,omitempty"`
	CodeAction         *CodeActionClientCapabilities         `json:"codeAction,omitempty"`
	Diagnostic         *DiagnosticClientCapabilities         `json:"diagnostic,omitempty"`
	InlayHint          *InlayHintClientCapabilities          `json:"inlayHint,omitempty"`
	SemanticTokens     *SemanticTokensClientCapabilities     `json:"semanticTokens,omitempty"`
	CodeLens           *CodeLensClientCapabilities           `json:"codeLens,omitempty"`
}

type HoverClientCapabilities struct {
	ContentFormat []string `json:"contentFormat,omitempty"`
}

type SignatureHelpClientCapabilities struct {
	SignatureInformation SignatureInformationClientCapabilities `json:"signatureInformation"`
}

type SignatureInformationClientCapabilities struct {
	ParameterInformation ParameterInformationClientCapabilities `json:"parameterInformation"`
}

type ParameterInformationClientCapabilities struct {
	LabelOffsetSupport bool `json:"labelOffsetSupport"`
}

type ReferenceClientCapabilities struct{}

// SemanticTokensClientCapabilities advertises full-document semantic tokens in
// the relative format. ttt draws each token as one run of characters on one
// line, so it does not ask for multiline or overlapping tokens.
type SemanticTokensClientCapabilities struct {
	DynamicRegistration     bool                   `json:"dynamicRegistration,omitempty"`
	Requests                SemanticTokensRequests `json:"requests"`
	TokenTypes              []string               `json:"tokenTypes"`
	TokenModifiers          []string               `json:"tokenModifiers"`
	Formats                 []string               `json:"formats"`
	MultilineTokenSupport   bool                   `json:"multilineTokenSupport,omitempty"`
	OverlappingTokenSupport bool                   `json:"overlappingTokenSupport,omitempty"`
}

type SemanticTokensRequests struct {
	Full bool `json:"full"`
}

type InlayHintClientCapabilities struct {
	DynamicRegistration bool                     `json:"dynamicRegistration,omitempty"`
	ResolveSupport      *InlayHintResolveSupport `json:"resolveSupport,omitempty"`
}

type InlayHintResolveSupport struct {
	Properties []string `json:"properties"`
}

type CodeLensClientCapabilities struct {
	DynamicRegistration bool                    `json:"dynamicRegistration,omitempty"`
	ResolveSupport      *CodeLensResolveSupport `json:"resolveSupport,omitempty"`
}

type CodeLensResolveSupport struct {
	Properties []string `json:"properties"`
}

type CodeActionClientCapabilities struct {
	CodeActionLiteralSupport *CodeActionLiteralSupport `json:"codeActionLiteralSupport,omitempty"`
}

type CodeActionLiteralSupport struct {
	CodeActionKind CodeActionKindCapabilities `json:"codeActionKind"`
}

type CodeActionKindCapabilities struct {
	ValueSet []string `json:"valueSet"`
}

type DiagnosticClientCapabilities struct {
	DynamicRegistration    bool `json:"dynamicRegistration"`
	RelatedDocumentSupport bool `json:"relatedDocumentSupport"`
}

type DocumentSymbolClientCapabilities struct {
	HierarchicalDocumentSymbolSupport bool `json:"hierarchicalDocumentSymbolSupport,omitempty"`
}

type PublishDiagnosticsClientCapabilities struct {
	RelatedInformation bool `json:"relatedInformation,omitempty"`
}

type CompletionClientCapabilities struct {
	CompletionItem *CompletionItemClientCapabilities `json:"completionItem,omitempty"`
}

type CompletionItemClientCapabilities struct {
	SnippetSupport bool                          `json:"snippetSupport"`
	ResolveSupport *CompletionItemResolveSupport `json:"resolveSupport,omitempty"`
}

type CompletionItemResolveSupport struct {
	Properties []string `json:"properties"`
}

type InitializeResult struct {
	Capabilities ServerCapabilities `json:"capabilities"`
}

type WorkspaceServerCapabilities struct {
	WorkspaceFolders struct {
		ChangeNotifications ChangeNotifications `json:"changeNotifications"`
	} `json:"workspaceFolders"`
}

type ServerCapabilities struct {
	Workspace                       WorkspaceServerCapabilities `json:"workspace"`
	HoverProvider                   BoolOrObject                `json:"hoverProvider,omitempty"`
	CodeActionProvider              CodeActionOptions           `json:"codeActionProvider,omitempty"`
	ReferencesProvider              BoolOrObject                `json:"referencesProvider,omitempty"`
	DocumentSymbolProvider          BoolOrObject                `json:"documentSymbolProvider,omitempty"`
	DefinitionProvider              BoolOrObject                `json:"definitionProvider,omitempty"`
	ImplementationProvider          BoolOrObject                `json:"implementationProvider,omitempty"`
	TypeDefinitionProvider          BoolOrObject                `json:"typeDefinitionProvider,omitempty"`
	CompletionProvider              *CompletionOptions          `json:"completionProvider,omitempty"`
	SignatureHelpProvider           *SignatureHelpOptions       `json:"signatureHelpProvider,omitempty"`
	TextDocumentSync                *TextDocumentSyncOptions    `json:"textDocumentSync,omitempty"`
	DocumentFormattingProvider      BoolOrObject                `json:"documentFormattingProvider,omitempty"`
	DocumentRangeFormattingProvider BoolOrObject                `json:"documentRangeFormattingProvider,omitempty"`
	DiagnosticProvider              *DiagnosticOptions          `json:"diagnosticProvider,omitempty"`
	InlayHintProvider               InlayHintOptions            `json:"inlayHintProvider,omitempty"`
	SemanticTokensProvider          *SemanticTokensOptions      `json:"semanticTokensProvider,omitempty"`
	CodeLensProvider                CodeLensOptions             `json:"codeLensProvider,omitempty"`
}

// An invalid optional provider must not disable the entire language server.
// Decode into a temporary value because json.Unmarshal can fill part of a
// struct or allocate its pointer before reporting a type error.
func decodeCapability[T any](raw json.RawMessage, dst *T) {
	var value T
	if len(raw) != 0 && json.Unmarshal(raw, &value) == nil {
		*dst = value
	}
}

func (c *ServerCapabilities) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = ServerCapabilities{}
	decodeCapability(raw["workspace"], &c.Workspace)
	decodeCapability(raw["hoverProvider"], &c.HoverProvider)
	decodeCapability(raw["codeActionProvider"], &c.CodeActionProvider)
	decodeCapability(raw["referencesProvider"], &c.ReferencesProvider)
	decodeCapability(raw["documentSymbolProvider"], &c.DocumentSymbolProvider)
	decodeCapability(raw["definitionProvider"], &c.DefinitionProvider)
	decodeCapability(raw["implementationProvider"], &c.ImplementationProvider)
	decodeCapability(raw["typeDefinitionProvider"], &c.TypeDefinitionProvider)
	decodeCapability(raw["completionProvider"], &c.CompletionProvider)
	decodeCapability(raw["signatureHelpProvider"], &c.SignatureHelpProvider)
	decodeCapability(raw["textDocumentSync"], &c.TextDocumentSync)
	decodeCapability(raw["documentFormattingProvider"], &c.DocumentFormattingProvider)
	decodeCapability(raw["documentRangeFormattingProvider"], &c.DocumentRangeFormattingProvider)
	decodeCapability(raw["diagnosticProvider"], &c.DiagnosticProvider)
	decodeCapability(raw["inlayHintProvider"], &c.InlayHintProvider)
	decodeCapability(raw["semanticTokensProvider"], &c.SemanticTokensProvider)
	decodeCapability(raw["codeLensProvider"], &c.CodeLensProvider)
	return nil
}

// SemanticTokenTypes is the semantic token vocabulary ttt styles, advertised to
// servers in this order. Lexical tokens are left to the grammar.
func SemanticTokenTypes() []string {
	return []string{
		"namespace", "type", "class", "enum", "interface", "struct",
		"typeParameter", "parameter", "variable", "property", "enumMember",
		"event", "function", "method", "macro", "decorator",
	}
}

type SemanticTokensOptions struct {
	Legend SemanticTokensLegend `json:"legend"`
	// Full is the boolean or the {delta} object form; ttt always requests the
	// full list rather than a delta.
	Full             BoolOrObject `json:"full,omitempty"`
	Range            BoolOrObject `json:"range,omitempty"`
	WorkDoneProgress bool         `json:"workDoneProgress,omitempty"`
}

type SemanticTokensLegend struct {
	TokenTypes     []string `json:"tokenTypes"`
	TokenModifiers []string `json:"tokenModifiers,omitempty"`
}

func (l *SemanticTokensLegend) UnmarshalJSON(data []byte) error {
	type legend SemanticTokensLegend
	// Some servers omit tokenModifiers. An explicit null is not a list.
	v := legend{TokenModifiers: []string{}}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	// JSON null inside []string decodes to an empty string. Removing just
	// that entry would shift every following token index or modifier bit.
	if len(v.TokenTypes) == 0 || v.TokenModifiers == nil ||
		slices.Contains(v.TokenTypes, "") || slices.Contains(v.TokenModifiers, "") {
		return errors.New("invalid semantic token legend")
	}
	*l = SemanticTokensLegend(v)
	return nil
}

type SemanticTokensParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

// SemanticTokens holds the relative, delta-encoded token data of
// textDocument/semanticTokens/full: five integers per token.
type SemanticTokens struct {
	ResultID string `json:"resultId,omitempty"`
	Data     []int  `json:"data"`
}

// InlayHintOptions accepts the boolean or object form of inlayHintProvider;
// the zero value means the server does not offer hints.
type InlayHintOptions struct {
	Supported       bool
	ResolveProvider bool
}

func (o *InlayHintOptions) UnmarshalJSON(data []byte) error {
	var supported bool
	if err := json.Unmarshal(data, &supported); err == nil {
		*o = InlayHintOptions{Supported: supported}
		return nil
	}
	var opts struct {
		ResolveProvider bool `json:"resolveProvider"`
	}
	if err := json.Unmarshal(data, &opts); err != nil {
		return err
	}
	*o = InlayHintOptions{Supported: true, ResolveProvider: opts.ResolveProvider}
	return nil
}

// CodeLensOptions accepts the boolean or object form of codeLensProvider; the
// zero value means the server does not offer code lenses.
type CodeLensOptions struct {
	Enabled         bool `json:"-"`
	ResolveProvider bool `json:"resolveProvider,omitempty"`
}

func (o *CodeLensOptions) UnmarshalJSON(data []byte) error {
	*o = CodeLensOptions{}
	if json.Unmarshal(data, &o.Enabled) == nil {
		return nil
	}
	type options CodeLensOptions
	o.Enabled = true
	return json.Unmarshal(data, (*options)(o))
}

type DiagnosticOptions struct {
	Identifier            string `json:"identifier,omitempty"`
	InterFileDependencies bool   `json:"interFileDependencies"`
	WorkspaceDiagnostics  bool   `json:"workspaceDiagnostics"`
}

type SignatureHelpOptions struct {
	TriggerCharacters   []string `json:"triggerCharacters,omitempty"`
	RetriggerCharacters []string `json:"retriggerCharacters,omitempty"`
}

type CompletionOptions struct {
	TriggerCharacters []string `json:"triggerCharacters,omitempty"`
	ResolveProvider   *bool    `json:"resolveProvider,omitempty"`
}

type CodeActionOptions struct {
	Enabled         bool `json:"-"`
	ResolveProvider bool `json:"resolveProvider,omitempty"`
}

func (o *CodeActionOptions) UnmarshalJSON(data []byte) error {
	*o = CodeActionOptions{}
	if json.Unmarshal(data, &o.Enabled) == nil {
		return nil
	}
	type options CodeActionOptions
	o.Enabled = true
	return json.Unmarshal(data, (*options)(o))
}

type BoolOrObject bool

func (b *BoolOrObject) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '{' {
		*b = true
		return nil
	}
	var v bool
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*b = BoolOrObject(v)
	return nil
}

type TextDocumentSyncOptions struct {
	OpenClose bool `json:"openClose,omitempty"`
	Change    int  `json:"change,omitempty"`
}

func (o *TextDocumentSyncOptions) UnmarshalJSON(data []byte) error {
	var kind int
	if err := json.Unmarshal(data, &kind); err == nil {
		o.Change = kind
		o.OpenClose = true
		return nil
	}
	type alias TextDocumentSyncOptions
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*o = TextDocumentSyncOptions(a)
	return nil
}

type DidOpenTextDocumentParams struct {
	TextDocument TextDocumentItem `json:"textDocument"`
}

type DidSaveTextDocumentParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Text         string                 `json:"text,omitempty"`
}

type DidCloseTextDocumentParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

type DidChangeTextDocumentParams struct {
	TextDocument   VersionedTextDocumentIdentifier  `json:"textDocument"`
	ContentChanges []TextDocumentContentChangeEvent `json:"contentChanges"`
}

type TextDocumentContentChangeEvent struct {
	Text string `json:"text"`
}

type SignatureHelpParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

type SignatureInformation struct {
	Label         string                 `json:"label"`
	Documentation *MarkupContent         `json:"documentation,omitempty"`
	Parameters    []ParameterInformation `json:"parameters,omitempty"`
}

type ParameterInformation struct {
	Label json.RawMessage `json:"label"`
}

type ReferenceContext struct {
	IncludeDeclaration bool `json:"includeDeclaration"`
}

type ReferenceParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      ReferenceContext       `json:"context"`
}

type RenameParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	NewName      string                 `json:"newName"`
}

type WorkspaceEdit struct {
	Changes         map[string][]TextEdit `json:"changes,omitempty"`
	DocumentChanges []DocumentChange      `json:"documentChanges,omitempty"`
}

// DocumentChange is a TextDocumentEdit, or a CreateFile, RenameFile or
// DeleteFile operation when Kind is set.
type DocumentChange struct {
	Kind         string                          `json:"kind,omitempty"`
	TextDocument VersionedTextDocumentIdentifier `json:"textDocument"`
	Edits        []TextEdit                      `json:"edits,omitempty"`
}

var ErrFileOperations = errors.New("workspace edit includes file operations")

type FileEdits struct {
	URI   string
	Edits []TextEdit
}

// TextEdits returns the edits as batches to apply in order, each against the
// document as the previous batch left it: a later TextDocumentEdit for the
// same file refers to the text after the earlier one. DocumentChanges takes
// precedence over Changes when present (LSP spec).
func (e *WorkspaceEdit) TextEdits() ([]FileEdits, error) {
	if e == nil {
		return nil, nil
	}
	var batches []FileEdits
	if e.DocumentChanges == nil {
		for uri, edits := range e.Changes {
			if len(edits) > 0 {
				batches = append(batches, FileEdits{URI: uri, Edits: edits})
			}
		}
		sort.Slice(batches, func(i, j int) bool { return batches[i].URI < batches[j].URI })
		return batches, nil
	}
	for _, change := range e.DocumentChanges {
		if change.Kind != "" {
			return nil, ErrFileOperations
		}
		if len(change.Edits) > 0 {
			batches = append(batches, FileEdits{URI: change.TextDocument.URI, Edits: change.Edits})
		}
	}
	return batches, nil
}

type CodeActionContext struct {
	Diagnostics []Diagnostic          `json:"diagnostics"`
	Only        []string              `json:"only,omitempty"`
	TriggerKind CodeActionTriggerKind `json:"triggerKind,omitempty"`
}

type CodeActionTriggerKind int

const (
	CodeActionInvoked CodeActionTriggerKind = iota + 1
	CodeActionAutomatic
	CodeActionTriggerCharacter
)

type CodeActionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Context      CodeActionContext      `json:"context"`
}

type CodeAction struct {
	Disabled *struct {
		Reason string `json:"reason"`
	} `json:"disabled,omitempty"`
	Title       string          `json:"title"`
	Kind        string          `json:"kind,omitempty"`
	Edit        *WorkspaceEdit  `json:"edit,omitempty"`
	Command     *Command        `json:"command,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
	Diagnostics []Diagnostic    `json:"diagnostics,omitempty"`
}

// UnmarshalJSON accepts both a CodeAction and a bare Command, as the LSP
// result type is (Command | CodeAction)[].
func (a *CodeAction) UnmarshalJSON(data []byte) error {
	type plain CodeAction
	var probe struct {
		Command json.RawMessage `json:"command"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if len(probe.Command) > 0 && probe.Command[0] == '"' {
		var cmd Command
		if err := json.Unmarshal(data, &cmd); err != nil {
			return err
		}
		*a = CodeAction{Title: cmd.Title, Command: &cmd}
		return nil
	}
	return json.Unmarshal(data, (*plain)(a))
}

type Command struct {
	Title     string            `json:"title"`
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

type CodeLensParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

// CodeLens is an action shown on a single line. A code lens is unresolved when
// it carries no command; data is then sent back with codeLens/resolve.
type CodeLens struct {
	Range   Range           `json:"range"`
	Command *Command        `json:"command,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type ExecuteCommandParams struct {
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

type ApplyWorkspaceEditParams struct {
	Label string        `json:"label,omitempty"`
	Edit  WorkspaceEdit `json:"edit"`
}

type ApplyWorkspaceEditResult struct {
	Applied       bool   `json:"applied"`
	FailureReason string `json:"failureReason,omitempty"`
}

type CompletionTriggerKind int

const (
	CompletionTriggerInvoked                         CompletionTriggerKind = 1
	CompletionTriggerTriggerCharacter                CompletionTriggerKind = 2
	CompletionTriggerTriggerForIncompleteCompletions CompletionTriggerKind = 3
)

type CompletionContext struct {
	TriggerKind      CompletionTriggerKind `json:"triggerKind"`
	TriggerCharacter string                `json:"triggerCharacter,omitempty"`
}

type CompletionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
	Context      *CompletionContext     `json:"context,omitempty"`
}

type CompletionItemKind int

const (
	CIKText          CompletionItemKind = 1
	CIKMethod        CompletionItemKind = 2
	CIKFunction      CompletionItemKind = 3
	CIKConstructor   CompletionItemKind = 4
	CIKField         CompletionItemKind = 5
	CIKVariable      CompletionItemKind = 6
	CIKClass         CompletionItemKind = 7
	CIKInterface     CompletionItemKind = 8
	CIKModule        CompletionItemKind = 9
	CIKProperty      CompletionItemKind = 10
	CIKUnit          CompletionItemKind = 11
	CIKValue         CompletionItemKind = 12
	CIKEnum          CompletionItemKind = 13
	CIKKeyword       CompletionItemKind = 14
	CIKSnippet       CompletionItemKind = 15
	CIKColor         CompletionItemKind = 16
	CIKFile          CompletionItemKind = 17
	CIKReference     CompletionItemKind = 18
	CIKFolder        CompletionItemKind = 19
	CIKEnumMember    CompletionItemKind = 20
	CIKConstant      CompletionItemKind = 21
	CIKStruct        CompletionItemKind = 22
	CIKEvent         CompletionItemKind = 23
	CIKOperator      CompletionItemKind = 24
	CIKTypeParameter CompletionItemKind = 25
)

type CompletionItem struct {
	Label               string              `json:"label"`
	Kind                CompletionItemKind  `json:"kind,omitempty"`
	Detail              string              `json:"detail,omitempty"`
	InsertText          string              `json:"insertText,omitempty"`
	InsertTextFormat    int                 `json:"insertTextFormat,omitempty"`
	InsertTextMode      int                 `json:"insertTextMode,omitempty"`
	FilterText          string              `json:"filterText,omitempty"`
	SortText            string              `json:"sortText,omitempty"`
	TextEdit            *CompletionTextEdit `json:"textEdit,omitempty"`
	AdditionalTextEdits []TextEdit          `json:"additionalTextEdits,omitempty"`
	Data                json.RawMessage     `json:"data,omitempty"`
	Command             *Command            `json:"command,omitempty"`
}

// CompletionTextEdit handles both TextEdit and InsertReplaceEdit from LSP.
// gopls sends InsertReplaceEdit (insert/replace fields), while
// typescript-language-server sends plain TextEdit (range field).
type CompletionTextEdit struct {
	Range   Range  `json:"range"`
	Insert  Range  `json:"insert"`
	Replace Range  `json:"replace"`
	NewText string `json:"newText"`
}

func (c *CompletionTextEdit) EffectiveRange() Range {
	if c.Range != (Range{}) {
		return c.Range
	}
	return c.Replace
}

func (c *CompletionTextEdit) ToTextEdit() *TextEdit {
	return &TextEdit{Range: c.EffectiveRange(), NewText: c.NewText}
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type FormattingOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

type DocumentFormattingParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Options      FormattingOptions      `json:"options"`
}

type DocumentRangeFormattingParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Options      FormattingOptions      `json:"options"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

type SymbolKind int

const (
	SKFile          SymbolKind = 1
	SKModule        SymbolKind = 2
	SKNamespace     SymbolKind = 3
	SKPackage       SymbolKind = 4
	SKClass         SymbolKind = 5
	SKMethod        SymbolKind = 6
	SKProperty      SymbolKind = 7
	SKField         SymbolKind = 8
	SKConstructor   SymbolKind = 9
	SKEnum          SymbolKind = 10
	SKInterface     SymbolKind = 11
	SKFunction      SymbolKind = 12
	SKVariable      SymbolKind = 13
	SKConstant      SymbolKind = 14
	SKString        SymbolKind = 15
	SKNumber        SymbolKind = 16
	SKBoolean       SymbolKind = 17
	SKArray         SymbolKind = 18
	SKObject        SymbolKind = 19
	SKKey           SymbolKind = 20
	SKNull          SymbolKind = 21
	SKEnumMember    SymbolKind = 22
	SKStruct        SymbolKind = 23
	SKEvent         SymbolKind = 24
	SKOperator      SymbolKind = 25
	SKTypeParameter SymbolKind = 26
)

type DocumentSymbolParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

type DocumentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail,omitempty"`
	Kind           SymbolKind       `json:"kind"`
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selectionRange"`
	Children       []DocumentSymbol `json:"children,omitempty"`
}

type SymbolInformation struct {
	Name          string     `json:"name"`
	Kind          SymbolKind `json:"kind"`
	Location      Location   `json:"location"`
	ContainerName string     `json:"containerName,omitempty"`
}

type HoverResult struct {
	Contents MarkupContent `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
}

func (h *HoverResult) UnmarshalJSON(data []byte) error {
	var raw struct {
		Contents json.RawMessage `json:"contents"`
		Range    *Range          `json:"range"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	h.Range = raw.Range
	parts := []json.RawMessage{raw.Contents}
	if bytes.HasPrefix(raw.Contents, []byte("[")) {
		if err := json.Unmarshal(raw.Contents, &parts); err != nil {
			return err
		}
	}
	var texts []string
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		var content struct{ Language string }
		_ = json.Unmarshal(part, &content)
		if err := json.Unmarshal(part, &h.Contents); err != nil {
			return err
		}
		if text := h.Contents.Value; text != "" {
			if content.Language != "" {
				text = "```" + content.Language + "\n" + text + "\n```"
			}
			texts = append(texts, text)
		}
	}
	h.Contents.Value = strings.Join(texts, "\n\n")
	return nil
}

type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type PublishDiagnosticsParams struct {
	Version     *int         `json:"version,omitempty"`
	URI         string       `json:"uri"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

type DocumentDiagnosticParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Identifier   string                 `json:"identifier,omitempty"`
}

type InlayHintParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
}

type InlayHintKind int

const (
	InlayHintType      InlayHintKind = 1
	InlayHintParameter InlayHintKind = 2
)

// InlayHint is one annotation the editor draws inline. The label is a plain
// string or a list of parts, which are drawn concatenated; a part's location
// and command are not used, but are kept so a resolve request returns the hint
// it was given.
type InlayHint struct {
	Position     Position        `json:"position"`
	Label        InlayHintLabel  `json:"label"`
	Kind         InlayHintKind   `json:"kind,omitempty"`
	PaddingLeft  bool            `json:"paddingLeft,omitempty"`
	PaddingRight bool            `json:"paddingRight,omitempty"`
	TextEdits    []TextEdit      `json:"textEdits,omitempty"`
	Tooltip      *MarkupContent  `json:"tooltip,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
}

// InlayHintLabel keeps Value for drawing and Parts, when the server sent a
// list, so the hint can be sent back to inlayHint/resolve unchanged.
type InlayHintLabel struct {
	Value string
	Parts []InlayHintLabelPart
}

type InlayHintLabelPart struct {
	Value    string         `json:"value"`
	Tooltip  *MarkupContent `json:"tooltip,omitempty"`
	Location *Location      `json:"location,omitempty"`
	Command  *Command       `json:"command,omitempty"`
}

func (l InlayHintLabel) MarshalJSON() ([]byte, error) {
	if len(l.Parts) > 0 {
		return json.Marshal(l.Parts)
	}
	return json.Marshal(l.Value)
}

func (l *InlayHintLabel) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		l.Value, l.Parts = s, nil
		return nil
	}
	var parts []InlayHintLabelPart
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Value)
	}
	l.Value, l.Parts = b.String(), parts
	return nil
}

type DocumentDiagnosticReport struct {
	Kind  string       `json:"kind"`
	Items []Diagnostic `json:"items"`
}

type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity,omitempty"`
	Source   string `json:"source,omitempty"`
	Message  string `json:"message"`
	Code     any    `json:"code,omitempty"`
}

func (m *MarkupContent) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		m.Kind = "plaintext"
		m.Value = s
		return nil
	}
	type alias MarkupContent
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*m = MarkupContent(a)
	return nil
}

type ConfigurationParams struct {
	Items []ConfigurationItem `json:"items"`
}

type ConfigurationItem struct {
	ScopeURI string `json:"scopeUri,omitempty"`
	Section  string `json:"section,omitempty"`
}
