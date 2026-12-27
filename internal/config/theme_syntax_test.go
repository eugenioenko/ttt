package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config/themes"
)

func TestFineSyntaxSlotsInheritTheirParent(t *testing.T) {
	th := ThemeConfig{
		Default: StyleDef{Fg: "#dddddd"},
		Danger:  StyleDef{Fg: "#ff0000"},
		Syntax: SyntaxStyles{
			Comment:     StyleDef{Fg: "#000001"},
			String:      StyleDef{Fg: "#000002"},
			Keyword:     StyleDef{Fg: "#000003", Italic: true},
			Function:    StyleDef{Fg: "#000006"},
			Type:        StyleDef{Fg: "#000007"},
			Variable:    StyleDef{Fg: "#000009"},
			Punctuation: StyleDef{Fg: "#00000a"},
			Tag:         StyleDef{Fg: "#00000b"},
		},
	}
	th.ResolveColors()
	s := th.Syntax

	for name, tc := range map[string]struct{ got, want StyleDef }{
		"regexp":           {s.Regexp, s.String},
		"quote":            {s.Quote, s.Comment},
		"control":          {s.Control, s.Keyword},
		"storage":          {s.Storage, s.Keyword},
		"constant":         {s.Constant, s.Keyword},
		"self":             {s.Self, s.Keyword},
		"escape":           {s.Escape, s.String},
		"parameter":        {s.Parameter, s.Variable},
		"property":         {s.Property, s.Variable},
		"namespace":        {s.Namespace, s.Type},
		"decorator":        {s.Decorator, s.Function},
		"link":             {s.Link, s.String},
		"code":             {s.Code, s.String},
		"interpolation":    {s.Interpolation, s.Punctuation},
		"selector":         {s.Selector, s.Tag},
		"readonlyVariable": {s.ReadonlyVariable, s.Variable},
		"inserted":         {s.Inserted, th.Diff.Added},
		"deleted":          {s.Deleted, th.Diff.Deleted},
		"heading":          {s.Heading, StyleDef{Fg: "#000003", Italic: true, Bold: true}},
		"bold":             {s.Bold, StyleDef{Fg: "#dddddd", Bold: true}},
		"italic":           {s.Italic, StyleDef{Fg: "#dddddd", Italic: true}},
		"invalid":          {s.Invalid, StyleDef{Fg: "#ff0000"}},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %+v, want %+v", name, tc.got, tc.want)
		}
	}
}

func TestFineSyntaxSlotSetByThemeIsKept(t *testing.T) {
	th := ThemeConfig{Syntax: SyntaxStyles{
		Keyword: StyleDef{Fg: "#111111"},
		Control: StyleDef{Fg: "#222222"},
		Heading: StyleDef{Fg: "#333333"},
	}}
	th.ResolveColors()
	if th.Syntax.Control != (StyleDef{Fg: "#222222"}) {
		t.Errorf("control = %+v, want the theme's own value", th.Syntax.Control)
	}
	if th.Syntax.Heading != (StyleDef{Fg: "#333333"}) {
		t.Errorf("heading = %+v, want the theme's own value without implied bold", th.Syntax.Heading)
	}
}

func TestVSCodeThemesSetFineSyntaxSlots(t *testing.T) {
	// Themes ported from VS Code set every slot to the source theme's color.
	for _, name := range []string{
		"default-dark.json", "default-light.json", "vscode-dark-plus.json", "dracula.json",
		"monokai.json", "nord.json", "one-dark.json", "solarized-dark.json", "solarized-light.json",
	} {
		data, err := themes.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var raw struct {
			Syntax map[string]StyleDef `json:"syntax"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{
			"regexp", "heading", "bold", "italic", "quote", "inserted", "deleted", "invalid",
			"control", "storage", "constant", "escape", "parameter", "property", "self",
			"namespace", "decorator", "link", "code", "interpolation", "selector", "readonlyVariable",
		} {
			if raw.Syntax[key] == (StyleDef{}) {
				t.Errorf("%s: syntax.%s is not set", name, key)
			}
		}
	}
}

func TestTokenColorsAcceptVSCodeShapes(t *testing.T) {
	var th ThemeConfig
	err := json.Unmarshal([]byte(`{"tokenColors": [
		{"name": "x", "scope": "comment, string.quoted", "settings": {"foreground": "#111111"}},
		{"scope": ["keyword", "storage"], "settings": {"fontStyle": ""}},
		{"scope": "markup.bold", "settings": {"fontStyle": "bold"}}
	]}`), &th)
	if err != nil {
		t.Fatal(err)
	}
	if got := th.TokenColors[0].Scope; len(got) != 2 || got[0] != "comment" || got[1] != "string.quoted" {
		t.Errorf("comma-separated scope = %q", got)
	}
	if got := th.TokenColors[1].Scope; len(got) != 2 || got[1] != "storage" {
		t.Errorf("scope list = %q", got)
	}
	if fs := th.TokenColors[1].Settings.FontStyle; fs == nil || *fs != "" {
		t.Errorf("explicit empty fontStyle = %v, want pointer to empty", fs)
	}
	if th.TokenColors[0].Settings.FontStyle != nil {
		t.Error("absent fontStyle should be nil")
	}
}

func TestHoverHighlightDiffersFromPopupText(t *testing.T) {
	const text = "#dddddd"
	for name, tc := range map[string]struct {
		set, parameter, typ, want string
	}{
		"theme's own":             {"#000001", "#000002", "#000003", "#000001"},
		"parameter":               {"", "#000002", "#000003", "#000002"},
		"type":                    {"", "#DDDDDD", "#000003", "#000003"},
		"string":                  {"", text, text, "#000004"},
		"parameter from variable": {"", "", "#000003", "#000005"},
	} {
		th := ThemeConfig{
			Default: StyleDef{Fg: "#ffffff"},
			Dialog:  DialogStyles{Item: StyleDef{Fg: text}},
			Hover:   HoverStyles{Highlight: StyleDef{Fg: tc.set}},
			Syntax: SyntaxStyles{
				Variable:  StyleDef{Fg: "#000005"},
				Parameter: StyleDef{Fg: tc.parameter},
				Type:      StyleDef{Fg: tc.typ},
				String:    StyleDef{Fg: "#000004"},
			},
		}
		th.ResolveColors()
		if got := th.Hover.Highlight.Fg; got != tc.want {
			t.Errorf("%s: highlight = %s, want %s", name, got, tc.want)
		}
	}
}

func TestEmbeddedThemesHighlightDiffersFromPopupText(t *testing.T) {
	entries, err := themes.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := themes.FS.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		var th ThemeConfig
		if err := json.Unmarshal(data, &th); err != nil {
			t.Fatal(err)
		}
		th.ResolveColors()
		text := th.Dialog.Item.Fg
		if text == "" {
			text = th.Default.Fg
		}
		if strings.EqualFold(th.Hover.Highlight.Fg, text) {
			t.Errorf("%s: the active argument has the popup's text color %s", entry.Name(), text)
		}
	}
}
