package markdown

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	gmtext "github.com/yuin/goldmark/text"
)

type Heading struct {
	Level int
	Title string
	Line  int
}

// headingParser skips inline parsing; outline titles use the raw heading text.
var headingParser = parser.NewParser(
	parser.WithBlockParsers(parser.DefaultBlockParsers()...),
	parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
)

func Headings(lines []string) []Heading {
	body := lines
	if end := frontMatterEnd(lines); end > 0 {
		body = make([]string, len(lines))
		copy(body[end:], lines[end:])
	}
	src := []byte(strings.Join(body, "\n"))
	starts := lineStarts(src)
	doc := headingParser.Parse(gmtext.NewReader(src))
	var out []Heading
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok || h.Lines().Len() == 0 {
			continue
		}
		segs := h.Lines()
		parts := make([]string, 0, segs.Len())
		for i := range segs.Len() {
			seg := segs.At(i)
			parts = append(parts, strings.TrimSpace(string(seg.Value(src))))
		}
		title := strings.TrimSpace(strings.Join(parts, " "))
		if title == "" {
			continue
		}
		line := sort.SearchInts(starts, segs.At(0).Start+1) - 1
		out = append(out, Heading{Level: h.Level, Title: title, Line: line})
	}
	return out
}

// frontMatterEnd returns the number of leading lines that form a YAML front
// matter block, or 0 if there is none. Without this, the closing "---" turns
// the last front matter line into a setext heading.
func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		switch strings.TrimRight(lines[i], " \t") {
		case "---", "...":
			return i + 1
		}
	}
	return 0
}

func lineStarts(src []byte) []int {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}
