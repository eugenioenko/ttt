package ui

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/term"
)

func TestEditorDropZoneAt(t *testing.T) {
	group := NewEditorGroupWidget(nil, 4, true, "relative")
	group.SetRect(Rect{X: 10, Y: 5, W: 80, H: 23})
	group.Render(NewRenderSurface(makeGrid(100, 40), group.GetRect()))

	tabs := group.TabBar.GetRect()
	content := group.ContentRect()

	tests := []struct {
		name      string
		x, y      int
		sameGroup bool
		canSplit  bool
		want      EditorDropZone
	}{
		{"outside", 0, 0, false, true, EditorDropNone},
		{"same tabbar", tabs.X + 4, tabs.Y + 1, true, true, EditorDropNone},
		{"other tabbar", tabs.X + 4, tabs.Y + 1, false, true, EditorDropCenter},
		{"same center", content.X + content.W/2, content.Y + content.H/2, true, true, EditorDropNone},
		{"other center", content.X + content.W/2, content.Y + content.H/2, false, true, EditorDropCenter},
		{"left edge", content.X + 2, content.Y + content.H/2, true, true, EditorDropLeft},
		{"right edge", content.X + content.W - 3, content.Y + content.H/2, true, true, EditorDropRight},
		{"top edge", content.X + content.W/2, content.Y + 1, true, true, EditorDropTop},
		{"bottom edge", content.X + content.W/2, content.Y + content.H - 2, true, true, EditorDropBottom},
		{"corner prefers closer axis", content.X + 10, content.Y, true, true, EditorDropTop},
		{"same edge no split", content.X + 2, content.Y + content.H/2, true, false, EditorDropNone},
		{"other edge no split", content.X + 2, content.Y + content.H/2, false, false, EditorDropCenter},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := group.DropZoneAt(tc.x, tc.y, tc.sameGroup, tc.canSplit); got != tc.want {
				t.Fatalf("DropZoneAt(%d,%d, same=%v, split=%v) = %v, want %v", tc.x, tc.y, tc.sameGroup, tc.canSplit, got, tc.want)
			}
		})
	}
}

func TestEditorGroupRenderDropPreview(t *testing.T) {
	borders := term.RoundedBorderSet()
	group := NewEditorGroupWidget(&borders, 4, true, "relative")
	group.ActiveBuffer().Lines = []string{"hello world", "second line"}
	group.SetRect(Rect{X: 0, Y: 0, W: 40, H: 15})

	for _, zone := range []EditorDropZone{EditorDropLeft, EditorDropRight, EditorDropTop, EditorDropBottom, EditorDropCenter} {
		group.SetDropZone(zone)
		cells := makeGrid(40, 15)
		group.Render(NewRenderSurface(cells, group.GetRect()))

		content := group.ContentRect()
		pr := DropPreviewRect(content.W, content.H, zone)
		absX, absY := content.X+pr.X, content.Y+pr.Y

		if got := cells[absY][absX]; got.Ch != borders.TopLeft || got.Style != term.StyleBorderActive || got.BgStyle != term.StyleHighlightStrong {
			t.Fatalf("zone %v top-left corner = %+v", zone, got)
		}
		if got := cells[absY+pr.H-1][absX+pr.W-1]; got.Ch != borders.BottomRight || got.Style != term.StyleBorderActive || got.BgStyle != term.StyleHighlightStrong {
			t.Fatalf("zone %v bottom-right corner = %+v", zone, got)
		}
		if got := cells[absY+pr.H/2][absX+pr.W/2]; got.BgStyle != term.StyleHighlightStrong {
			t.Fatalf("zone %v interior cell not tinted: %+v", zone, got)
		}
		if zone == EditorDropRight && cells[content.Y+1][content.X+1].BgStyle == term.StyleHighlightStrong {
			t.Fatal("right preview tinted cells in the left half")
		}
		topHighlighted := cells[0][0].Ch == borders.Horizontal && cells[0][0].Style == term.StyleBorderActive
		if topHighlighted != (zone == EditorDropCenter) {
			t.Fatalf("zone %v tabbar top border highlight = %v, want %v", zone, topHighlighted, zone == EditorDropCenter)
		}
	}
}

