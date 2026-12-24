package highlight

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

// Every semantic token type the client advertises must have a rendering.
func TestSemanticTokenStylesCoverAdvertisedTypes(t *testing.T) {
	for _, tokenType := range lsp.SemanticTokenTypes() {
		style := (SemanticTokenKind{Type: tokenType}).Style()
		if style == term.StyleDefault {
			t.Errorf("style for %q = default, want a color", tokenType)
		}
	}
	if got := (SemanticTokenKind{Type: "notATokenType"}).Style(); got != term.StyleDefault {
		t.Errorf("unknown type style = %v, want default", got)
	}
}

func TestSemanticTokenStylesUseSyntaxStyles(t *testing.T) {
	SetTokenTheme(nil)
	t.Cleanup(func() { SetTokenTheme(nil) })
	tests := map[string]term.Style{
		"namespace":  term.StyleSyntaxNamespace,
		"type":       term.StyleSyntaxType,
		"class":      term.StyleSyntaxType,
		"parameter":  term.StyleSyntaxParameter,
		"variable":   term.StyleSyntaxVariable,
		"property":   term.StyleSyntaxProperty,
		"enumMember": term.StyleSyntaxReadonlyVariable,
		"function":   term.StyleSyntaxFunction,
		"method":     term.StyleSyntaxFunction,
		"modifier":   term.StyleDefault,
		"keyword":    term.StyleDefault,
		"comment":    term.StyleDefault,
		"string":     term.StyleDefault,
		"number":     term.StyleDefault,
		"regexp":     term.StyleDefault,
		"operator":   term.StyleDefault,
		"decorator":  term.StyleSyntaxDecorator,
	}
	for tokenType, want := range tests {
		if got := (SemanticTokenKind{Type: tokenType}).Style(); got != want {
			t.Errorf("style for %q = %v, want %v", tokenType, got, want)
		}
	}
}

// With a tokenColors theme the semantic token takes the theme's color for its
// TextMate equivalent, so it matches the grammar's tokens.
func TestSemanticTokenStylesFollowTokenTheme(t *testing.T) {
	theme := NewTokenTheme([]TokenRule{
		{Selector: "entity.name.function", Foreground: "#111111"},
		{Selector: "variable", Foreground: "#222222"},
	})
	if theme == nil {
		t.Fatal("theme did not compile")
	}
	SetTokenTheme(theme)
	t.Cleanup(func() { SetTokenTheme(nil) })

	if got, want := (SemanticTokenKind{Type: "function"}).Style(), theme.resolve([]string{"entity.name.function"}); got != want {
		t.Errorf("function style = %v, want %v", got, want)
	}
	if got, want := (SemanticTokenKind{Type: "variable"}).Style(), theme.resolve([]string{"variable.other"}); got != want {
		t.Errorf("variable style = %v, want %v", got, want)
	}
	if (SemanticTokenKind{Type: "function"}).Style() == (SemanticTokenKind{Type: "variable"}).Style() {
		t.Error("distinct token types share one style")
	}
	// A type the theme does not color stays with the grammar.
	if got := (SemanticTokenKind{Type: "namespace"}).Style(); got != term.StyleDefault {
		t.Errorf("namespace style = %v, want default", got)
	}
}

