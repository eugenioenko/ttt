package lsp

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestExpandSnippet(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		text  string
		stops []SnippetStop
	}{
		{
			name:  "html attribute",
			src:   `class="$1"`,
			text:  `class=""`,
			stops: []SnippetStop{{Index: 1, Offset: 7}},
		},
		{
			name:  "final cursor",
			src:   `align-items: $0;`,
			text:  `align-items: ;`,
			stops: []SnippetStop{{Index: 0, Offset: 13}},
		},
		{
			name:  "default",
			src:   `${1:div}`,
			text:  `div`,
			stops: []SnippetStop{{Index: 1, Length: 3}},
		},
		{
			name:  "nested",
			src:   `${1:foo ${2:bar}}`,
			text:  `foo bar`,
			stops: []SnippetStop{{Index: 1, Length: 7}, {Index: 2, Offset: 4, Length: 3}},
		},
		{
			name:  "nested mirror is included in enclosing mirror",
			src:   `${1:${2:foo} $2}/$1`,
			text:  `foo foo/foo foo`,
			stops: []SnippetStop{{Index: 1, Length: 7}, {Index: 2, Length: 3}, {Index: 2, Offset: 4, Length: 3}, {Index: 1, Offset: 8, Length: 7}},
		},
		{
			name:  "nested mirror grows parent and shifts later sibling",
			src:   `${1:${2:foo} $2}${3:bar}`,
			text:  `foo foobar`,
			stops: []SnippetStop{{Index: 1, Length: 7}, {Index: 2, Length: 3}, {Index: 2, Offset: 4, Length: 3}, {Index: 3, Offset: 7, Length: 3}},
		},
		{
			name:  "mirror does not grow preceding sibling placeholder",
			src:   `${1:foo}${2:bar}$1`,
			text:  `foobarfoo`,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 2, Offset: 3, Length: 3}, {Index: 1, Offset: 6, Length: 3}},
		},
		{
			name:  "bare mirror copies primary",
			src:   `${1:foo} $1`,
			text:  `foo foo`,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 1, Offset: 4, Length: 3}},
		},
		{
			name:  "empty definition grows from child mirror",
			src:   `${1:$2} ${2:foo} $1`,
			text:  `foo foo foo`,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 2, Length: 3}, {Index: 2, Offset: 4, Length: 3}, {Index: 1, Offset: 8, Length: 3}},
		},
		{
			name:  "nested empty definitions grow from child mirror",
			src:   `${1:${2:$3}} ${3:foo} $1 $2`,
			text:  `foo foo foo foo`,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 2, Length: 3}, {Index: 3, Length: 3}, {Index: 3, Offset: 4, Length: 3}, {Index: 1, Offset: 8, Length: 3}, {Index: 2, Offset: 12, Length: 3}},
		},
		{
			name:  "bare mirror shifts later stops",
			src:   `${1:foo} $1 $2`,
			text:  `foo foo `,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 1, Offset: 4, Length: 3}, {Index: 2, Offset: 8}},
		},
		{
			name:  "escaped dollar",
			src:   `\$1`,
			text:  `$1`,
			stops: nil,
		},
		{
			name:  "unknown variable becomes a placeholder",
			src:   `$primary`,
			text:  `primary`,
			stops: []SnippetStop{{Index: 1, Length: 7}},
		},
		{
			name:  "choice takes first option",
			src:   `${1|a,b|}`,
			text:  `a`,
			stops: []SnippetStop{{Index: 1, Length: 1}},
		},
		{
			name:  "multi line",
			src:   "a\n${1:b}\n$0",
			text:  "a\nb\n",
			stops: []SnippetStop{{Index: 1, Offset: 2, Length: 1}, {Index: 0, Offset: 4}},
		},
		{
			name:  "escaped choice comma",
			src:   `${1|one\,two,three|}`,
			text:  `one,two`,
			stops: []SnippetStop{{Index: 1, Length: 7}},
		},
		{
			name:  "escaped choice pipe",
			src:   `${1|a\|b,c|}`,
			text:  `a|b`,
			stops: []SnippetStop{{Index: 1, Length: 3}},
		},
		{
			name:  "escaped choice backslash",
			src:   `${1|a\\,b|}`,
			text:  `a\`,
			stops: []SnippetStop{{Index: 1, Length: 2}},
		},
		{
			name:  "escaped brace in default",
			src:   `${1:a\}b}`,
			text:  `a}b`,
			stops: []SnippetStop{{Index: 1, Length: 3}},
		},
		{
			name: "trailing dollar",
			src:  `abc$`,
			text: `abc$`,
		},
		{
			name: "trailing braced dollar",
			src:  `abc${`,
			text: `abc${`,
		},
		{
			name: "unterminated default",
			src:  `${1:a`,
			text: `${1:a`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandSnippet(tt.src, SnippetContext{})
			if got.Text != tt.text {
				t.Fatalf("text = %q, want %q", got.Text, tt.text)
			}
			if len(got.Stops) != len(tt.stops) {
				t.Fatalf("stops = %#v, want %#v", got.Stops, tt.stops)
			}
			for i := range tt.stops {
				if got.Stops[i] != tt.stops[i] {
					t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], tt.stops[i])
				}
			}
		})
	}
}

func TestExpandSnippetVariableTransforms(t *testing.T) {
	ctx := SnippetContext{FilePath: "/work/project/src/main.go", CurrentWord: "main"}
	tests := []struct {
		name  string
		src   string
		text  string
		stops []SnippetStop
	}{
		{
			name: "filename stem",
			src:  `${TM_FILENAME/(.*)\..+$/$1/}`,
			text: `main`,
		},
		{
			name:  "transform keeps later stops",
			src:   `x ${TM_FILENAME/(.*)\..+$/$1/} $2`,
			text:  `x main `,
			stops: []SnippetStop{{Index: 2, Offset: 7}},
		},
		{
			name: "conditional if capture",
			src:  `${TM_CURRENT_WORD/(main)/${1:+yes}/}`,
			text: `yes`,
		},
		{
			name: "conditional if missing capture",
			src:  `${TM_CURRENT_WORD/(main)(x)?/${2:+yes}/}`,
			text: ``,
		},
		{
			name: "conditional if else capture",
			src:  `${TM_CURRENT_WORD/(main)/${1:?yes:no}/}`,
			text: `yes`,
		},
		{
			name: "conditional if else missing capture",
			src:  `${TM_CURRENT_WORD/(main)(x)?/${2:?yes:no}/}`,
			text: `no`,
		},
		{
			name: "conditional else keeps capture",
			src:  `${TM_CURRENT_WORD/(main)/${1:-fallback}/}`,
			text: `main`,
		},
		{
			name: "conditional else replaces missing capture",
			src:  `${TM_CURRENT_WORD/(main)(x)?/${2:-fallback}/}`,
			text: `fallback`,
		},
		{
			name: "conditional default replaces missing capture",
			src:  `${TM_CURRENT_WORD/(main)(x)?/${2:fallback}/}`,
			text: `fallback`,
		},
		{
			name: "conditional branch keeps formatted capture-like text literal",
			src:  `${TM_CURRENT_WORD/(main)/${1:?${1:/upcase}:no}/}`,
			text: `${1:/upcase}`,
		},
		{
			name: "conditional branch keeps dollar-prefixed text literal",
			src:  `${TM_CURRENT_WORD/(main)/${1:?price $10:no}/}`,
			text: `price $10`,
		},
		{
			name: "conditional else keeps dollar-prefixed text literal",
			src:  `${TM_CURRENT_WORD/(main)(x)?/${2:?yes:$10}/}`,
			text: `$10`,
		},
		{
			name: "conditional else on unmatched regex",
			src:  `${TM_CURRENT_WORD/missing/${1:-fallback}/}`,
			text: `fallback`,
		},
		{
			name: "conditional else on unmatched regex keeps dollar-prefixed text literal",
			src:  `${TM_CURRENT_WORD/missing/${1:-cost $10}/}`,
			text: `cost $10`,
		},
		{
			name: "conditional branch keeps escaped dollar literal",
			src:  `${TM_CURRENT_WORD/(main)/${1:+cost \$5}/}`,
			text: `cost $5`,
		},
		{
			name: "conditional branch keeps doubled dollar literal",
			src:  `${TM_CURRENT_WORD/(main)/${1:+cost $$5}/}`,
			text: `cost $$5`,
		},
		{
			name: "global option replaces every match",
			src:  `${TM_FILENAME/./X/g}`,
			text: `XXXXXXX`,
		},
		{
			name: "case conversion in braced format expression",
			src:  `${TM_CURRENT_WORD/(.*)/${1:/upcase}/}`,
			text: `MAIN`,
		},
		{
			name: "overflowing unbraced capture number is ignored",
			src:  `${TM_CURRENT_WORD/(.*)/$999999999999999999999999999999999999/}`,
			text: ``,
		},
		{
			name: "overflowing braced capture number is ignored",
			src:  `${TM_CURRENT_WORD/(.*)/${999999999999999999999999999999999999}/}`,
			text: ``,
		},
		{
			name: "empty value is passed through transform",
			src:  `${TM_SELECTED_TEXT/(.*)/empty-$1/}`,
			text: `empty-`,
		},
		{
			name: "empty transform result stays empty",
			src:  `${TM_SELECTED_TEXT/a/replacement/}`,
			text: ``,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandSnippet(tt.src, ctx)
			if got.Text != tt.text {
				t.Fatalf("text = %q, want %q", got.Text, tt.text)
			}
			if len(got.Stops) != len(tt.stops) {
				t.Fatalf("stops = %#v, want %#v", got.Stops, tt.stops)
			}
			for i := range tt.stops {
				if got.Stops[i] != tt.stops[i] {
					t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], tt.stops[i])
				}
			}
		})
	}
}

func TestExpandSnippetUnknownVariablesBecomePlaceholders(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		text  string
		stops []SnippetStop
	}{
		{
			name:  "unbraced unknown variable",
			src:   `$CUSTOM_NAME`,
			text:  `CUSTOM_NAME`,
			stops: []SnippetStop{{Index: 1, Length: 11}},
		},
		{
			name:  "braced unknown variable",
			src:   `${CUSTOM_NAME}`,
			text:  `CUSTOM_NAME`,
			stops: []SnippetStop{{Index: 1, Length: 11}},
		},
		{
			name:  "unknown variable follows explicit indexes",
			src:   `$CUSTOM_NAME ${2:x}`,
			text:  `CUSTOM_NAME x`,
			stops: []SnippetStop{{Index: 3, Length: 11}, {Index: 2, Offset: 12, Length: 1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandSnippet(tt.src, SnippetContext{})
			if got.Text != tt.text {
				t.Fatalf("text = %q, want %q", got.Text, tt.text)
			}
			if len(got.Stops) != len(tt.stops) {
				t.Fatalf("stops = %#v, want %#v", got.Stops, tt.stops)
			}
			for i := range tt.stops {
				if got.Stops[i] != tt.stops[i] {
					t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], tt.stops[i])
				}
			}
		})
	}
}

func TestExpandSnippetUnknownVariableStopsDoNotOverflow(t *testing.T) {
	got := ExpandSnippet(fmt.Sprintf(`${%d:foo} $CUSTOM_NAME $0`, math.MaxInt), SnippetContext{})
	if got.Text != "foo CUSTOM_NAME " {
		t.Fatalf("text = %q, want %q", got.Text, "foo CUSTOM_NAME ")
	}
	want := []SnippetStop{{Index: math.MaxInt, Length: 3}, {Index: 0, Offset: 16}}
	if len(got.Stops) != len(want) {
		t.Fatalf("stops = %#v, want %#v", got.Stops, want)
	}
	for i := range want {
		if got.Stops[i] != want[i] {
			t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], want[i])
		}
	}
	if first, ok := got.FirstStop(); !ok || first.Index != math.MaxInt {
		t.Fatalf("FirstStop() = %#v, %v; want index %d", first, ok, math.MaxInt)
	}

	got = ExpandSnippet(fmt.Sprintf(`${%d:foo} $A $B`, math.MaxInt-1), SnippetContext{})
	if got.Text != "foo A B" {
		t.Fatalf("text = %q, want %q", got.Text, "foo A B")
	}
	want = []SnippetStop{{Index: math.MaxInt - 1, Length: 3}, {Index: math.MaxInt, Offset: 4, Length: 1}}
	if len(got.Stops) != len(want) {
		t.Fatalf("stops = %#v, want %#v", got.Stops, want)
	}
	for i := range want {
		if got.Stops[i] != want[i] {
			t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], want[i])
		}
	}
}

func TestExpandSnippetResolvesOwnedMirrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		text string
	}{
		{
			name: "mirrors after nested definition are outside",
			src:  `${1:${2:x}}$1$2`,
			text: `xxx`,
		},
		{
			name: "nested mirror resolves to outside primary",
			src:  `${1:foo $2} ${2:bar} $1`,
			text: `foo bar bar foo bar`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandSnippet(tt.src, SnippetContext{})
			if got.Text != tt.text {
				t.Fatalf("text = %q, want %q", got.Text, tt.text)
			}
		})
	}
}

func TestExpandSnippetNestedMirrorsDoNotGrowExponentially(t *testing.T) {
	const n = 12
	var src strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&src, "${%d:", i)
	}
	src.WriteString("x")
	src.WriteString(strings.Repeat("}", n))
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&src, "$%d", i)
	}

	got := ExpandSnippet(src.String(), SnippetContext{})
	if want := strings.Repeat("x", n+1); got.Text != want {
		t.Fatalf("text = %q, want %q", got.Text, want)
	}
}

func TestExpandSnippetUnterminatedDefaultsTerminate(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&b, "${%d:a ", i)
	}
	src := b.String()

	got := ExpandSnippet(src, SnippetContext{})
	if got.Text != src {
		t.Fatalf("text changed: got %q, want input unchanged", got.Text)
	}
	if len(got.Stops) != 0 {
		t.Fatalf("stops = %#v, want none", got.Stops)
	}
}

func TestExpandSnippetVariables(t *testing.T) {
	ctx := SnippetContext{
		FilePath:        "/work/project/src/main.go",
		WorkspaceFolder: "/work/project",
		SelectedText:    "picked",
		CurrentLine:     "func main() {",
		CurrentWord:     "main",
		LineIndex:       4,
		LineNumber:      5,
		CursorIndex:     0,
		CursorNumber:    1,
	}
	tests := []struct {
		name  string
		src   string
		text  string
		stops []SnippetStop
	}{
		{name: "filename", src: `$TM_FILENAME`, text: `main.go`},
		{name: "braced filename base", src: `${TM_FILENAME_BASE}`, text: `main`},
		{name: "directory", src: `$TM_DIRECTORY`, text: `/work/project/src`},
		{name: "file path", src: `${TM_FILEPATH}`, text: `/work/project/src/main.go`},
		{name: "relative file path", src: `$RELATIVE_FILEPATH`, text: `src/main.go`},
		{name: "workspace name", src: `$WORKSPACE_NAME`, text: `project`},
		{name: "workspace folder", src: `${WORKSPACE_FOLDER}`, text: `/work/project`},
		{name: "selected text", src: `$TM_SELECTED_TEXT`, text: `picked`},
		{name: "current line", src: `$TM_CURRENT_LINE`, text: `func main() {`},
		{name: "current word", src: `$TM_CURRENT_WORD`, text: `main`},
		{name: "line index", src: `$TM_LINE_INDEX`, text: `4`},
		{name: "line number", src: `$TM_LINE_NUMBER`, text: `5`},
		{name: "cursor index", src: `$CURSOR_INDEX`, text: `0`},
		{name: "cursor number", src: `$CURSOR_NUMBER`, text: `1`},
		{name: "default variable", src: `${TM_SELECTED_TEXT:fallback}`, text: `picked`},
		{name: "empty variable uses default", src: `${UNKNOWN_VAR:fallback}`, text: `fallback`},
		{
			name:  "variable before placeholder",
			src:   `${1:foo} $TM_FILENAME $0`,
			text:  `foo main.go `,
			stops: []SnippetStop{{Index: 1, Length: 3}, {Index: 0, Offset: 12}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExpandSnippet(tt.src, ctx)
			if got.Text != tt.text {
				t.Fatalf("text = %q, want %q", got.Text, tt.text)
			}
			if len(got.Stops) != len(tt.stops) {
				t.Fatalf("stops = %#v, want %#v", got.Stops, tt.stops)
			}
			for i := range tt.stops {
				if got.Stops[i] != tt.stops[i] {
					t.Fatalf("stop %d = %#v, want %#v", i, got.Stops[i], tt.stops[i])
				}
			}
		})
	}
}

func TestExpandSnippetVariableWithEmptyContextUsesDefault(t *testing.T) {
	got := ExpandSnippet(`${TM_SELECTED_TEXT:fallback}`, SnippetContext{})
	if got.Text != "fallback" {
		t.Fatalf("text = %q, want %q", got.Text, "fallback")
	}
	got = ExpandSnippet(`${TM_FILENAME}`, SnippetContext{FilePath: "/work/main.go"})
	if got.Text != "main.go" {
		t.Fatalf("text = %q, want %q", got.Text, "main.go")
	}
}

func TestSnippetExpansionFirstStop(t *testing.T) {
	tests := []struct {
		name string
		exp  SnippetExpansion
		want SnippetStop
		ok   bool
	}{
		{
			name: "lowest numbered stop",
			exp:  SnippetExpansion{Stops: []SnippetStop{{Index: 2}, {Index: 1}, {Index: 0}}},
			want: SnippetStop{Index: 1},
			ok:   true,
		},
		{
			name: "falls back to zero",
			exp:  SnippetExpansion{Stops: []SnippetStop{{Index: 0}}},
			want: SnippetStop{Index: 0},
			ok:   true,
		},
		{
			name: "no stops",
			exp:  SnippetExpansion{},
			ok:   false,
		},
		{
			name: "duplicate keeps first",
			exp:  SnippetExpansion{Stops: []SnippetStop{{Index: 1, Offset: 4}, {Index: 1, Offset: 2}}},
			want: SnippetStop{Index: 1, Offset: 2},
			ok:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.exp.FirstStop()
			if ok != tt.ok || got != tt.want {
				t.Fatalf("FirstStop() = %#v, %v; want %#v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
