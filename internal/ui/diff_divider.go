package ui

import "github.com/gdamore/tcell/v3"

func layoutDiffDivider(d *mergeDivider, x, w int) int {
	if w < 3 {
		return 0
	}
	if d.fraction <= 0 || d.fraction >= 1 {
		d.fraction = 0.5
	}
	span := w - 1
	minimum := min(10, span/2)
	return d.cut(x, span, minimum, span-minimum)
}

func diffSplitWidth(w int, fraction float64) int {
	d := mergeDivider{fraction: fraction}
	return layoutDiffDivider(&d, 0, w)
}

func (d *DiffEditorWidget) splitWidth(w int) int {
	return diffSplitWidth(w, d.divider.fraction)
}

func (d *DiffEditorWidget) handleDividerMouse(ev *tcell.EventMouse) EventResult {
	x, y := ev.Position()
	held := ev.Buttons()&tcell.Button1 != 0
	if d.divider.dragging {
		if held {
			d.divider.move(x, y)
			return EventCaptured
		}
		d.divider.dragging = false
		d.pressed = false
		return EventConsumed
	}
	if !d.IsUnified() && !d.pressed && d.captured == nil && d.divider.OverDivider(x, y) && held {
		d.divider.dragging = true
		d.pressed = true
		return EventCaptured
	}
	return EventIgnored
}

func (d *DiffEditorWidget) CancelPointerCapture() bool {
	owned := d.OwnsPointerCapture()
	for _, p := range d.viewPanes() {
		p.CancelPointerCapture()
	}
	d.divider.dragging = false
	d.pressed = false
	d.captured = nil
	return owned
}

func (d *CommitDetailWidget) handleDividerMouse(ev *tcell.EventMouse) EventResult {
	x, y := ev.Position()
	held := ev.Buttons()&tcell.Button1 != 0
	if d.divider.dragging {
		if held {
			d.divider.move(x, y)
			for i := range d.Files {
				if v := d.Files[i].view; v != nil {
					v.divider.fraction = d.divider.fraction
				}
			}
			d.visualRowsW = -1
			d.navValid = false
			return EventCaptured
		}
		d.divider.dragging = false
		d.primaryPressed = false
		return EventConsumed
	}
	if d.mode != DiffModeSplit || d.OwnsPointerCapture() || d.primaryPressed || !held || d.Loading || d.Error != "" {
		return EventIgnored
	}
	if file, ok := d.fileAt(x, y); ok && d.Files[file].view.divider.OverDivider(x, y) {
		d.divider.dragging = true
		d.primaryPressed = true
		return EventCaptured
	}
	return EventIgnored
}

func (d *CommitDetailWidget) CancelPointerCapture() bool {
	owned := d.OwnsPointerCapture()
	d.cancelFileDrag()
	d.selecting = false
	d.disclosurePressed = false
	d.scrollbar.dragging = false
	d.hscrollbar.dragging = false
	d.rhscroll.dragging = false
	return owned
}
