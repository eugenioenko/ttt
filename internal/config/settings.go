package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/v2/internal/filewrite"
)

// Validated by normalizeSettings and used to populate the settings UI pickers.
var (
	TabBarStyles         = []string{"extended", "hidden", "auto-hide"}
	GutterStyles         = []string{"minimal", "compact", "extended"}
	BorderStyles         = []string{"default", "theme", "rounded", "sharp", "double", "bold", "ascii", "none"}
	MergeViews           = []string{MergeTwo, MergeThree, MergeText}
	DiffModes            = []string{"split", "unified"}
	WordWrapBreaks       = []string{WordWrapBreakWord, WordWrapBreakCharacter}
	WhitespaceRenderings = []string{WhitespaceOff, WhitespaceBoundary, WhitespaceSelection, WhitespaceTrailing, WhitespaceAll}
	DiffContexts         = []string{"changes", "full"}
	GitFileViews         = []string{"tree", "list"}
	IconModes            = []string{IconsNerdFont, IconsNone}
	SidebarTabStyles     = []string{SidebarTabStyleLabel, SidebarTabStyleLabelIcon, SidebarTabStyleIcon}
	ScrollbarGlyphModes  = []string{ScrollbarGlyphsBlocks, ScrollbarGlyphsLegacy}
	ColorDepths          = []string{ColorDepthAuto, ColorDepthTruecolor, ColorDepth256}
	SelectionStyles      = []string{SelectionStyleBackground, SelectionStyleInvert}
)

const (
	WordWrapBreakWord        = "word"
	WordWrapBreakCharacter   = "character"
	WhitespaceOff            = "off"
	WhitespaceBoundary       = "boundary"
	WhitespaceSelection      = "selection"
	WhitespaceTrailing       = "trailing"
	WhitespaceAll            = "all"
	MergeTwo                 = "two-column"
	MergeThree               = "three-column"
	MergeText                = "text"
	DiffModeSplit            = "split"
	DiffModeUnified          = "unified"
	DiffContextChanges       = "changes"
	DiffContextFull          = "full"
	GitFileViewTree          = "tree"
	GitFileViewList          = "list"
	IconsNone                = "none"
	IconsNerdFont            = "nerd-font"
	SidebarTabStyleLabel     = "label"
	SidebarTabStyleLabelIcon = "label-icon"
	SidebarTabStyleIcon      = "icon"
	SidebarPositionLeft      = "left"
	SidebarPositionRight     = "right"
	ScrollbarGlyphsBlocks    = "blocks"
	ScrollbarGlyphsLegacy    = "legacy"
	ColorDepthAuto           = "auto"
	ColorDepthTruecolor      = "truecolor"
	ColorDepth256            = "256"
	SelectionStyleBackground = "background"
	SelectionStyleInvert     = "invert"
)

type Application struct {
	Name        string   `json:"name"`
	CommandText string   `json:"command-text,omitempty"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	Cwd         string   `json:"cwd,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	PaddingX    *int     `json:"padding_x,omitempty"`
	OpenWith    bool     `json:"openWith,omitempty"`
	// Location is "editor" (the default) or "panel".
	Location string `json:"location,omitempty"`
	KeepOpen bool   `json:"keepOpen,omitempty"`
}

type TerminalSettings struct {
	Shell string `json:"shell,omitempty"`
	// Args are passed to Shell unchanged, so a tab can run a program other than
	// an interactive shell (e.g. Shell="pi", Args=["--model", "..."]).
	Args             []string `json:"args,omitempty"`
	Scrollback       int      `json:"scrollback,omitempty"`
	SelectionStyle   string   `json:"selectionStyle"`
	CtrlVPastes      bool     `json:"ctrlVPastes"`
	ForwardShortcuts bool     `json:"forwardShortcuts"`
	PaddingX         int      `json:"padding_x"`
	ShellIntegration bool     `json:"shellIntegration"`
}

func DefaultTerminalSettings() TerminalSettings {
	return TerminalSettings{
		Scrollback:       1000,
		SelectionStyle:   SelectionStyleBackground,
		CtrlVPastes:      true,
		PaddingX:         1,
		ShellIntegration: true,
	}
}

type AutocompleteSettings struct {
	Enabled                bool `json:"enabled"`
	AutoSuggest            bool `json:"autoSuggest"`
	PathCompletion         bool `json:"pathCompletion"`
	AbsolutePathCompletion bool `json:"absolutePathCompletion"`
	Debounce               int  `json:"debounce"`
	SignatureHelp          bool `json:"signatureHelp"`
}

func DefaultAutocompleteSettings() AutocompleteSettings {
	return AutocompleteSettings{
		Enabled:                true,
		AutoSuggest:            true,
		PathCompletion:         true,
		AbsolutePathCompletion: false,
		Debounce:               150,
		SignatureHelp:          true,
	}
}