func TestRenderDropPreviewClearsFullwidthAtBorders(t *testing.T) {
	vertical := term.SingleBorderSet().Vertical

	// A 40-cell surface previews EditorDropLeft as a 20-cell rect, so a '界'
	// head at column 18 occupies columns 18-19 and its continuation lands on
	// the preview's right border at column 19. Continuation cells are zero
	// cells, as the editor render leaves them.
	t.Run("glyph spanning right border", func(t *testing.T) {
		group := NewEditorGroupWidget(nil, 4, true, "relative")
		group.SetDropZone(EditorDropLeft)
		cells := makeGrid(40, 15)
		cells[1][18] = term.Cell{Ch: '界', Style: term.StyleDefault}
		cells[1][19] = term.Cell{}
		group.renderDropPreview(NewRenderSurface(cells, Rect{W: 40, H: 15}))

		if got := cells[1][18]; got.Ch != ' ' {
			t.Fatalf("glyph head at column 18 not cleared: %+v", got)
		}
		if got := cells[1][19]; got.Ch != vertical || got.Style != term.StyleBorderActive {
			t.Fatalf("right border at column 19 overwritten by glyph: %+v", got)
		}
	})

	// EditorDropRight previews the right half of a 40-cell surface starting at
	// column 20, so a '界' head at column 19 continues onto the left border.
	t.Run("glyph spanning left border", func(t *testing.T) {
		group := NewEditorGroupWidget(nil, 4, true, "relative")
		group.SetDropZone(EditorDropRight)
		cells := makeGrid(40, 15)
		cells[1][19] = term.Cell{Ch: '界', Style: term.StyleDefault}
		cells[1][20] = term.Cell{}
		group.renderDropPreview(NewRenderSurface(cells, Rect{W: 40, H: 15}))

		if got := cells[1][19]; got.Ch != ' ' {
			t.Fatalf("glyph head at column 19 not cleared: %+v", got)
		}
		if got := cells[1][20]; got.Ch != vertical || got.Style != term.StyleBorderActive {
			t.Fatalf("left border at column 20 overwritten by glyph: %+v", got)
		}
	})

	// A '界' head on the border column leaves an orphaned continuation inside
	// the preview once the border replaces the head.
	t.Run("glyph head on border", func(t *testing.T) {
		group := NewEditorGroupWidget(nil, 4, true, "relative")
		group.SetDropZone(EditorDropLeft)
		cells := makeGrid(40, 15)
		cells[1][19] = term.Cell{Ch: '界', Style: term.StyleDefault}
		cells[1][20] = term.Cell{}
		group.renderDropPreview(NewRenderSurface(cells, Rect{W: 40, H: 15}))

		if got := cells[1][19]; got.Ch != vertical {
			t.Fatalf("right border at column 19 overwritten by glyph: %+v", got)
		}
		if got := cells[1][20]; got.Ch != ' ' {
			t.Fatalf("orphaned continuation at column 20 not cleared: %+v", got)
		}
	})

	// A '界' fully inside the preview stays and only gains the preview tint.
	t.Run("glyph inside preview preserved", func(t *testing.T) {
		group := NewEditorGroupWidget(nil, 4, true, "relative")
		group.SetDropZone(EditorDropLeft)
		cells := makeGrid(40, 15)
		cells[1][5] = term.Cell{Ch: '界', Style: term.StyleDefault}
		cells[1][6] = term.Cell{}
		group.renderDropPreview(NewRenderSurface(cells, Rect{W: 40, H: 15}))

		if got := cells[1][5]; got.Ch != '界' || got.BgStyle != term.StyleHighlightStrong {
			t.Fatalf("interior glyph at column 5 altered: %+v", got)
		}
		if got := cells[1][6]; got.Ch != 0 || got.BgStyle != term.StyleHighlightStrong {
			t.Fatalf("interior continuation at column 6 altered: %+v", got)
		}
	})
}

