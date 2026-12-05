package markdown

import (
	"reflect"
	"strings"
	"testing"
)

func TestHeadings(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []Heading
	}{
		{
			name: "atx levels and line numbers",
			src:  "# One\n\ntext\n## Two\n###### Six\n####### Seven",
			want: []Heading{{1, "One", 0}, {2, "Two", 3}, {6, "Six", 4}},
		},
		{
			name: "closing hashes are stripped",
			src:  "## Title ##\n### Other ###   ",
			want: []Heading{{2, "Title", 0}, {3, "Other", 1}},
		},
		{
			name: "setext headings",
			src:  "Intro\n=====\n\nPart\n---\n",
			want: []Heading{{1, "Intro", 0}, {2, "Part", 3}},
		},
		{
			name: "multi-line setext heading",
			src:  "First line\nsecond line\n===",
			want: []Heading{{1, "First line second line", 0}},
		},
		{
			name: "longer fence holds a shorter one",
			src:  "````\n```\n# hidden\n```\n````\n# Shown",
			want: []Heading{{1, "Shown", 5}},
		},
		{
			name: "tilde fence does not close backtick fence",
			src:  "```\n~~~\n# hidden\n```\n# Shown",
			want: []Heading{{1, "Shown", 4}},
		},
		{
			name: "indented code is not a heading",
			src:  "para\n\n    # code\n\n# Real",
			want: []Heading{{1, "Real", 4}},
		},
		{
			name: "not headings",
			src:  "#nospace\n#\n\\# escaped",
			want: nil,
		},
		{
			name: "headings inside quotes and lists are skipped",
			src:  "> # Quoted\n\n- # Listed\n\n# Top",
			want: []Heading{{1, "Top", 4}},
		},
		{
			name: "front matter is not a setext heading",
			src:  "---\ntitle: Doc\n---\n\n# Body",
			want: []Heading{{1, "Body", 4}},
		},
		{
			name: "unclosed front matter falls back to normal parsing",
			src:  "---\n# After rule",
			want: []Heading{{1, "After rule", 1}},
		},
		{
			name: "inline markup is kept as written",
			src:  "# Use `go test` **now**",
			want: []Heading{{1, "Use `go test` **now**", 0}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Headings(strings.Split(tt.src, "\n"))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Headings() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
