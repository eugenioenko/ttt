package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/ui"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

type debugExpressionTree struct {
	*widgets.TreeWidget
	inspection *debugInspection
}

func (a *App) newDebugExpressionTree() *debugExpressionTree {
	t := &debugExpressionTree{TreeWidget: widgets.NewTreeWidget(widgets.TreeConfig{Indent: 2, Inset: 1})}
	t.reset()
	t.Config.OnExpand = func(n *widgets.TreeNode) {
		r := a.debugExpressionPeer()
		ins := t.inspection
		if r != nil && ins.values[n].VariablesReference != 0 && !ins.loading[n] && len(n.Children) == 0 {
			a.loadDebugVariables(r, ins, n, false, func() {
				if ins == t.inspection {
					t.SetItems(t.Config.Items)
				}
			})
		}
	}
	t.Config.OnCommand = func(cmd string, n *widgets.TreeNode) {
		if cmd == "activate" {
			a.loadMoreDebugVariables(t.inspection, n, func() { t.SetItems(t.Config.Items) })
		}
	}
	return t
}

func (t *debugExpressionTree) reset() {
	t.inspection = &debugInspection{pages: make(map[*widgets.TreeNode]debugVariablePage), values: make(map[*widgets.TreeNode]debugVariable), loading: make(map[*widgets.TreeNode]bool)}
	t.SetItems(nil)
}

func (a *App) debugExpressionPeer() *debugRun {
	r := a.activeDebugPeer()
	p := &a.debugger.panel
	if r == nil || r.thread == nil || r.session == nil || r.busy || r.stepping || p.stale || len(p.frames) == 0 {
		return nil
	}
	return r
}

func (a *App) requestExpression(t *debugExpressionTree, n *widgets.TreeNode, expr string) {
	r := a.debugExpressionPeer()
	if r == nil {
		return
	}
	ins := t.inspection
	type result struct {
		debugChildCounts
		Result             string
		VariablesReference int
	}
	args := map[string]any{"expression": expr, "context": "watch", "frameId": a.debugger.panel.frameID}
	debugQueryResult(a, r, "evaluate", args, func(reply result, err error) {
		if ins != t.inspection || !slices.Contains(t.Config.Items, n) {
			return
		}
		n.Muted = err != nil
		if err != nil {
			n.Label = expr + " — " + err.Error()
			n.MutedLabelRange = [2]int{}
		} else {
			n.Label = expr + " = " + reply.Result
			n.MutedLabelRange = [2]int{len(expr) + 1, len(expr) + 2}
		}
		n.Expandable = err == nil && reply.VariablesReference != 0
		if n.Expandable {
			ins.values[n] = debugVariable{VariablesReference: reply.VariablesReference, debugChildCounts: reply.debugChildCounts}
		}
		if n.Expanded && n.Expandable {
			t.Config.OnExpand(n)
		} else {
			n.Expanded = false
		}
		t.SetItems(t.Config.Items)
	})
}

func (a *App) evaluateDebugExpression() { a.showDebugEvaluation(a.EditorGroup.SelectedText()) }

func (a *App) showDebugEvaluation(initial string) {
	if a.Root.HasModalOverlay() {
		return
	}
	if a.debugExpressionPeer() == nil {
		a.StatusNotify(i18n.Text("debug.pauseToEvaluate"))
		return
	}
	t := a.newDebugExpressionTree()
	a.debugger.panel.evaluation = t
	input := widgets.NewInputWidget(widgets.InputConfig{Placeholder: i18n.Text("debug.expression")})
	input.SetText(initial)
	input.Config.OnChange = func(string) { t.reset() }
	evaluate := func(expr string) {
		expr = strings.TrimSpace(expr)
		t.reset()
		if expr == "" {
			return
		}
		if a.debugExpressionPeer() == nil {
			a.StatusNotify(i18n.Text("debug.pauseToEvaluate"))
			return
		}
		n := &widgets.TreeNode{ID: strconv.Quote(expr), Label: expr}
		t.SetItems([]*widgets.TreeNode{n})
		a.requestExpression(t, n, expr)
	}
	input.Config.OnSubmit = evaluate
	results := widgets.NewHStackWidget(t.TreeWidget)
	results.FixedHeight = 6
	dialog := widgets.NewDialogWidget(60)
	dialog.Title = i18n.Text("debug.evaluateExpression")
	dialog.Borders = *a.Borders
	dialog.SetContent(widgets.NewVStackWidget(input, results))
	closeDialog := func() {
		t.reset()
		a.debugger.panel.evaluation = nil
		a.DismissDialog()
	}
	dialog.OnDismiss = closeDialog
	dialog.Buttons = []widgets.DialogButton{
		{Label: i18n.Text("general.closeButton"), Handler: closeDialog},
		{Label: i18n.Text("debug.addToWatch"), Handler: func() {
			if expr := strings.TrimSpace(input.Text()); expr != "" {
				closeDialog()
				a.changeDebugWatch("", expr)
			}
		}},
		{Label: i18n.Text("debug.evaluate"), Handler: func() { evaluate(input.Text()) }},
	}
	dialog.Build()
	a.ShowDialog(ui.NewWidgetAdapter(dialog))
}
