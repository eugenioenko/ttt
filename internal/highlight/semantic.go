package highlight

import (
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/term"
)

// semanticTokenScopes maps LSP semantic token types to TextMate scopes, so
// semantic tokens follow the same theme rules as the grammar's own tokens. The
// first scope the theme colors wins. The scopes and their order are VS Code's
// (tokenClassificationRegistry.ts). Types without an entry are left to the
// grammar.
var semanticTokenScopes = map[string][]string{
	"namespace":     {"entity.name.namespace"},
	"type":          {"entity.name.type", "support.type"},
	"class":         {"entity.name.type.class", "support.class"},
	"enum":          {"entity.name.type.enum"},
	"interface":     {"entity.name.type.interface"},
	"struct":        {"entity.name.type.struct"},
	"typeParameter": {"entity.name.type.parameter"},
	"parameter":     {"variable.parameter"},
	"variable":      {"variable.other.readwrite", "entity.name.variable"},
	"property":      {"variable.other.property"},
	"enumMember":    {"variable.other.enummember"},
	"event":         {"variable.other.event"},
	"function":      {"entity.name.function", "support.function"},
	"method":        {"entity.name.function.member", "support.function"},
	"macro":         {"entity.name.function.preprocessor"},
	"decorator":     {"entity.name.decorator", "entity.name.function.decorator"},
}

var readonlyTokenScopes = map[string][]string{
	"variable": {"variable.other.constant"},
	"property": {"variable.other.constant.property"},
}

var defaultLibraryTokenScopes = map[string][]string{
	"type":      {"support.type"},
	"class":     {"support.class"},
	"interface": {"support.class"},
	"function":  {"support.function"},
	"method":    {"support.function"},
	"property":  {"support.variable.property"},
}

type SemanticTokenKind struct {
	Type                     string
	Readonly, DefaultLibrary bool
}

// scopes lists the scopes to try, the most specific first.
func (k SemanticTokenKind) scopes() []string {
	// typescript-language-server reports methods under VS Code's older name.
	if k.Type == "member" {
		k.Type = "method"
	}
	// Unlike VS Code, built-in variables such as console and Go's nil keep the
	// grammar's color, which is more specific than one shared by all of them.
	if k.Type == "variable" && k.DefaultLibrary {
		return nil
	}
	var scopes []string
	if k.Type == "property" && k.DefaultLibrary && k.Readonly {
		scopes = append(scopes, "support.constant.property")
	}
	if k.DefaultLibrary {
		scopes = append(scopes, defaultLibraryTokenScopes[k.Type]...)
	}
	if k.Readonly {
		scopes = append(scopes, readonlyTokenScopes[k.Type]...)
	}
	return slices.Concat(scopes, semanticTokenScopes[k.Type])
}

func (k SemanticTokenKind) Style() term.Style {
	resolve := classifyScopes
	if theme := CurrentTokenTheme(); theme != nil {
		resolve = theme.resolve
	}
	for _, scope := range k.scopes() {
		if style := resolve([]string{scope}); style != term.StyleDefault {
			return style
		}
	}
	return term.StyleDefault
}
