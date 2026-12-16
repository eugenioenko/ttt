package app

import (
	"strconv"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

const debugVariablePageSize = 200

type debugVariablePage struct {
	parent    *widgets.TreeNode
	filter    string
	start     int
	registers bool
}

func (ins *debugInspection) addPage(page debugVariablePage) *widgets.TreeNode {
	n := page.parent
	more := &widgets.TreeNode{ID: n.ID + "/more", Label: i18n.Text("debug.loadMoreVariables")}
	n.Children = append(n.Children, more)
	ins.pages[more] = page
	return more
}

func (a *App) loadDebugVariables(r *debugRun, inspection *debugInspection, n *widgets.TreeNode, registers bool, done func()) {
	v := inspection.values[n]
	page := debugVariablePage{parent: n, registers: registers}
	if v.IndexedVariables > 0 || v.NamedVariables > debugVariablePageSize {
		page.filter = "named"
	}
	a.readVariablePage(r, inspection, page, nil, done)
}

func (a *App) loadMoreDebugVariables(ins *debugInspection, marker *widgets.TreeNode, done func()) {
	page, ok := ins.pages[marker]
	if !ok || ins.loading[page.parent] {
		return
	}
	if r := a.debugExpressionPeer(); r != nil {
		a.readVariablePage(r, ins, page, marker, done)
	}
}

func (a *App) readVariablePage(r *debugRun, ins *debugInspection, page debugVariablePage, marker *widgets.TreeNode, done func()) {
	n := page.parent
	v := ins.values[n]
	args := map[string]any{"variablesReference": v.VariablesReference}
	total := v.NamedVariables
	if page.filter == "indexed" {
		total = v.IndexedVariables
	}
	count := debugVariablePageSize
	if page.filter != "" {
		if total > page.start {
			count = min(count, total-page.start)
		}
		args["filter"], args["start"], args["count"] = page.filter, page.start, count
	}
	ins.loading[n] = true
	debugQuery(a, r, "variables", args, func(result struct{ Variables []debugVariable }, err error) {
		delete(ins.loading, n)
		if err != nil {
			done()
			return
		}
		if marker != nil {
			delete(ins.pages, marker)
			n.Children = n.Children[:len(n.Children)-1]
		}
		for _, v := range result.Variables {
			if page.registers && isAddressRegister(v) {
				v.VariablesReference = 0
			}
			child := &widgets.TreeNode{ID: n.ID + "/" + strconv.Quote(v.Name), Label: v.Name, Expandable: v.VariablesReference != 0}
			if page.registers {
				child.Badge = v.Value
			} else {
				sep := len(v.Name) + 1
				child.MutedLabelRange = [2]int{sep, sep + 1}
				child.Label += " = " + v.Value
			}
			n.Children = append(n.Children, child)
			ins.values[child] = v
			if page.registers && isStatusRegister(v.Name) {
				ins.addSummaryFlags(child, v.Value)
			}
		}
		if page.filter != "" {
			received := len(result.Variables)
			page.start += received
			if received > 0 && (page.start < total || total == 0 && received >= count) {
				ins.addPage(page)
			} else if page.filter == "named" && v.IndexedVariables > 0 {
				page.filter, page.start = "indexed", 0
				a.readVariablePage(r, ins, page, ins.addPage(page), done)
				return
			}
		}
		done()
	})
}
