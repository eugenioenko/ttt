package highlight

import (
	"slices"
	"strings"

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
	// typescript-language-server reports methods under VS Code's older name.
	"member": {"entity.name.function.member", "support.function"},
	// VS Code falls back to entity.name.function; the narrower scope also picks
	// up the decorator color of themes that set one.
	"decorator": {"entity.name.decorator", "entity.name.function.decorator"},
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
	"member":    {"support.function"},
	"property":  {"support.variable.property"},
}

type SemanticTokenKind struct {
	Type                     string
	Readonly, DefaultLibrary bool
}

// IsSemanticTokenType reports whether ttt colors the type without a mapping.
func IsSemanticTokenType(name string) bool {
	_, ok := semanticTokenScopes[name]
	return ok
}

// ParseSemanticTokenKind reads a token type with optional modifiers, such as
// "variable.readonly". An empty string is the kind left to the grammar.
func ParseSemanticTokenKind(value string) (SemanticTokenKind, bool) {
	if value == "" {
		return SemanticTokenKind{}, true
	}
	name, modifiers, _ := strings.Cut(value, ".")
	kind := SemanticTokenKind{Type: name}
	if !IsSemanticTokenType(name) {
		return SemanticTokenKind{}, false
	}
	for modifiers != "" {
		var modifier string
		modifier, modifiers, _ = strings.Cut(modifiers, ".")
		switch modifier {
		case "readonly":
			kind.Readonly = true
		case "defaultLibrary":
			kind.DefaultLibrary = true
		default:
			return SemanticTokenKind{}, false
		}
	}
	return kind, true
}

// scopes lists the scopes to try, the most specific first.
func (k SemanticTokenKind) scopes() []string {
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
