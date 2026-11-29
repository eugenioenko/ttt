package ui

type ToolbarCorner int

const (
	ToolbarTopRight ToolbarCorner = iota
	ToolbarTopLeft
	ToolbarBottomRight
	ToolbarBottomLeft
)

func toolbarRect(bounds Rect, width int, corner ToolbarCorner) Rect {
	if bounds.W < width+2 || bounds.H < 3 {
		return Rect{}
	}
	xPos, yPos := bounds.X+bounds.W-width-1, bounds.Y
	if corner == ToolbarTopLeft || corner == ToolbarBottomLeft {
		xPos = bounds.X + 1
	}
	if corner == ToolbarBottomLeft || corner == ToolbarBottomRight {
		yPos = bounds.Y + max(0, bounds.H-4)
	}
	return Rect{X: xPos, Y: yPos, W: width, H: 3}
}
