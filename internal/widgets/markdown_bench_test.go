package widgets

import (
	"os"
	"testing"
)

func BenchmarkMarkdownPreviewScroll(b *testing.B) {
	data, err := os.ReadFile("../../docs-web/src/content/docs/guides/plugin-authoring.md")
	if err != nil {
		b.Skip(err)
	}
	md := NewMarkdownWidget()
	md.Box.PaddingLeft = 2
	md.SetContent(string(data))
	sv := NewScrollViewWidget(md)
	md.SetScrollParent(sv)
	sv.SetRect(Rect{W: 120, H: 40})
	surface := newVirtualSurface(120, 40)
	sv.Render(surface)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sv.scrollY = (i * 3) % 4000
		sv.Render(surface)
	}
}