// The expected scopes are VS Code's, from tokenClassificationRegistry.ts, so a
// theme colors semantic tokens the same way in both editors. Decorators also try
// entity.name.function.decorator, which VS Code does not.
func TestSemanticTokenScopesMatchVSCode(t *testing.T) {
	tests := []struct {
		kind   SemanticTokenKind
		scopes []string
	}{
		{SemanticTokenKind{Type: "namespace"}, []string{"entity.name.namespace"}},
		{SemanticTokenKind{Type: "type"}, []string{"entity.name.type", "support.type"}},
		{SemanticTokenKind{Type: "type", DefaultLibrary: true}, []string{"support.type", "entity.name.type"}},
		{SemanticTokenKind{Type: "class"}, []string{"entity.name.type.class", "support.class"}},
		{SemanticTokenKind{Type: "class", DefaultLibrary: true}, []string{"support.class", "entity.name.type.class"}},
		{SemanticTokenKind{Type: "interface"}, []string{"entity.name.type.interface"}},
		{SemanticTokenKind{Type: "interface", DefaultLibrary: true}, []string{"support.class", "entity.name.type.interface"}},
		{SemanticTokenKind{Type: "struct"}, []string{"entity.name.type.struct"}},
		{SemanticTokenKind{Type: "enum"}, []string{"entity.name.type.enum"}},
		{SemanticTokenKind{Type: "typeParameter"}, []string{"entity.name.type.parameter"}},
		{SemanticTokenKind{Type: "function"}, []string{"entity.name.function", "support.function"}},
		{SemanticTokenKind{Type: "function", DefaultLibrary: true}, []string{"support.function", "entity.name.function"}},
		{SemanticTokenKind{Type: "method"}, []string{"entity.name.function.member", "support.function"}},
		{SemanticTokenKind{Type: "method", DefaultLibrary: true}, []string{"support.function", "entity.name.function.member"}},
		{SemanticTokenKind{Type: "member"}, []string{"entity.name.function.member", "support.function"}},
		{SemanticTokenKind{Type: "member", DefaultLibrary: true}, []string{"support.function", "entity.name.function.member"}},
		{SemanticTokenKind{Type: "macro"}, []string{"entity.name.function.preprocessor"}},
		{SemanticTokenKind{Type: "decorator"}, []string{"entity.name.decorator", "entity.name.function.decorator", "entity.name.function"}},
		{SemanticTokenKind{Type: "variable"}, []string{"variable.other.readwrite", "entity.name.variable"}},
		{SemanticTokenKind{Type: "variable", Readonly: true}, []string{"variable.other.constant", "variable.other.readwrite"}},
		{SemanticTokenKind{Type: "parameter"}, []string{"variable.parameter"}},
		{SemanticTokenKind{Type: "property"}, []string{"variable.other.property"}},
		{SemanticTokenKind{Type: "property", Readonly: true}, []string{"variable.other.constant.property", "variable.other.property"}},
		{SemanticTokenKind{Type: "property", DefaultLibrary: true}, []string{"support.variable.property", "variable.other.property"}},
		{SemanticTokenKind{Type: "property", Readonly: true, DefaultLibrary: true}, []string{"support.constant.property", "support.variable.property", "variable.other.constant.property", "variable.other.property"}},
		{SemanticTokenKind{Type: "enumMember"}, []string{"variable.other.enummember"}},
		{SemanticTokenKind{Type: "event"}, []string{"variable.other.event"}},
	}
	t.Cleanup(func() { SetTokenTheme(nil) })
	covered := map[string]bool{}
	for _, tc := range tests {
		covered[tc.kind.Type] = true
		// Dropping the scopes from the front checks each fallback in turn.
		for i := range tc.scopes {
			var rules []TokenRule
			for j, scope := range tc.scopes[i:] {
				rules = append(rules, TokenRule{Selector: scope, Foreground: []string{"#111111", "#222222", "#333333", "#444444"}[j]})
			}
			theme := NewTokenTheme(rules)
			SetTokenTheme(theme)
			if got, want := tc.kind.Style(), theme.resolve([]string{tc.scopes[i]}); got != want || got == term.StyleDefault {
				t.Errorf("%+v with rules for %v = %v, want the color of %s", tc.kind, tc.scopes[i:], got, tc.scopes[i])
			}
		}
	}
	for _, tokenType := range lsp.SemanticTokenTypes() {
		if !covered[tokenType] {
			t.Errorf("no VS Code scopes listed for %q", tokenType)
		}
	}
}

func TestSemanticTokenBuiltInVariablesKeepGrammarColor(t *testing.T) {
	t.Cleanup(func() { SetTokenTheme(nil) })
	for _, theme := range []*TokenTheme{nil, NewTokenTheme([]TokenRule{
		{Selector: "variable", Foreground: "#111111"},
		{Selector: "support", Foreground: "#222222"},
	})} {
		SetTokenTheme(theme)
		for _, readonly := range []bool{false, true} {
			kind := SemanticTokenKind{Type: "variable", DefaultLibrary: true, Readonly: readonly}
			if got := kind.Style(); got != term.StyleDefault {
				t.Errorf("%+v style = %v, want default", kind, got)
			}
		}
	}
}

func TestParseSemanticTokenKind(t *testing.T) {
	tests := map[string]struct {
		kind SemanticTokenKind
		ok   bool
	}{
		"":                                 {SemanticTokenKind{}, true},
		"type":                             {SemanticTokenKind{Type: "type"}, true},
		"variable.readonly":                {SemanticTokenKind{Type: "variable", Readonly: true}, true},
		"property.defaultLibrary.readonly": {SemanticTokenKind{Type: "property", Readonly: true, DefaultLibrary: true}, true},
		"keyword":                          {},
		"variable.static":                  {},
		"typo":                             {},
	}
	for value, want := range tests {
		if kind, ok := ParseSemanticTokenKind(value); kind != want.kind || ok != want.ok {
			t.Errorf("%q = %+v, %v, want %+v, %v", value, kind, ok, want.kind, want.ok)
		}
	}
}