type LSPServerConfig struct {
	InitializationTimeout int               `json:"initializationTimeout,omitempty"`
	IdleTimeout           int               `json:"idleTimeout,omitempty"`
	InlayHints            *bool             `json:"inlayHints,omitempty"`
	InlayHintsByLanguage  map[string]bool   `json:"inlayHintsByLanguage,omitempty"`
	Command               []string          `json:"command"`
	Languages             map[string]string `json:"languages,omitempty"`
	Order                 int               `json:"order,omitempty"`
	RootMarkers           []string          `json:"rootMarkers,omitzero"`
	Ignore                []string          `json:"ignore,omitempty"`
	// SemanticTokenTypes maps the server's own semantic token types to standard
	// ones, with optional modifiers: "const": "variable.readonly". An empty
	// value leaves the type to the grammar. It overrides the catalog's mapping.
	SemanticTokenTypes map[string]string `json:"semanticTokenTypes,omitempty"`
	// InitializationOptions is sent verbatim as initializationOptions of the
	// initialize request. Settings is sent as workspace/didChangeConfiguration
	// after initialization and answers the server's workspace/configuration
	// requests by section. Both are server specific, so they are free-form.
	InitializationOptions any `json:"initializationOptions,omitempty"`
	Settings              any `json:"settings,omitempty"`
}

type LSPSettings struct {
	Enabled             *bool                      `json:"enabled,omitempty"`
	Hover               *bool                      `json:"hover,omitempty"`
	InlayHints          *bool                      `json:"inlayHints,omitempty"`
	CodeLens            *bool                      `json:"codeLens,omitempty"`
	SemanticTokens      *bool                      `json:"semanticTokens,omitempty"`
	Servers             map[string]LSPServerConfig `json:"servers,omitempty"`
	Ignore              []string                   `json:"ignore,omitempty"`
	SaveOnRename        bool                       `json:"saveOnRename"`
	CodeActionsOnSave   []string                   `json:"codeActionsOnSave,omitempty"`
	ProviderGracePeriod int                        `json:"providerGracePeriod"`
	HoverDelay          int                        `json:"hoverDelay,omitempty"`
	NotifyMissingServer *bool                      `json:"notifyMissingServer,omitempty"`
	NotifyAvailability  *bool                      `json:"notifyAvailability,omitempty"`

	ShareServers *bool `json:"shareServers,omitempty"`
}

func (l LSPSettings) ShouldShareServers() bool {
	return l.ShareServers == nil || *l.ShareServers
}

func (l LSPSettings) ShouldNotifyAvailability() bool {
	return l.NotifyAvailability == nil || *l.NotifyAvailability
}

func (l LSPSettings) ShouldNotifyMissingServer() bool {
	return l.NotifyMissingServer == nil || *l.NotifyMissingServer
}

func (l LSPSettings) IsEnabled() bool {
	return l.Enabled == nil || *l.Enabled
}

func (l LSPSettings) IsHoverEnabled() bool {
	return l.Hover == nil || *l.Hover
}

func (l LSPSettings) IsSemanticTokensEnabled() bool {
	return l.SemanticTokens != nil && *l.SemanticTokens
}

func (l LSPSettings) IsCodeLensEnabled() bool {
	return l.CodeLens != nil && *l.CodeLens
}

func (l LSPSettings) IsInlayHintsEnabled(server, languageID string) bool {
	if l.InlayHints != nil {
		return *l.InlayHints
	}
	cfg := l.Servers[server]
	if enabled, ok := cfg.InlayHintsByLanguage[languageID]; ok {
		return enabled
	}
	return cfg.InlayHints != nil && *cfg.InlayHints
}

func DefaultLSPSettings() LSPSettings {
	return LSPSettings{
		HoverDelay:          500,
		ProviderGracePeriod: 100,
		Servers:             make(map[string]LSPServerConfig),
	}
}

const (
	MinMouseScrollLines     = 1
	DefaultMouseScrollLines = 3
	MaxMouseScrollLines     = 20
)

