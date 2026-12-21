// Package icons resolves named UI glyphs to a user override, their Nerd Font
// form or their plain form.
package icons

import (
	"fmt"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/textwidth"
)

type Name string

const (
	DebugContinue     Name = "debug-continue"
	DebugPause        Name = "debug-pause"
	DebugDetach       Name = "debug-detach"
	DebugStop         Name = "debug-stop"
	DebugStepOver     Name = "debug-step-over"
	DebugStepIn       Name = "debug-step-in"
	DebugStepOut      Name = "debug-step-out"
	Breakpoint        Name = "breakpoint"
	PendingBreakpoint Name = "breakpoint-pending"
	DebugExecution    Name = "debug-execution"
	Branch            Name = "branch"
	GitMerge          Name = "git-merge"
	Commit            Name = "commit"
	BlameAuthor       Name = "blame-author"
	Copy              Name = "copy"
	Lock              Name = "lock"
	Pinned            Name = "pinned"

	MergeUnchecked Name = "merge-unchecked"
	MergeChecked   Name = "merge-checked"
	Undo           Name = "undo"
	ChevronRight   Name = "chevron-right"
	ChevronLeft    Name = "chevron-left"
	ChevronDown    Name = "chevron-down"
	ChevronUp      Name = "chevron-up"
	Submenu        Name = "submenu"
	ArrowLeft      Name = "arrow-left"
	ArrowRight     Name = "arrow-right"
	ArrowUp        Name = "arrow-up"
	ArrowDown      Name = "arrow-down"
	Close          Name = "close"
	Dirty          Name = "dirty"
	More           Name = "more"
	Preview        Name = "markdown-preview"
	Source         Name = "markdown-source"
	Add            Name = "add"
	Remove         Name = "remove"
	Discard        Name = "discard"
	Replace        Name = "replace"
	ReplaceAll     Name = "replace-all"
	Reload         Name = "reload"
	Ellipsis       Name = "ellipsis"
	List           Name = "list"

	Function  Name = "function"
	Class     Name = "class"
	Interface Name = "interface"
	Module    Name = "module"
	Field     Name = "field"
	Constant  Name = "constant"
	Variable  Name = "variable"
	String    Name = "string"
	Keyword   Name = "keyword"
	Snippet   Name = "snippet"
	Symbol    Name = "symbol"

	PanelExplorer Name = "panel-explorer"
	PanelSearch   Name = "panel-search"
	PanelChanges  Name = "panel-changes"
	PanelOutline  Name = "panel-outline"
	PanelPlugins  Name = "panel-plugins"
	PanelApps     Name = "panel-apps"
	PanelDebug    Name = "panel-debug"
)

const (
	TriangleUp        = "▲"
	TriangleDown      = "▼"
	PlainChevronRight = '›'
	PlainChevronDown  = '⌄'
	PlainChevronLeft  = '‹'
	PlainChevronUp    = '⌃'
)

type glyphs struct {
	Plain string
	Nerd  string
}

