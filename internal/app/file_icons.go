package app

import (
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/fileicons"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

func setFileIcon(node *widgets.TreeNode) {
	glyph, style := ui.FileIconForPath(config.IconsNerdFont, node.Label)
	node.Icon = glyph
	node.IconStyle = mutedIconStyle(node, style)
}

func setDirIcon(node *widgets.TreeNode) {
	glyph, style := ui.DirIconForPath(config.IconsNerdFont, node.ID, false)
	node.Icon = glyph
	node.IconExpanded, _ = ui.DirIconForPath(config.IconsNerdFont, node.ID, true)
	node.IconStyle = mutedIconStyle(node, style)
}

// setLabelIcon leaves Icon free for rows that already use it, such as the Git
// status letter.
func setLabelIcon(node *widgets.TreeNode, name string) {
	glyph, style := ui.FileIconForPath(config.IconsNerdFont, name)
	node.LabelIcon = glyph
	node.LabelIconStyle = mutedIconStyle(node, style)
}

func fileIconStyle(color fileicons.Color) term.Style {
	return ui.FileIconStyle(color)
}

func mutedIconStyle(node *widgets.TreeNode, style term.Style) term.Style {
	if node.Muted {
		return term.StyleMuted
	}
	return style
}
