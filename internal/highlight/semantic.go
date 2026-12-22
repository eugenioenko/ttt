package highlight

import "github.com/eugenioenko/ttt/v2/internal/term"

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
	"decorator":     {"entity.name.function.decorator"},
}

type SemanticTokenKind struct {
	Type                     string
	Readonly, DefaultLibrary bool
}

func (k SemanticTokenKind) Style() term.Style {
	names := semanticTokenScopes[k.Type]
	switch {
	case k.Type == "variable" && k.Readonly:
		names = []string{"variable.other.constant"}
	case k.Type == "variable" && k.DefaultLibrary:
		// Built-in objects such as console have language-specific grammar scopes.
		return term.StyleDefault
	case k.Type == "function" && k.DefaultLibrary:
		names = []string{"support.function"}
	case k.Type == "type" && k.DefaultLibrary:
		names = []string{"support.type"}
	}
	if len(names) == 0 {
		return term.StyleDefault
	}
	if theme := CurrentTokenTheme(); theme != nil {
		return theme.resolve(names)
	}
	return classifyScopes(names)
}
