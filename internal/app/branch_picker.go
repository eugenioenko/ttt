package app

import (
	"github.com/eugenioenko/ttt/internal/git"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/widgets"
)

func branchItems(branches []git.BranchInfo) []widgets.SelectItem {
	items := make([]widgets.SelectItem, len(branches))
	for i, branch := range branches {
		label := branch.Name
		if branch.Current {
			label = i18n.Format("git.currentBranchLabel", i18n.Args{"name": branch.Name})
		}
		items[i] = widgets.SelectItem{ID: branch.Name, Label: label}
	}
	return items
}