type EditorSettings struct {
	AutoClosing  AutoClosingSettings  `json:"autoClosing"`
	AutoSurround AutoSurroundSettings `json:"autoSurround"`
	PreviewTabs  *bool                `json:"previewTabs,omitempty"`

	TabSize                   int                               `json:"tabSize"`
	InsertSpaces              bool                              `json:"insertSpaces"`
	WordWrap                  bool                              `json:"wordWrap"`
	WordWrapColumn            int                               `json:"wordWrapColumn"`
	WordWrapBreak             string                            `json:"wordWrapBreak"`
	IndentGuides              bool                              `json:"indentGuides"`
	RenderWhitespace          string                            `json:"renderWhitespace"`
	HighlightFirstIndentGuide *bool                             `json:"highlightFirstIndentGuide,omitempty"`
	ScrollLines               int                               `json:"scrollLines"`
	MouseScrollLines          int                               `json:"mouseScrollLines"`
	LanguageOverrides         map[string]EditorLanguageOverride `json:"languageOverrides,omitempty"`
	// HighlightTimeLimit caps tokenizing one line, in milliseconds; 0 keeps the
	// built-in limit. Unlisted: raise it only where every line must finish, such
	// as slow CI runners.
	HighlightTimeLimit      int                `json:"highlightTimeLimit,omitempty"`
	MergeConflictView       string             `json:"mergeConflictView"`
	MergeToolbarPosition    string             `json:"mergeToolbarPosition"`
	DiffMode                string             `json:"diffMode"`
	DiffContext             string             `json:"diffContext"`
	DiffWordWrap            bool               `json:"diffWordWrap"`
	DiffHighContrast        bool               `json:"diffHighContrast"`
	DiffCollapsedEmphasis   bool               `json:"diffEmphasizeCollapsedRows"`
	DiffSigns               bool               `json:"diffSigns"`
	DiffSignsColor          bool               `json:"diffSignsColor"`
	DiffGutterHighlight     bool               `json:"diffGutterHighlight"`
	DiffColorGutterNumbers  bool               `json:"diffColorGutterNumbers"`
	DiffScrollbarGitMarks   bool               `json:"diffScrollbarGitMarks"`
	LineNumbers             bool               `json:"lineNumbers"`
	CursorStyle             string             `json:"cursorStyle,omitempty"`
	SelectionStyle          string             `json:"selectionStyle"`
	FormatOnSave            bool               `json:"formatOnSave"`
	InsertFinalNewline      bool               `json:"insertFinalNewline"`
	TrimTrailingWhitespace  bool               `json:"trimTrailingWhitespace"`
	FocusOnOpen             bool               `json:"focusOnOpen"`
	SyntaxHighlight         *bool              `json:"syntaxHighlight,omitempty"`
	GitGutter               *bool              `json:"gitGutter,omitempty"`
	InlineBlame             bool               `json:"inlineBlame"`
	ScrollbarGitMarks       *bool              `json:"scrollbarGitMarks,omitempty"`
	AutoDedent              *bool              `json:"autoDedent,omitempty"`
	AutoIndent              *bool              `json:"autoIndent,omitempty"`
	TabBarStyle             string             `json:"tabBarStyle,omitempty"`
	GutterStyle             string             `json:"gutterStyle,omitempty"`
	BorderStyle             string             `json:"borderStyle,omitempty"`
	BracketPairColorization bool               `json:"bracketPairColorization"`
	FullLineSelection       bool               `json:"fullLineSelection"`
	ShowTrailingNewline     *bool              `json:"showTrailingNewline,omitempty"`
	MenuBar                 *bool              `json:"menuBar,omitempty"`
	UndoDeleteCursorStart   bool               `json:"undoDeleteCursorStart,omitempty"`
	TransparentBackground   bool               `json:"transparentBackground"`
	Grammars                []GrammarSetting   `json:"grammars,omitempty"`
	LargeFiles              *LargeFileSettings `json:"largeFiles,omitempty"`

	SaveAllOnQuit              bool `json:"saveAllOnQuit"`
	SaveAllOnQuitExceptUnnamed bool `json:"saveAllOnQuitExceptUnnamed"`
	RestoreTabs                bool `json:"restoreTabs"`
}

type AutoClosingSettings struct {
	Brackets    bool `json:"brackets"`
	Quotes      bool `json:"quotes"`
	SkipClosing bool `json:"skipClosing"`
	DeletePairs bool `json:"deletePairs"`
	InStrings   bool `json:"inStrings"`
	PlainText   bool `json:"plainText"`
}

func DefaultAutoClosingSettings() AutoClosingSettings {
	return AutoClosingSettings{SkipClosing: true, DeletePairs: true}
}

type EditorLanguageOverride struct {
	AutoSurround   *AutoSurroundSettings `json:"autoSurround,omitempty"`
	WordWrap       *bool                 `json:"wordWrap,omitempty"`
	WordWrapColumn *int                  `json:"wordWrapColumn,omitempty"`
	WordWrapBreak  string                `json:"wordWrapBreak,omitempty"`
}

func (e EditorSettings) ResolveWordWrap(languageID string) (bool, int) {
	enabled, column := e.WordWrap, e.WordWrapColumn
	if o, ok := e.LanguageOverrides[languageID]; ok && languageID != "" {
		if o.WordWrap != nil {
			enabled = *o.WordWrap
		}
		if o.WordWrapColumn != nil {
			column = *o.WordWrapColumn
		}
	}
	return enabled, max(column, 0)
}

func (e EditorSettings) ResolveWordWrapBreak(languageID string) string {
	mode := e.WordWrapBreak
	if o, ok := e.LanguageOverrides[languageID]; ok && languageID != "" && o.WordWrapBreak != "" {
		mode = o.WordWrapBreak
	}
	if !slices.Contains(WordWrapBreaks, mode) {
		return WordWrapBreakWord
	}
	return mode
}

type LargeFileSettings struct {
	WordWrapMaxMB   *int `json:"wordWrapMaxMB,omitempty"`
	AutoReloadMaxMB *int `json:"autoReloadMaxMB,omitempty"`
}

