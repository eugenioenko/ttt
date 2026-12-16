package highlight

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/lsp"
	"github.com/eugenioenko/ttt/internal/term"
)

// Every semantic token type the client advertises must have a rendering.
func TestSemanticTokenStylesCoverAdvertisedTypes(t *testing.T) {
	for _, tokenType := range lsp.SemanticTokenTypes() {
		style := SemanticTokenStyle(tokenType)
		if style == term.StyleDefault {
			t.Errorf("SemanticTokenStyle(%q) = default, want a color", tokenType)
		}
	}
	if got := SemanticTokenStyle("notATokenType"); got != term.StyleDefault {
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
		"keyword":    term.StyleSyntaxKeyword,
		"comment":    term.StyleSyntaxComment,
		"string":     term.StyleSyntaxString,
		"number":     term.StyleSyntaxNumber,
		"regexp":     term.StyleSyntaxRegexp,
		"operator":   term.StyleSyntaxOperator,
		"decorator":  term.StyleSyntaxDecorator,
	}
	for tokenType, want := range tests {
		if got := SemanticTokenStyle(tokenType); got != want {
			t.Errorf("SemanticTokenStyle(%q) = %v, want %v", tokenType, got, want)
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

	if got, want := SemanticTokenStyle("function"), theme.resolve([]string{"entity.name.function"}); got != want {
		t.Errorf("function style = %v, want %v", got, want)
	}
	if got, want := SemanticTokenStyle("variable"), theme.resolve([]string{"variable.other"}); got != want {
		t.Errorf("variable style = %v, want %v", got, want)
	}
	if SemanticTokenStyle("function") == SemanticTokenStyle("variable") {
		t.Error("distinct token types share one style")
	}
	// A type the theme does not color stays with the grammar.
	if got := SemanticTokenStyle("comment"); got != term.StyleDefault {
		t.Errorf("comment style = %v, want default", got)
	}
}
