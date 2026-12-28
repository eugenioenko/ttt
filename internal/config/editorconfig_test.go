package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditorConfigBasic(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte(`
root = true

[*]
indent_style = space
indent_size = 2

[*.go]
indent_size = 4
tab_width = 4

[Makefile]
indent_style = tab
`), 0644))

	props := LoadEditorConfig(filepath.Join(dir, "main.go"))
	if props.IndentStyle != "space" {
		t.Errorf("expected indent_style 'space', got %q", props.IndentStyle)
	}
	if props.IndentSize != 4 {
		t.Errorf("expected indent_size 4, got %d", props.IndentSize)
	}
	props = LoadEditorConfig(filepath.Join(dir, "Makefile"))
	if props.IndentStyle != "tab" {
		t.Errorf("expected indent_style 'tab', got %q", props.IndentStyle)
	}

	props = LoadEditorConfig(filepath.Join(dir, "readme.md"))
	if props.IndentSize != 2 {
		t.Errorf("expected indent_size 2 from [*], got %d", props.IndentSize)
	}
}

func TestEditorConfigBraceExpansion(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte(`
root = true

[*.{json,yaml,yml}]
indent_size = 2
`), 0644))

	props := LoadEditorConfig(filepath.Join(dir, "config.json"))
	if props.IndentSize != 2 {
		t.Errorf("expected indent_size 2, got %d", props.IndentSize)
	}

	props = LoadEditorConfig(filepath.Join(dir, "config.yaml"))
	if props.IndentSize != 2 {
		t.Errorf("expected indent_size 2, got %d", props.IndentSize)
	}

	props = LoadEditorConfig(filepath.Join(dir, "main.go"))
	if props.IndentSize != 0 {
		t.Errorf("expected indent_size 0 (unset), got %d", props.IndentSize)
	}
}

func TestEditorConfigPathGlobs(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte(`
root = true

[lib/**.js]
indent_size = 2

[*.[ch]]
indent_size = 3

[file{1..3}.txt]
indent_size = 5
`), 0644))

	tests := []struct {
		path string
		want int
	}{
		{"lib/a.js", 2},
		{"lib/sub/a.js", 2},
		{"a.js", 0},
		{"src/a.c", 3},
		{"a.h", 3},
		{"a.cpp", 0},
		{"file2.txt", 5},
		{"file4.txt", 0},
	}
	for _, tt := range tests {
		if got := LoadEditorConfig(filepath.Join(dir, tt.path)).IndentSize; got != tt.want {
			t.Errorf("%s: expected indent_size %d, got %d", tt.path, tt.want, got)
		}
	}
}

func TestEditorConfigNoFile(t *testing.T) {
	dir := t.TempDir()
	props := LoadEditorConfig(filepath.Join(dir, "test.go"))
	if props.IndentSize != 0 {
		t.Errorf("expected unset indent_size, got %d", props.IndentSize)
	}
}

func TestGlobMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"*", "anything", true},
		{"*.go", "main.go", true},
		{"*.go", "main.rs", false},
		{"Makefile", "Makefile", true},
		{"Makefile", "makefile", false},
		{"*.{js,ts}", "app.js", true},
		{"*.{js,ts}", "app.ts", true},
		{"*.{js,ts}", "app.go", false},
	}
	for _, tt := range tests {
		got := matchGlob(tt.pattern, tt.name)
		if got != tt.want {
			t.Errorf("matchGlob(%q, %q) = %v, want %v", tt.pattern, tt.name, got, tt.want)
		}
	}
}

func TestLoadEditorConfigMJS(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte("root = true\n\n[*]\nindent_style = tab\nindent_size = 4\n"), 0644))
	f := filepath.Join(dir, "astro.config.mjs")
	requireNoError(t, os.WriteFile(f, []byte(""), 0644))
	props := LoadEditorConfig(f)
	if props.IndentStyle != "tab" {
		t.Errorf("expected indent_style=tab, got %q", props.IndentStyle)
	}
	if props.IndentSize != 4 {
		t.Errorf("expected indent_size=4, got %d", props.IndentSize)
	}
}

func TestEditorConfigUnset(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte(`
root = true

[*]
indent_style = space
indent_size = 2
trim_trailing_whitespace = true
insert_final_newline = true

[*.md]
indent_style = unset
indent_size = unset
trim_trailing_whitespace = unset
insert_final_newline = unset
`), 0644))

	props := LoadEditorConfig(filepath.Join(dir, "README.md"))
	if props.IndentStyle != "" {
		t.Errorf("expected unset indent_style \"\", got %q", props.IndentStyle)
	}
	if props.IndentSize != 0 {
		t.Errorf("expected unset indent_size 0, got %d", props.IndentSize)
	}
	if props.TrimTrailingWSSet || props.TrimTrailingWS {
		t.Errorf("expected unset trim_trailing_whitespace, got set=%v val=%v", props.TrimTrailingWSSet, props.TrimTrailingWS)
	}
	if props.InsertFinalNLSet || props.InsertFinalNewline {
		t.Errorf("expected unset insert_final_newline, got set=%v val=%v", props.InsertFinalNLSet, props.InsertFinalNewline)
	}
}

func TestEditorConfigTabWidth(t *testing.T) {
	dir := t.TempDir()
	ec := filepath.Join(dir, ".editorconfig")
	requireNoError(t, os.WriteFile(ec, []byte(`
root = true

[*.c]
indent_style = tab
tab_width = 8

[*.{go,py}]
indent_size = 2

[*.go]
indent_size = tab
tab_width = 4

[*.py]
indent_size = tab

[*.txt]
indent_style = space
tab_width = 8
`), 0644))

	tests := []struct {
		path string
		want int
	}{
		{"main.c", 8},
		{"main.go", 4},
		{"main.py", 0},
		{"notes.txt", 0},
	}
	for _, tt := range tests {
		if got := LoadEditorConfig(filepath.Join(dir, tt.path)).IndentSize; got != tt.want {
			t.Errorf("%s: expected indent_size %d, got %d", tt.path, tt.want, got)
		}
	}
}

func TestEditorConfigByteOrderMark(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "project")
	requireNoError(t, os.Mkdir(inner, 0755))
	requireNoError(t, os.WriteFile(filepath.Join(outer, ".editorconfig"), []byte("\ufeff[*]\nindent_size = 8\n"), 0644))
	if got := LoadEditorConfig(filepath.Join(outer, "main.go")).IndentSize; got != 8 {
		t.Errorf("section on the first line: expected indent_size 8, got %d", got)
	}

	requireNoError(t, os.WriteFile(filepath.Join(outer, ".editorconfig"), []byte("[*]\nindent_size = 8\n"), 0644))
	requireNoError(t, os.WriteFile(filepath.Join(inner, ".editorconfig"), []byte("\ufeffroot = true\n\n[*.go]\nindent_style = tab\n"), 0644))
	if got := LoadEditorConfig(filepath.Join(inner, "main.go")).IndentSize; got != 0 {
		t.Errorf("root on the first line: expected the outer indent_size to be ignored, got %d", got)
	}
}
