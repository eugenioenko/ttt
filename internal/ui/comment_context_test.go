package ui

import (
	"slices"
	"testing"
)

func assertTextContexts(t *testing.T, lang string, lines []string, want []textContext) {
	t.Helper()
	got := classifyTextContexts(lines, lang)
	if !slices.Equal(got, want) {
		for i := range lines {
			if i >= len(got) || got[i] != want[i] {
				t.Errorf("%s line %d %q = %v, want %v", lang, i, lines[i], got[i], want[i])
			}
		}
		t.Fatalf("%s contexts = %v, want %v", lang, got, want)
	}
}

func TestClassifyTextContextsVue(t *testing.T) {
	lines := []string{
		"<template>",
		"  <div class=\"a\">",
		"    {{ name }}",
		"    <p>text</p>",
		"  </div>",
		"</template>",
		"<script setup lang=\"ts\">",
		"  const x = 1;",
		"</script>",
		"<style scoped>",
		"  .a { color: red; }",
		"  body { margin: 0; }",
		"</style>",
	}
	want := []textContext{
		textContextMarkup, textContextMarkup, textContextMarkup, textContextMarkup, textContextMarkup,
		textContextMarkup, textContextMarkup, textContextScript, textContextMarkup,
		textContextMarkup, textContextStyle, textContextStyle, textContextMarkup,
	}
	assertTextContexts(t, "vue", lines, want)
}

func TestClassifyTextContextsSvelte(t *testing.T) {
	lines := []string{
		"<script>",
		"  let x = 1;",
		"</script>",
		"<div>",
		"  {items.map((item) => (",
		"    item.name",
		"  ))}",
		"</div>",
		"<style>",
		"  .a { color: red; }",
		"</style>",
		"plain text",
	}
	want := []textContext{
		textContextMarkup, textContextScript, textContextMarkup, textContextMarkup,
		textContextMarkup, textContextExpression, textContextExpression, textContextMarkup,
		textContextMarkup, textContextStyle, textContextMarkup, textContextMarkup,
	}
	assertTextContexts(t, "svelte", lines, want)
}

func TestClassifyTextContextsTwig(t *testing.T) {
	lines := []string{
		"<div class=\"a\">",
		"  {{ name }}",
		"  {# existing #}",
		"</div>",
		"<script>",
		"  let x = 1;",
		"</script>",
		"<style>",
		"  .a { color: red; }",
		"</style>",
		"{% verbatim %}",
		"  <p>{# literal #}</p>",
		"{% endverbatim %}",
	}
	want := []textContext{
		textContextMarkup, textContextMarkup, textContextMarkup, textContextMarkup,
		textContextMarkup, textContextScript, textContextMarkup,
		textContextMarkup, textContextStyle, textContextMarkup,
		textContextMarkup, textContextVerbatim, textContextMarkup,
	}
	assertTextContexts(t, "twig", lines, want)
}

func TestClassifyTextContextsJSX(t *testing.T) {
	lines := []string{
		"export function App() {",
		"  return (",
		"    <div className=\"wrap\">",
		"      <h1>Hello</h1>",
		"      {items.map((item) => (",
		"        // a js comment",
		"        <li key={item.id}>{item}</li>",
		"      ))}",
		"      {cond && <span>yes</span>}",
		"      {/* existing comment */}",
		"    </div>",
		"  );",
		"}",
	}
	want := []textContext{
		textContextCode, textContextCode, textContextJSXRoot, textContextJSXMarkup,
		textContextJSXMarkup, textContextCode, textContextJSXMarkup, textContextCode,
		textContextJSXMarkup, textContextJSXMarkup, textContextJSXMarkup,
		textContextCode, textContextCode,
	}
	assertTextContexts(t, "tsx", lines, want)
}

func TestClassifyTextContextsJSXMultilineTag(t *testing.T) {
	lines := []string{
		"const view = (",
		"  <Button",
		"    type=\"button\"",
		"    onClick={() => go()}",
		"  >",
		"    label",
		"  </Button>",
		");",
	}
	want := []textContext{
		textContextCode, textContextJSXRoot, textContextJSXMarkup, textContextJSXMarkup,
		textContextJSXMarkup, textContextJSXMarkup, textContextJSXMarkup, textContextCode,
	}
	assertTextContexts(t, "tsx", lines, want)
}

// An HTML comment spanning lines is markup all the way to -->, so a tag inside
// it opens no block, while a tag after --> on the closing line still counts.
func TestClassifyTextContextsMultilineHTMLComment(t *testing.T) {
	assertTextContexts(t, "vue",
		[]string{
			"<template>",
			"  <!--",
			"    <style>",
			"    .a { color: red; }",
			"  --><script>",
			"    const x = 1;",
			"  </script>",
			"</template>",
		},
		[]textContext{
			textContextMarkup, textContextMarkup, textContextMarkup, textContextMarkup,
			textContextMarkup, textContextScript, textContextMarkup, textContextMarkup,
		})
}