var table = map[Name]glyphs{
	DebugContinue:     {Plain: "⏵", Nerd: "\ueacf"},
	DebugPause:        {Plain: "⏸", Nerd: "\uf04c"},
	DebugDetach:       {Plain: "⏏", Nerd: "\uf052"},
	DebugStop:         {Plain: "∎", Nerd: "\uf04d"},
	DebugStepOver:     {Plain: "↷", Nerd: "\uead6"},
	DebugStepIn:       {Plain: "⤓", Nerd: "\uead4"},
	DebugStepOut:      {Plain: "⤒", Nerd: "\uead5"},
	Breakpoint:        {Plain: "⦁", Nerd: "\U000f0765"},
	PendingBreakpoint: {Plain: "◦", Nerd: "\uf1db"},
	DebugExecution:    {Plain: "▶", Nerd: "\uf04b"},
	Branch:            {Plain: "⎇", Nerd: "\ue702"},
	GitMerge:          {Plain: "⎇", Nerd: "\uf419"},
	Commit:            {Plain: "●", Nerd: "\ueafc"},
	BlameAuthor:       {Plain: "♙", Nerd: "\ueb99"},
	Copy:              {Plain: "❐", Nerd: "\U000f018f"},
	Lock:              {Plain: "⚿", Nerd: ""},
	Pinned:            {Plain: "♦", Nerd: ""},

	ChevronRight: {Plain: string(PlainChevronRight), Nerd: ""},
	ChevronLeft:  {Plain: string(PlainChevronLeft), Nerd: ""},
	ChevronDown:  {Plain: string(PlainChevronDown), Nerd: ""},
	ChevronUp:    {Plain: string(PlainChevronUp), Nerd: ""},
	Submenu:      {Plain: string(PlainChevronRight), Nerd: ""},
	ArrowLeft:    {Plain: string(PlainChevronLeft), Nerd: ""},
	ArrowRight:   {Plain: string(PlainChevronRight), Nerd: ""},
	ArrowUp:      {Plain: "↑", Nerd: "↑"},
	ArrowDown:    {Plain: "↓", Nerd: "↓"},
	Close:        {Plain: "✕", Nerd: "✕"},
	Dirty:        {Plain: "●", Nerd: "●"},
	More:         {Plain: "⋮", Nerd: "⋮"},
	Preview:      {Plain: "▤", Nerd: "\ueb28"},
	Source:       {Plain: "#", Nerd: "\uf121"},
	Add:          {Plain: "+", Nerd: "+"},
	Remove:       {Plain: "−", Nerd: "−"},
	Discard:      {Plain: "✕", Nerd: "✕"},
	Replace:      {Plain: "⟳", Nerd: ""},
	ReplaceAll:   {Plain: "⟳", Nerd: "\ueb3c"},
	Reload:       {Plain: "↻", Nerd: "↻"},
	Ellipsis:     {Plain: "⋯", Nerd: "⋯"},
	List:         {Plain: "≣", Nerd: "\ueb85"},

	Function:  {Plain: "ƒ", Nerd: ""},
	Class:     {Plain: "◆", Nerd: ""},
	Interface: {Plain: "◇", Nerd: ""},
	Module:    {Plain: "▤", Nerd: ""},
	Field:     {Plain: "▪", Nerd: ""},
	Constant:  {Plain: "●", Nerd: ""},
	Variable:  {Plain: "●", Nerd: ""},
	String:    {Plain: "§", Nerd: ""},
	Keyword:   {Plain: "■", Nerd: ""},
	Snippet:   {Plain: "■", Nerd: ""},
	Symbol:    {Plain: "•", Nerd: ""},

	MergeUnchecked: {Plain: "☐", Nerd: "󰄱"},
	MergeChecked:   {Plain: "☑", Nerd: "󰄲"},
	Undo:           {Plain: "↶", Nerd: "\uf0e2"},
	PanelExplorer:  {Plain: "⌂", Nerd: "\ueaf0"},
	PanelSearch:    {Plain: "⌕", Nerd: "\uea6d"},
	PanelChanges:   {Plain: "⎇", Nerd: "\uea68"},
	PanelOutline:   {Plain: "ƒ", Nerd: "\ueb86"},
	PanelPlugins:   {Plain: "⧉", Nerd: "\ueae6"},
	PanelApps:      {Plain: "⏵", Nerd: "\U000f003b"},
	PanelDebug:     {Plain: "⌖", Nerd: "\ueb91"},
}

var (
	activeMode string
	overrides  = map[Name]string{}
)

// Configure sets the icon mode and user overrides used by Rune, and the
// overrides used by Get. An override must be one single-width rune for a known
// icon; each one that is not is ignored and reported in the returned warnings.
func Configure(mode string, userOverrides map[string]string) (warnings []string) {
	activeMode = mode
	overrides = map[Name]string{}
	for key, value := range userOverrides {
		name := Name(key)
		if _, ok := table[name]; !ok {
			warnings = append(warnings, fmt.Sprintf("unknown icon %q in appearance.overrides", key))
			continue
		}
		if r := []rune(value); len(r) != 1 || textwidth.Rune(r[0]) != 1 {
			warnings = append(warnings, fmt.Sprintf("icon override %q must be one single-width character, got %q", key, value))
			continue
		}
		overrides[name] = value
	}
	return warnings
}

func Get(mode string, name Name) string {
	if o, ok := overrides[name]; ok {
		return o
	}
	g := table[name]
	if mode == config.IconsNerdFont && g.Nerd != "" {
		if (name != DebugExecution && name != Breakpoint) || textwidth.String(g.Nerd) == 1 {
			return g.Nerd
		}
	}
	if name == Preview && textwidth.Rune('▤') > 1 {
		return "P"
	}
	if name == DebugExecution && textwidth.Rune('▶') > 1 {
		return ">"
	}
	return g.Plain
}

func Active(name Name) string { return Get(activeMode, name) }

// Rune returns name's glyph for the configured icon mode.
func Rune(name Name) rune {
	return []rune(Get(activeMode, name))[0]
}

func IsNerd(mode string) bool { return mode == config.IconsNerdFont }

func ActiveIsNerd() bool { return IsNerd(activeMode) }