// Path is relative to the config directory unless absolute.
type GrammarSetting struct {
	Path      string   `json:"path"`
	Language  string   `json:"language,omitempty"`
	FileTypes []string `json:"fileTypes,omitempty"`
	Plugin    string   `json:"plugin,omitempty"`
}

func (e EditorSettings) IsShowTrailingNewlineEnabled() bool {
	return e.ShowTrailingNewline == nil || *e.ShowTrailingNewline
}

func (e EditorSettings) IsHighlightFirstIndentGuideEnabled() bool {
	return e.HighlightFirstIndentGuide == nil || *e.HighlightFirstIndentGuide
}

func (e EditorSettings) IsMenuBarVisible() bool {
	return e.MenuBar == nil || *e.MenuBar
}

func (e EditorSettings) IsSyntaxHighlightEnabled() bool {
	return e.SyntaxHighlight == nil || *e.SyntaxHighlight
}

func (e EditorSettings) IsGitGutterEnabled() bool {
	return e.GitGutter == nil || *e.GitGutter
}

func (e EditorSettings) IsScrollbarGitMarksEnabled() bool {
	return e.ScrollbarGitMarks == nil || *e.ScrollbarGitMarks
}

func (e EditorSettings) IsAutoDedentEnabled() bool {
	return e.AutoDedent == nil || *e.AutoDedent
}

func (e EditorSettings) IsAutoIndentEnabled() bool {
	return e.AutoIndent == nil || *e.AutoIndent
}

const DefaultWordWrapMaxMB = 32
const DefaultAutoReloadMaxMB = 64

// WordWrapMaxBytes returns 0 when there is no limit.
func (e EditorSettings) WordWrapMaxBytes() int64 {
	var mb *int
	if e.LargeFiles != nil {
		mb = e.LargeFiles.WordWrapMaxMB
	}
	return megabytes(mb, DefaultWordWrapMaxMB)
}

func (e EditorSettings) AutoReloadMaxBytes() int64 {
	var mb *int
	if e.LargeFiles != nil {
		mb = e.LargeFiles.AutoReloadMaxMB
	}
	return megabytes(mb, DefaultAutoReloadMaxMB)
}

func megabytes(mb *int, def int) int64 {
	n := def
	if mb != nil {
		n = *mb
	}
	if n <= 0 {
		return 0
	}
	if int64(n) > ((1<<63)-1)>>20 {
		return (1 << 63) - 1
	}
	return int64(n) << 20
}

// PreviewTabsEnabled reports whether files open as preview tabs (VS Code's
// workbench.editor.enablePreview). Enabled by default.
func (e EditorSettings) PreviewTabsEnabled() bool {
	return e.PreviewTabs == nil || *e.PreviewTabs
}

func DefaultEditorSettings() EditorSettings {
	return EditorSettings{
		AutoClosing:             DefaultAutoClosingSettings(),
		AutoSurround:            AutoSurroundSettings{Enabled: boolPtr(true)},
		TabSize:                 4,
		InsertSpaces:            true,
		WordWrapBreak:           WordWrapBreakWord,
		RenderWhitespace:        WhitespaceOff,
		MouseScrollLines:        DefaultMouseScrollLines,
		MergeConflictView:       MergeTwo,
		MergeToolbarPosition:    "top-right",
		DiffMode:                DiffModeSplit,
		DiffContext:             DiffContextChanges,
		DiffSignsColor:          true,
		DiffGutterHighlight:     true,
		DiffColorGutterNumbers:  false,
		LineNumbers:             true,
		SelectionStyle:          SelectionStyleBackground,
		InsertFinalNewline:      true,
		TabBarStyle:             "extended",
		GutterStyle:             "compact",
		BorderStyle:             "rounded",
		BracketPairColorization: false,
		LanguageOverrides: map[string]EditorLanguageOverride{
			"markdown": {WordWrap: boolPtr(true)},
		},
	}
}

type SearchSettings struct {
	Debounce int `json:"debounce"`
}

func DefaultSearchSettings() SearchSettings {
	return SearchSettings{
		Debounce: 350,
	}
}

type QuickOpenSettings struct {
	ShowHidden     bool `json:"showHidden"`
	ShowGitIgnored bool `json:"showGitIgnored"`
}

type ExplorerSettings struct {
	ShowHidden         bool `json:"showHidden"`
	ShowGitIgnored     bool `json:"showGitIgnored"`
	GitStatusColors    bool `json:"gitStatusColors"`
	DimStagedGitColors bool `json:"dimStagedGitColors"`
	AutoReveal         bool `json:"autoReveal"`
	CompactFolders     bool `json:"compactFolders"`
	FolderIcons        bool `json:"folderIcons"`
	UseTrash           bool `json:"useTrash"`
}

// LegacyChevrons is the old appearance.chevrons setting, migrated into
// appearance.overrides on load.
type LegacyChevrons struct {
	Collapsed string `json:"collapsed"`
	Expanded  string `json:"expanded"`
}