func TestEditorLayoutSplitGroupAt(t *testing.T) {
	tests := []struct {
		name  string
		zone  EditorDropZone
		check func(orig, added Rect) bool
	}{
		{"left", EditorDropLeft, func(orig, added Rect) bool { return added.X < orig.X && added.Y == orig.Y }},
		{"right", EditorDropRight, func(orig, added Rect) bool { return added.X > orig.X && added.Y == orig.Y }},
		{"top", EditorDropTop, func(orig, added Rect) bool { return added.Y < orig.Y && added.X == orig.X }},
		{"bottom", EditorDropBottom, func(orig, added Rect) bool { return added.Y > orig.Y && added.X == orig.X }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			orig := NewEditorGroupWidget(nil, 4, true, "relative")
			added := NewEditorGroupWidget(nil, 4, true, "relative")
			layout := NewEditorLayoutWidget(orig, nil)
			if !layout.SplitGroupAt(orig, added, tc.zone) {
				t.Fatalf("SplitGroupAt(%v) returned false", tc.zone)
			}
			layout.SetRect(Rect{W: 100, H: 40})
			layout.Render(NewRenderSurface(makeGrid(100, 40), layout.GetRect()))
			if !tc.check(orig.GetRect(), added.GetRect()) {
				t.Fatalf("%s split rects: added=%+v orig=%+v", tc.name, added.GetRect(), orig.GetRect())
			}
		})
	}
}

func TestDropPreviewBordersDoNotOverlapFullwidthGlyphs(t *testing.T) {
	const w, h, row = 40, 6, 2
	tests := []struct {
		name   string
		zone   EditorDropZone
		glyphX int
		border int
	}{
		{"starts on right border", EditorDropLeft, 19, 19},
		{"spans right border", EditorDropLeft, 18, 19},
		{"starts on left border", EditorDropRight, 20, 20},
		{"ends on left border", EditorDropRight, 19, 20},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pr := DropPreviewRect(w, h, tc.zone)
			if tc.border != pr.X && tc.border != pr.X+pr.W-1 {
				t.Fatalf("column %d is not a vertical border of %+v", tc.border, pr)
			}
			cells := makeGrid(w, h)
			cells[row][tc.glyphX] = term.Cell{Ch: '界', Style: term.StyleDefault}
			cells[row][tc.glyphX+1] = term.Cell{BgStyle: term.StyleDefault}

			group := NewEditorGroupWidget(nil, 4, true, "relative")
			group.SetDropZone(tc.zone)
			group.renderDropPreview(NewRenderSurface(cells, Rect{X: 0, Y: 0, W: w, H: h}))

			if got := cells[row][tc.border]; got.Ch != term.SingleBorderSet().Vertical {
				t.Fatalf("border cell = %q, want the vertical border", got.Ch)
			}
			for x := 0; x < w; x++ {
				if cells[row][x].Ch == '界' {
					t.Fatalf("glyph still at column %d beside the border at %d", x, tc.border)
				}
			}
			if tc.zone == EditorDropLeft && tc.glyphX == tc.border && cells[row][tc.border+1].BgStyle != term.StyleDefault {
				t.Fatal("preview tint leaked past the right border")
			}
			other := tc.glyphX
			if other == tc.border {
				other = tc.glyphX + 1
			}
			if got := cells[row][other]; got.Ch != ' ' {
				t.Fatalf("column %d = %q, want a space where the glyph was", other, got.Ch)
			}
		})
	}
}

func TestDropPreviewKeepsFullwidthGlyphsAwayFromBorders(t *testing.T) {
	const w, h, row = 40, 6, 2
	cells := makeGrid(w, h)
	cells[row][5] = term.Cell{Ch: '界', Style: term.StyleDefault}
	cells[row][6] = term.Cell{}

	group := NewEditorGroupWidget(nil, 4, true, "relative")
	group.SetDropZone(EditorDropLeft)
	group.renderDropPreview(NewRenderSurface(cells, Rect{X: 0, Y: 0, W: w, H: h}))

	if got := cells[row][5]; got.Ch != '界' || got.BgStyle != term.StyleHighlightStrong {
		t.Fatalf("glyph inside the preview = %+v, want it kept and tinted", got)
	}
	if got := cells[row][6]; got.Ch != 0 {
		t.Fatalf("continuation cell = %q, want it left empty", got.Ch)
	}
}
