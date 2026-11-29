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
		textContextCode, textContextCode, textContextJSXMarkup, textContextJSXMarkup,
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
		textContextCode, textContextJSXMarkup, textContextJSXMarkup, textContextJSXMarkup,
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

// A construct the text scan cannot follow leaves the rest of the lines
// unclassified rather than guessing a comment form.
func TestClassifyTextContextsUnclassifiable(t *testing.T) {
	assertTextContexts(t, "tsx",
		[]string{"<div>", "  }", "</div>"},
		[]textContext{textContextJSXMarkup, textContextUnknown, textContextUnknown})
	assertTextContexts(t, "vue",
		[]string{"</script>", "<div>x</div>"},
		[]textContext{textContextUnknown, textContextUnknown})
	assertTextContexts(t, "svelte",
		[]string{"<div>", "  {`unterminated", "  }", "</div>"},
		[]textContext{textContextMarkup, textContextUnknown, textContextUnknown, textContextUnknown})
}