type AppearanceSettings struct {
	Icons                      string            `json:"icons"`
	Overrides                  map[string]string `json:"overrides,omitempty"`
	Chevrons                   *LegacyChevrons   `json:"chevrons,omitempty"`
	ScrollbarGlyphs            string            `json:"scrollbarGlyphs"`
	ColorDepth                 string            `json:"colorDepth"`
	PointerShapes              *bool             `json:"pointerShapes,omitempty"`
	HighlightActiveGroupBorder bool              `json:"highlightActiveGroupBorder"`
	HighlightDividers          bool              `json:"highlightDividers"`
	Animations                 *bool             `json:"animations,omitempty"`
	AnimationDuration          int               `json:"animationDuration,omitempty"`
}

const (
	DefaultAnimationDuration = 150
	MaxAnimationDuration     = 2000
)

func (a AppearanceSettings) IsAnimationsEnabled() bool {
	return a.Animations != nil && *a.Animations
}

// AnimationDurationMs falls back to the default for unset or invalid values,
// so a hand-edited 0 never makes animations instant while still enabled.
func (a AppearanceSettings) AnimationDurationMs() int {
	if a.AnimationDuration <= 0 {
		return DefaultAnimationDuration
	}
	return min(a.AnimationDuration, MaxAnimationDuration)
}

func DefaultAppearanceSettings() AppearanceSettings {
	return AppearanceSettings{
		Icons:                      IconsNone,
		ScrollbarGlyphs:            ScrollbarGlyphsBlocks,
		ColorDepth:                 ColorDepthAuto,
		PointerShapes:              boolPtr(true),
		HighlightActiveGroupBorder: true,
		HighlightDividers:          true,
		Animations:                 boolPtr(false),
		AnimationDuration:          DefaultAnimationDuration,
	}
}

func (a AppearanceSettings) PointerShapesEnabled() bool {
	return a.PointerShapes == nil || *a.PointerShapes
}

func (a AppearanceSettings) IsPointerShapesEnabled() bool {
	return a.PointerShapesEnabled()
}

// migrateChevrons moves custom appearance.chevrons values into overrides. The
// old defaults are dropped so they don't override the chevrons forever.
func (a *AppearanceSettings) migrateChevrons() {
	if a.Chevrons == nil {
		return
	}
	for name, value := range map[string]string{"chevron-right": a.Chevrons.Collapsed, "chevron-down": a.Chevrons.Expanded} {
		if value == "" || value == "▶" || value == "▼" || a.Overrides[name] != "" {
			continue
		}
		if a.Overrides == nil {
			a.Overrides = map[string]string{}
		}
		a.Overrides[name] = value
	}
	a.Chevrons = nil
}

type SidebarSettings struct {
	PanelOrder          []string `json:"panelOrder,omitempty"`
	Width               int      `json:"width,omitempty"`
	CommitHistoryHeight int      `json:"commitHistoryHeight,omitempty"`
	TabStyle            string   `json:"tabStyle,omitempty"`
}

func DefaultSidebarSettings() SidebarSettings {
	return SidebarSettings{TabStyle: SidebarTabStyleLabel}
}

type PanelSettings struct {
	Position          string `json:"position,omitempty"`
	RestoreVisibility bool   `json:"restoreVisibility,omitempty"`
}

type GitSettings struct {
	FileView     string `json:"fileView"`
	PollInterval int    `json:"pollInterval"`
}

func DefaultGitSettings() GitSettings {
	return GitSettings{FileView: GitFileViewList, PollInterval: 5}
}

func (g GitSettings) PollDuration() time.Duration {
	seconds := g.PollInterval
	if seconds <= 0 || int64(seconds) > math.MaxInt64/int64(time.Second) {
		seconds = DefaultGitSettings().PollInterval
	}
	return time.Duration(seconds) * time.Second
}

func DefaultExplorerSettings() ExplorerSettings {
	return ExplorerSettings{
		ShowHidden:      true,
		ShowGitIgnored:  true,
		GitStatusColors: true,
		CompactFolders:  true,
		UseTrash:        true,
	}
}

type PluginSettings struct {
	SystemDir      string `json:"systemDir,omitempty"`
	Enabled        *bool  `json:"enabled,omitempty"`
	SelectionStyle string `json:"selectionStyle,omitempty"`
}

func (p PluginSettings) IsEnabled() bool {
	return p.Enabled == nil || *p.Enabled
}

type MarkdownSettings struct {
	WrapWidth         int  `json:"wrapWidth,omitempty"`
	RememberViewState bool `json:"rememberViewState"`
}

func DefaultMarkdownSettings() MarkdownSettings {
	return MarkdownSettings{
		WrapWidth:         80,
		RememberViewState: true,
	}
}

const (
	ImageProtocolAuto  = "auto"
	ImageProtocolKitty = "kitty"
	ImageProtocolNone  = "none"
)

type ImageSettings struct {
	Protocol string `json:"protocol"`
}

func DefaultImageSettings() ImageSettings {
	return ImageSettings{
		Protocol: ImageProtocolAuto,
	}
}

