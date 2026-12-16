package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/icons"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type debugWatchSection struct {
	*debugSidebarSection
	tree *debugExpressionTree
}

func (a *App) initDebugWatch(top ui.Widget) *ui.ContentSplitWidget {
	w := &a.debugger.panel.watch
	w.tree = a.newDebugExpressionTree()
	w.tree.Config.OnMenu = a.showWatchMenu
	add := widgets.NewButtonWidget(widgets.ButtonConfig{Icon: icons.Add, Label: i18n.Text("debug.addWatch"), OnClick: a.promptDebugWatch})
	w.debugSidebarSection = a.debugSectionSplit(top, i18n.Text("debug.watch"), w.tree.TreeWidget, add, 0.5, 2)
	return w.split
}

func (a *App) restoreDebugWatches() {
	w := &a.debugger.panel.watch
	if w.tree == nil {
		return
	}
	w.tree.reset()
	w.SetExpanded(len(a.State.WatchExpressions[a.debugger.workspaceKey]) > 0)
	a.syncDebugWatches(nil)
}

func (a *App) refreshDebugWatches() {
	t := a.debugger.panel.watch.tree
	if t == nil {
		return
	}
	old := t.Config.Items
	t.reset()
	a.syncDebugWatches(old)
}

func (a *App) syncDebugWatches(previous []*widgets.TreeNode) {
	t := a.debugger.panel.watch.tree
	exprs := a.State.WatchExpressions[a.debugger.workspaceKey]
	rows := make([]*widgets.TreeNode, 0, len(exprs))
	available := make(map[string]*widgets.TreeNode, len(t.Config.Items))
	for _, row := range t.Config.Items {
		available[row.ID] = row
	}
	expanded := make(map[string]bool, len(previous))
	for _, row := range previous {
		expanded[row.ID] = row.Expanded
	}
	for _, expr := range exprs {
		id := strconv.Quote(expr)
		row := available[id]
		if row == nil {
			row = &widgets.TreeNode{ID: id, Label: expr, Expanded: expanded[id]}
			a.requestExpression(t, row, expr)
		}
		rows = append(rows, row)
	}
	t.SetItems(rows)
}

func (a *App) promptDebugWatch() {
	if a.Root.HasModalOverlay() {
		return
	}
	a.ShowInputDialogEx(i18n.Text("debug.addWatch"), i18n.Text("debug.expression"), "", i18n.Text("general.add"), func(expr string) { a.changeDebugWatch("", expr) })
}

func (a *App) changeDebugWatch(old, expr string) {
	expr = strings.TrimSpace(expr)
	key := a.debugger.workspaceKey
	state, err := config.ReadState()
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	exprs := state.WatchExpressions[key]
	if old != "" {
		idx := slices.Index(exprs, old)
		if idx < 0 {
			return
		}
		if expr == "" || (old != expr && slices.Contains(exprs, expr)) {
			exprs = slices.Delete(exprs, idx, idx+1)
		} else {
			exprs[idx] = expr
		}
	} else if expr != "" && !slices.Contains(exprs, expr) {
		exprs = append(exprs, expr)
	}
	if state.WatchExpressions == nil {
		state.WatchExpressions = make(map[string][]string)
	}
	if len(exprs) == 0 {
		delete(state.WatchExpressions, key)
	} else {
		state.WatchExpressions[key] = exprs
	}
	if err := config.SaveState(state); err != nil {
		a.StatusError(err.Error())
		return
	}
	a.State.WatchExpressions = state.WatchExpressions
	a.syncDebugWatches(nil)
	if len(exprs) == 0 || expr != "" {
		a.debugger.panel.watch.SetExpanded(len(exprs) > 0)
	}
}

func (a *App) showWatchMenu(_ []widgets.MenuEntry, n *widgets.TreeNode, x, y int) {
	if !slices.Contains(a.debugger.panel.watch.tree.Config.Items, n) {
		return
	}
	expr, err := strconv.Unquote(n.ID)
	if err != nil {
		return
	}
	a.showWidgetMenu([]widgets.MenuEntry{
		{Label: i18n.Text("debug.editWatch"), Command: "edit"},
		{Label: i18n.Text("debug.removeWatch"), Command: "remove"},
	}, x, y, func(cmd string) {
		if cmd == "remove" {
			a.changeDebugWatch(expr, "")
			return
		}
		a.ShowInputDialog(i18n.Text("debug.editWatch"), i18n.Text("debug.expression"), expr, func(next string) {
			if strings.TrimSpace(next) != "" {
				a.changeDebugWatch(expr, next)
			}
		})
	})
}
