package highlight

import "github.com/eugenioenko/ttt/internal/term"

// semanticTokenScopes maps LSP semantic token types to the TextMate scope whose
// color the token takes, so semantic tokens follow the same theme rules as the
// grammar's own tokens. Types without an entry are left to the grammar.
var semanticTokenScopes = map[string][]string{
	"namespace":     {"entity.name.namespace"},
	"type":          {"entity.name.type"},
	"class":         {"entity.name.type.class"},
	"enum":          {"entity.name.type.enum"},
	"interface":     {"entity.name.type.interface"},
	"struct":        {"entity.name.type.struct"},
	"typeParameter": {"entity.name.type.typeParameter"},
	"parameter":     {"variable.parameter"},
	"variable":      {"variable.other"},
	"property":      {"variable.other.property"},
	"enumMember":    {"variable.other.enummember"},
	"event":         {"variable.other.event"},
	"function":      {"entity.name.function"},
	"method":        {"entity.name.function.method"},
	"macro":         {"entity.name.function.macro"},
	"keyword":       {"keyword"},
	"modifier":      {"storage.modifier"},
	"comment":       {"comment"},
	"string":        {"string"},
	"number":        {"constant.numeric"},
	"regexp":        {"string.regexp"},
	"operator":      {"keyword.operator"},
	"decorator":     {"entity.name.function.decorator"},
}

// SemanticTokenStyle returns the style the active theme gives an LSP semantic
// token type. StyleDefault means the token inherits the grammar's color: the
// type is not one ttt maps, or the theme colors it as plain text.
func SemanticTokenStyle(tokenType string) term.Style {
	names, ok := semanticTokenScopes[tokenType]
	if !ok {
		return term.StyleDefault
	}
	if theme := CurrentTokenTheme(); theme != nil {
		return theme.resolve(names)
	}
	return classifyScopes(names)
}
