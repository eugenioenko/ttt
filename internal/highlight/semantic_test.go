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