// The closing tag is matched in place, so an uppercase name and non-ASCII text
// before it still report the offset of the '>' that ends the tag.
func TestCloseBlockOnSameLine(t *testing.T) {
	for _, tc := range []struct {
		line  string
		from  int
		name  string
		want  int
		found bool
	}{
		{"</script>", 0, "script", 9, true},
		{"</SCRIPT>", 0, "script", 9, true},
		{"İ --></SCRIPT>", 0, "script", 15, true},
		{"<div>x</div>", 5, "div", 12, true},
		{"</script", 0, "script", 0, false},
		{"<div>x</div>", 0, "script", 0, false},
	} {
		got, found := closeBlockOnSameLine(tc.line, tc.from, tc.name)
		if got != tc.want || found != tc.found {
			t.Errorf("closeBlockOnSameLine(%q, %d, %q) = %d, %v, want %d, %v", tc.line, tc.from, tc.name, got, found, tc.want, tc.found)
		}
	}
}

// Only a complete {% endverbatim %} tag ends a verbatim block; prose holding
// the word stays verbatim, so the lines after it keep their context.
func TestClassifyTextContextsTwigVerbatimLiteralWord(t *testing.T) {
	assertTextContexts(t, "twig",
		[]string{
			"{% verbatim %}",
			"  endverbatim",
			"  <p>say endverbatim here</p>",
			"  {% if endverbatim %}",
			"{% endverbatim %}",
			"<div>x</div>",
		},
		[]textContext{
			textContextMarkup, textContextVerbatim, textContextVerbatim,
			textContextVerbatim, textContextMarkup, textContextMarkup,
		})
}

// A line that begins with the closing tag is markup, but markup after the tag
// still opens its block for the lines below.
func TestClassifyTextContextsTwigVerbatimLeadingEndTag(t *testing.T) {
	assertTextContexts(t, "twig",
		[]string{
			"{% verbatim %}",
			"  literal",
			"  {% endverbatim %}<script>",
			"    let x = 1;",
			"  </script>",
			"{% endverbatim %}<div>",
			"  <p>x</p>",
		},
		[]textContext{
			textContextMarkup, textContextVerbatim, textContextMarkup,
			textContextScript, textContextMarkup,
			textContextMarkup, textContextMarkup,
		})
}

func TestClassifyTextContextsTwigVerbatimSameLineEnd(t *testing.T) {
	assertTextContexts(t, "twig",
		[]string{
			"{% verbatim %}endverbatim {% notatag %} more",
			"  literal",
			"{% verbatim %}done {% endverbatim %}<script>",
			"  let x = 1;",
			"</script>",
		},
		[]textContext{
			textContextMarkup, textContextVerbatim, textContextVerbatim,
			textContextScript, textContextMarkup,
		})
}

// A TSX generic arrow stays code instead of opening a JSX frame, while real
// elements at the same position are still recognized.
func TestClassifyTextContextsJSXGenericArrow(t *testing.T) {
	assertTextContexts(t, "tsx",
		[]string{
			"<T,>(value: T): T => value;",
			"<T extends unknown>(value: T) => value;",
			"const el = cond ? <T,>(v: T) => v : null;",
			"<div>hello</div>",
			"<span />",
		},
		[]textContext{
			textContextCode, textContextCode, textContextCode,
			textContextJSXRoot, textContextJSXRoot,
		})
}

func TestClassifyTextContextsUppercaseClosingTag(t *testing.T) {
	assertTextContexts(t, "vue",
		[]string{"<SCRIPT>", "  let x = 1;", "</SCRIPT>", "<div>x</div>"},
		[]textContext{textContextMarkup, textContextScript, textContextMarkup, textContextMarkup})
}

// A construct the text scan cannot follow leaves the rest of the lines
// unclassified rather than guessing a comment form.
func TestClassifyTextContextsUnclassifiable(t *testing.T) {
	assertTextContexts(t, "tsx",
		[]string{"<div>", "  }", "</div>"},
		[]textContext{textContextJSXRoot, textContextUnknown, textContextUnknown})
	assertTextContexts(t, "vue",
		[]string{"</script>", "<div>x</div>"},
		[]textContext{textContextUnknown, textContextUnknown})
	assertTextContexts(t, "svelte",
		[]string{"<div>", "  {`unterminated", "  }", "</div>"},
		[]textContext{textContextMarkup, textContextUnknown, textContextUnknown, textContextUnknown})
}
