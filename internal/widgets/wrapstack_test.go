package widgets

import "testing"

func TestWrapStackResizesAtExactFit(t *testing.T) {
	a := NewLabelWidget(LabelConfig{Text: "CF"})
	a.FixedWidth = 2
	b := NewLabelWidget(LabelConfig{Text: "ZF"})
	b.FixedWidth = 2
	stack := &WrapStackWidget{Children: []Widget{a, b}, Gap: 2}
	for _, w := range []int{6, 5, 6, 1} {
		row := 0
		if w < 6 {
			row = 1
		}
		surface := renderWidget(stack, 0, 0, w, 3)
		if h := stack.HeightForWidth(w); h != row+1 {
			t.Fatalf("width %d: height %d", w, h)
		}
		r := b.GetRect()
		if r.Y != row || r.X+r.W > w || surface.cells[r.Y][r.X].Ch != 'Z' {
			t.Fatalf("width %d: second item %+v", w, r)
		}
	}
}

func TestWrapStackRightAlignsEachRow(t *testing.T) {
	a := NewButtonWidget(ButtonConfig{Label: "First"})
	b := NewButtonWidget(ButtonConfig{Label: "Second"})
	stack := &WrapStackWidget{Children: []Widget{a, b}, Gap: 1, Align: "right"}
	for _, width := range []int{30, 10} {
		renderWidget(stack, 3, 2, width, 3)
		ar, br := a.GetRect(), b.GetRect()
		if br.X+br.W != 3+width {
			t.Fatalf("last button not right aligned: %+v", br)
		}
		if width == 10 && (ar.X+ar.W != 3+width || ar.Y == br.Y) {
			t.Fatalf("wrapped rows not right aligned: %+v %+v", ar, br)
		}
		if width == 30 && ar.X+ar.W+stack.Gap != br.X {
			t.Fatal("button spacing changed")
		}
	}
}
