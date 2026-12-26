package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

func TestReferencesWidgetEmptyStateDrawTextWidth(t *testing.T) {
	t.Cleanup(func() { i18n.SetCatalog(nil) })

	wideCatalog := `{"references.noReferences":"界a"}`
	for _, tc := range []struct {
		name    string
		catalog string
		width   int
		want    string
	}{
		{"wide glyph advances two columns", wideCatalog, 4, ".界 a."},
		{"wide glyph clips at the right edge", wideCatalog, 2, ". ..."},
		{"ASCII keeps inset and layout", `{"references.noReferences":"abc"}`, 4, ".abc."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog, err := i18n.ParseCatalog([]byte(tc.catalog), nil)
			if err != nil {
				t.Fatal(err)
			}
			i18n.SetCatalog(catalog)

			grid := makeGrid(5, 1)
			NewReferencesWidget().Render(NewRenderSurface(grid, Rect{W: tc.width, H: 1}))

			for x, ch := range []rune(tc.want) {
				if cell := grid[0][x]; cell.Ch != ch {
					t.Errorf("column %d = %q, want %q", x, cell.Ch, ch)
				} else if ch != '.' && cell.Style != term.StyleMuted {
					t.Errorf("column %d style = %v, want term.StyleMuted", x, cell.Style)
				}
			}
		})
	}
}
