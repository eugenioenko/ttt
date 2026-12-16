package app

import (
	"cmp"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

func mergeSymbols(replies [][]lsp.DocumentSymbol) []lsp.DocumentSymbol {
	type key struct {
		name  string
		kind  lsp.SymbolKind
		start lsp.Position
	}
	type node struct {
		symbol   lsp.DocumentSymbol
		parent   *node
		children []*node
	}
	seen := make(map[key]*node)
	var order []*node
	var add func(*node, []lsp.DocumentSymbol)
	add = func(parent *node, symbols []lsp.DocumentSymbol) {
		for _, s := range symbols {
			k := key{s.Name, s.Kind, s.SelectionRange.Start}
			n := seen[k]
			if n == nil {
				n = &node{symbol: s, parent: parent}
				seen[k] = n
				order = append(order, n)
			} else if n.parent == nil && parent != nil {
				// Enrich a flat reply with hierarchy unless the servers disagree on ancestry.
				ancestor := parent
				for ancestor != nil && ancestor != n {
					ancestor = ancestor.parent
				}
				if ancestor == nil {
					n.parent = parent
				}
			}
			add(n, s.Children)
		}
	}
	for _, symbols := range replies {
		add(nil, symbols)
	}
	var root node
	for _, n := range order {
		parent := n.parent
		if parent == nil {
			parent = &root
		}
		parent.children = append(parent.children, n)
	}
	var build func([]*node) []lsp.DocumentSymbol
	build = func(nodes []*node) []lsp.DocumentSymbol {
		slices.SortStableFunc(nodes, func(a, b *node) int {
			x, y := a.symbol.SelectionRange.Start, b.symbol.SelectionRange.Start
			return cmp.Or(cmp.Compare(x.Line, y.Line), cmp.Compare(x.Character, y.Character))
		})
		var out []lsp.DocumentSymbol
		for _, n := range nodes {
			s := n.symbol
			s.Children = build(n.children)
			out = append(out, s)
		}
		return out
	}
	return build(root.children)
}
