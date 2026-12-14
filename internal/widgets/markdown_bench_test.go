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
	for _, size := range []struct {
		name string
		w, h int
	}{{"wide", 120, 40}, {"narrow", 60, 40}} {
		b.Run(size.name, func(b *testing.B) {
			md := NewMarkdownWidget()
			md.Box.PaddingLeft = 2
			md.SetContent(string(data))
			sv := NewScrollViewWidget(md)
			md.SetScrollParent(sv)
			sv.SetRect(Rect{W: size.w, H: size.h})
			surface := newVirtualSurface(size.w, size.h)
			sv.Render(surface)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sv.scrollY = (i * 3) % 4000
				sv.Render(surface)
			}
		})
	}
}