type WelcomeSettings struct {
	// ShowOnHome shows the welcome page instead of opening $HOME when ttt
	// starts there with no arguments, as desktop launchers do.
	ShowOnHome bool `json:"showOnHome,omitempty"`
	// Favorites are folders listed on the welcome page to open in one step.
	Favorites     []string `json:"favorites,omitempty"`
	RecentFolders *bool    `json:"recentFolders,omitempty"`
}

func (w WelcomeSettings) IsRecentFoldersEnabled() bool {
	return w.RecentFolders == nil || *w.RecentFolders
}

const (
	UpdateCheckEveryLaunch = "everyLaunch"
	UpdateCheckDaily       = "daily"
)

var UpdateCheckIntervals = []string{UpdateCheckEveryLaunch, UpdateCheckDaily}

// UpdateSettings controls opt-in application update checks.
type UpdateSettings struct {
	// StartupCheck runs a check when ttt starts. The default is off.
	StartupCheck bool `json:"startupCheck,omitempty"`
	// StartupCheckInterval is "everyLaunch" or "daily". Empty means daily.
	StartupCheckInterval string `json:"startupCheckInterval,omitempty"`
}

func (u UpdateSettings) Interval() string {
	if u.StartupCheckInterval == "" {
		return UpdateCheckDaily
	}
	return u.StartupCheckInterval
}

func (u UpdateSettings) StartupCheckDue(last, now time.Time) bool {
	if !u.StartupCheck {
		return false
	}
	if last.IsZero() || last.After(now) {
		return true
	}
	if u.Interval() == UpdateCheckEveryLaunch {
		return true
	}
	return !now.Before(last.Add(24 * time.Hour))
}

const (
	ModifierControl      = "control"
	ModifierControlSuper = "control+super"
	ModifierSuper        = "super"
)

var KeyboardModifiers = []string{ModifierControl, ModifierControlSuper, ModifierSuper}

type KeyboardSettings struct {
	ModifierKey string `json:"modifierKey"`
}

type LinkSettings struct {
	Native bool `json:"native"`
}

type DebugSettings struct {
	Adapters map[string]debugadapter.Config `json:"adapters"`
}

type Settings struct {
	Debug       DebugSettings    `json:"debug"`
	Version     int              `json:"version"`
	Theme       string           `json:"theme"`
	DebugMode   bool             `json:"debugMode,omitempty"`
	ReuseWindow bool             `json:"reuseWindow,omitempty"`
	Language    LanguageSettings `json:"language,omitzero"`
	// These sections must NOT use omitzero: their defaults are non-zero, so an
	// all-false/all-zero section would be omitted on save and silently revert to
	// the defaults on the next load.
	Links        LinkSettings         `json:"links"`
	Appearance   AppearanceSettings   `json:"appearance"`
	Editor       EditorSettings       `json:"editor"`
	Keyboard     KeyboardSettings     `json:"keyboard"`
	QuickOpen    QuickOpenSettings    `json:"quickOpen"`
	Search       SearchSettings       `json:"search"`
	Explorer     ExplorerSettings     `json:"explorer"`
	Sidebar      SidebarSettings      `json:"sidebar,omitzero"`
	Panel        PanelSettings        `json:"panel,omitzero"`
	Git          GitSettings          `json:"git"`
	Terminal     TerminalSettings     `json:"terminal"`
	LSP          LSPSettings          `json:"lsp"`
	Autocomplete AutocompleteSettings `json:"autocomplete"`
	Markdown     MarkdownSettings     `json:"markdown"`
	Image        ImageSettings        `json:"image"`
	// Plugins is safe: each field's zero value (a nil *bool, an empty string)
	// means its default, so the zero value and "unset" mean the same thing.
	Plugins      PluginSettings    `json:"plugins,omitzero"`
	Welcome      WelcomeSettings   `json:"welcome,omitzero"`
	Update       UpdateSettings    `json:"update,omitzero"`
	Formatters   map[string]string `json:"formatters,omitempty"`
	Applications []Application     `json:"applications,omitempty"`
	// Extra holds top-level keys that are not part of the core schema — chiefly
	// plugin-namespaced settings (e.g. "vim"). Without this, json.Unmarshal into
	// the struct would silently drop them, making ttt.settings.get/set unusable
	// for plugins. It is populated/emitted by the custom (Un)MarshalJSON below.
	Extra map[string]json.RawMessage `json:"-"`
}

// knownSettingsKeys is the set of top-level JSON keys owned by the core schema.
// Any other top-level key is preserved via Settings.Extra.
var knownSettingsKeys = map[string]bool{
	"debug": true, "links": true, "version": true, "theme": true, "debugMode": true, "reuseWindow": true, "appearance": true, "editor": true, "language": true,
	"search": true, "quickOpen": true, "explorer": true, "sidebar": true, "panel": true, "git": true, "terminal": true, "lsp": true,
	"autocomplete": true, "markdown": true, "image": true, "plugins": true, "formatters": true, "welcome": true, "update": true, "applications": true, "keyboard": true,
}

