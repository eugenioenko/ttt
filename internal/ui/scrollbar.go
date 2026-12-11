package ui

import "github.com/eugenioenko/ttt/internal/widgets"

// The scrollbar lives in widgets so the editor and the plugin-facing widgets
// share one track, mark and pointer implementation.
type Scrollbar = widgets.Scrollbar

type HScrollbar = widgets.HScrollbar

type ScrollMark = widgets.ScrollMark
