package widgets

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/gdamore/tcell/v3"
)

func renderLink(t *testing.T) (*LinkWidget, *testSurface, *string) {
	t.Helper()
	var opened string
	l := NewLinkWidget("zls:", "https://zigtools.org/zls/install/", func(url string) { opened = url })
	l.SetRect(Rect{X: 0, Y: 0, W: 60, H: 1})
	s := newTestSurface(60, 1)
	l.Render(s)
	return l, s, &opened
}

func TestLinkWidgetMarksTheURLAsAHyperlink(t *testing.T) {
	_, s, _ := renderLink(t)
	label, url := s.cells[0][0], s.cells[0][5]
	if label.Link != (term.Hyperlink{}) {
		t.Error("the label should not be part of the link")
	}
	if url.Ch != 'h' || url.Link.URL() != "https://zigtools.org/zls/install/" || !url.Underline {
		t.Errorf("URL cell = %+v, want an underlined hyperlink", url)
	}
}

func TestLinkWidgetOpensOnClickNotDrag(t *testing.T) {
	l, _, opened := renderLink(t)
	press := func(x int, btn tcell.ButtonMask) { l.HandleEvent(tcell.NewEventMouse(x, 0, btn, tcell.ModNone)) }

	press(1, tcell.Button1)
	press(1, tcell.ButtonNone)
	if *opened != "" {
		t.Fatal("clicking the label opened the link")
	}
	press(8, tcell.Button1)
	press(20, tcell.ButtonNone)
	if *opened != "" {
		t.Fatal("a drag across the URL opened it")
	}
	press(8, tcell.Button1)
	press(8, tcell.ButtonNone)
	if *opened != "https://zigtools.org/zls/install/" {
		t.Fatalf("clicking the URL opened %q", *opened)
	}
}

func TestLinkWidgetShowsTheHandOverTheURL(t *testing.T) {
	l, _, _ := renderLink(t)
	if got := l.PointerShapeAt(1, 0); got != "" {
		t.Errorf("pointer over the label = %q, want none", got)
	}
	if got := l.PointerShapeAt(8, 0); got != term.PointerHand {
		t.Errorf("pointer over the URL = %q, want the hand", got)
	}
}