func (s Settings) MarshalJSON() ([]byte, error) {
	type alias Settings
	base, err := json.Marshal(alias(s))
	if err != nil {
		return nil, err
	}
	if len(s.Extra) == 0 {
		// Byte-identical to the plain struct encoding — keeps field ordering
		// stable for the settings-roundtrip test when no plugin keys are present.
		return base, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(base, &m); err != nil {
		return nil, err
	}
	for k, v := range s.Extra {
		if !knownSettingsKeys[k] {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

func (s *Settings) UnmarshalJSON(data []byte) error {
	type alias Settings
	aux := (*alias)(s)
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	for k, v := range m {
		if !knownSettingsKeys[k] {
			if s.Extra == nil {
				s.Extra = make(map[string]json.RawMessage)
			}
			s.Extra[k] = v
		}
	}
	return nil
}

func DefaultSettings() Settings {
	return Settings{
		Links:        LinkSettings{Native: false},
		Version:      1,
		Theme:        "default-dark",
		Appearance:   DefaultAppearanceSettings(),
		Editor:       DefaultEditorSettings(),
		Keyboard:     KeyboardSettings{ModifierKey: ModifierControl},
		Search:       DefaultSearchSettings(),
		Explorer:     DefaultExplorerSettings(),
		Sidebar:      DefaultSidebarSettings(),
		Git:          DefaultGitSettings(),
		Terminal:     DefaultTerminalSettings(),
		LSP:          DefaultLSPSettings(),
		Debug:        DebugSettings{Adapters: map[string]debugadapter.Config{}},
		Autocomplete: DefaultAutocompleteSettings(),
		Markdown:     DefaultMarkdownSettings(),
		Image:        DefaultImageSettings(),
		Plugins:      PluginSettings{SelectionStyle: SelectionStyleInvert},
	}
}

func (s Settings) FormatterForExt(ext string) string {
	if s.Formatters == nil {
		return ""
	}
	return s.Formatters[ext]
}

func normalizeSettings(s *Settings) {
	s.LSP.ProviderGracePeriod = max(0, s.LSP.ProviderGracePeriod)
	if !slices.Contains(KeyboardModifiers, s.Keyboard.ModifierKey) {
		s.Keyboard.ModifierKey = ModifierControl
	}
	s.Editor.WordWrapColumn = max(s.Editor.WordWrapColumn, 0)
	s.Editor.MouseScrollLines = min(max(s.Editor.MouseScrollLines, MinMouseScrollLines), MaxMouseScrollLines)
	if !slices.Contains(WordWrapBreaks, s.Editor.WordWrapBreak) {
		s.Editor.WordWrapBreak = WordWrapBreakWord
	}
	if !slices.Contains(WhitespaceRenderings, s.Editor.RenderWhitespace) {
		s.Editor.RenderWhitespace = WhitespaceOff
	}
	for language, o := range s.Editor.LanguageOverrides {
		if o.WordWrapColumn != nil && *o.WordWrapColumn < 0 {
			column := 0
			o.WordWrapColumn = &column
		}
		if o.WordWrapBreak != "" && !slices.Contains(WordWrapBreaks, o.WordWrapBreak) {
			o.WordWrapBreak = ""
		}
		s.Editor.LanguageOverrides[language] = o
	}
	if !slices.Contains(TabBarStyles, s.Editor.TabBarStyle) {
		s.Editor.TabBarStyle = "extended"
	}
	if !slices.Contains(GutterStyles, s.Editor.GutterStyle) {
		s.Editor.GutterStyle = "compact"
	}
	if !slices.Contains(BorderStyles, s.Editor.BorderStyle) {
		s.Editor.BorderStyle = "default"
	}
	if !slices.Contains(SelectionStyles, s.Editor.SelectionStyle) {
		s.Editor.SelectionStyle = SelectionStyleBackground
	}
	if !slices.Contains(SelectionStyles, s.Terminal.SelectionStyle) {
		s.Terminal.SelectionStyle = SelectionStyleBackground
	}
	s.Terminal.PaddingX = max(s.Terminal.PaddingX, 0)
	if !slices.Contains(SelectionStyles, s.Plugins.SelectionStyle) {
		s.Plugins.SelectionStyle = SelectionStyleInvert
	}
	seenPanels := make(map[string]bool)
	panelOrder := s.Sidebar.PanelOrder[:0]
	for _, id := range s.Sidebar.PanelOrder {
		if id == "" || seenPanels[id] {
			continue
		}
		seenPanels[id] = true
		panelOrder = append(panelOrder, id)
	}
	s.Sidebar.PanelOrder = panelOrder
	if s.Sidebar.Width < 0 {
		s.Sidebar.Width = 0
	}
	if s.Sidebar.CommitHistoryHeight < 0 {
		s.Sidebar.CommitHistoryHeight = 0
	}
	if !slices.Contains(SidebarTabStyles, s.Sidebar.TabStyle) {
		s.Sidebar.TabStyle = SidebarTabStyleLabel
	}
	s.Appearance.migrateChevrons()
	switch s.Editor.MergeToolbarPosition {
	case "top-left", "top-right", "bottom-left", "bottom-right":
	default:
		s.Editor.MergeToolbarPosition = "top-right"
	}
	if !slices.Contains(MergeViews, s.Editor.MergeConflictView) {
		s.Editor.MergeConflictView = MergeTwo
	}
	if !slices.Contains(DiffModes, s.Editor.DiffMode) {
		s.Editor.DiffMode = DiffModeSplit
	}
	if !slices.Contains(DiffContexts, s.Editor.DiffContext) {
		s.Editor.DiffContext = DiffContextChanges
	}
	if !slices.Contains(GitFileViews, s.Git.FileView) {
		s.Git.FileView = GitFileViewList
	}
	s.Git.PollInterval = int(s.Git.PollDuration() / time.Second)
	if !slices.Contains([]string{ImageProtocolAuto, ImageProtocolKitty, ImageProtocolNone}, s.Image.Protocol) {
		s.Image.Protocol = ImageProtocolAuto
	}
	if !slices.Contains(IconModes, s.Appearance.Icons) {
		s.Appearance.Icons = IconsNone
	}
	if !slices.Contains(ScrollbarGlyphModes, s.Appearance.ScrollbarGlyphs) {
		s.Appearance.ScrollbarGlyphs = ScrollbarGlyphsBlocks
	}
	if !slices.Contains(ColorDepths, s.Appearance.ColorDepth) {
		s.Appearance.ColorDepth = ColorDepthAuto
	}
	if s.Update.StartupCheckInterval != "" && !slices.Contains(UpdateCheckIntervals, s.Update.StartupCheckInterval) {
		s.Update.StartupCheckInterval = UpdateCheckDaily
	}
}

func LoadSettings() Settings {
	s, _ := ReadSettings()
	return s
}

func ReadSettings() (Settings, error) {
	for _, dir := range configPaths() {
		s, err := ReadSettingsFile(filepath.Join(dir, "settings.json"))
		if !os.IsNotExist(err) {
			return s, err
		}
	}
	s := DefaultSettings()
	normalizeSettings(&s)
	return s, nil
}

func ReadSettingsFile(path string) (Settings, error) {
	data, err := readSettingsFileBytes(path)
	if err != nil {
		s := DefaultSettings()
		normalizeSettings(&s)
		return s, err
	}
	s, err := DecodeSettings(data)
	if err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func DecodeSettings(data []byte) (Settings, error) {
	s := DefaultSettings()
	err := json.Unmarshal(data, &s)
	if err != nil {
		s = DefaultSettings()
	}
	normalizeSettings(&s)
	return s, err
}

// ReadSettingsObject returns only keys present on disk, before defaults or normalization.
func ReadSettingsObject(path string) (map[string]any, error) {
	data, err := readSettingsFileBytes(path)
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !json.Valid(data) {
		return nil, fmt.Errorf("%s: invalid settings JSON", path)
	}
	if err := decoder.Decode(&obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, fmt.Errorf("%s: expected a settings object", path)
	}
	return obj, nil
}

func SaveSettingsObject(path string, obj map[string]any) (Settings, error) {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return Settings{}, err
	}
	updated, err := DecodeSettings(data)
	if err != nil {
		return Settings{}, err
	}
	if err := writeFileAtomically(path, append(data, '\n'), 0644); err != nil {
		return Settings{}, err
	}
	return updated, nil
}

func SaveSettings(s Settings) error {
	return SaveSettingsFile(ConfigFilePath("settings.json"), s)
}

func SaveSettingsFile(path string, s Settings) error {
	if _, err := ReadSettingsFile(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomically(path, data, 0o644)
}

func writeFileAtomically(path string, data []byte, mode os.FileMode) (err error) {
	return writeFileAtomicallyWithRename(path, data, mode, renameSettingsFile)
}

func writeFileAtomicallyWithRename(path string, data []byte, mode os.FileMode, rename func(string, string) error) (err error) {
	path, err = resolveSettingsWritePath(path)
	if err != nil {
		return err
	}

	preserveMode := false
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
		preserveMode = true
	} else if !os.IsNotExist(statErr) {
		return statErr
	}

	staged, err := filewrite.Stage(path, mode, func(tmp *os.File) error {
		if preserveMode {
			if err := tmp.Chmod(mode); err != nil {
				return err
			}
			if err := preserveSettingsFileAccess(path, tmp.Name()); err != nil {
				return err
			}
		}
		_, err := tmp.Write(data)
		return err
	})
	if err != nil {
		return err
	}
	defer staged.Discard()
	return staged.Commit(func(from, to string) error {
		return replaceSettingsFile(from, to, rename)
	})
}

func resolveSettingsWritePath(path string) (string, error) {
	for range 255 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved, nil
		} else if !os.IsNotExist(err) {
			return "", err
		}

		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = filepath.Clean(target)
	}
	return "", fmt.Errorf("too many symlinks resolving settings path")
}

func boolPtr(b bool) *bool { return &b }
