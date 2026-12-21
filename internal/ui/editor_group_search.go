package ui

import (
	"context"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/widgets"
)

// findSession keeps the editor query after its bar closes and tracks which buffer version the matches describe.
type findRescan struct {
	pane           *EditorPaneWidget
	buf            *buffer.Buffer
	version        uint64
	current, steps int
	matches        []FindMatch
}

type findSession struct {
	rescan          *findRescan
	markdown        *widgets.MarkdownWidget
	markdownVersion uint64
	query           string
	options         SearchOptions
	matchesBuffer   *buffer.Buffer
	matchesVersion  uint64
	matches         []FindMatch
	activeMatch     int // Match index in matchesBuffer; -1 when no match is selected.
}

func (g *EditorGroupWidget) SetSearch(query string, opts SearchOptions, matches []FindMatch) {
	g.clearSearchState()
	g.find = findSession{}
	g.applySearch(query, opts, matches)
}

func (g *EditorGroupWidget) SetFindSearch(query string, matches []FindMatch, opts SearchOptions) {
	if g.find.markdown != nil || g.ActiveMarkdownPreview() != nil {
		g.clearSearchState()
	}
	g.find = findSession{query: query, options: opts, matches: matches, activeMatch: -1}
	if md := g.ActiveMarkdownPreview(); md != nil {
		g.find.markdown, g.find.markdownVersion = md, md.SearchVersion()
		converted := make([]widgets.MarkdownSearchMatch, len(matches))
		for i, match := range matches {
			converted[i] = widgets.MarkdownSearchMatch(match)
		}
		md.SetSearchMatches(converted)
		return
	}
	if !g.IsEditorActive() {
		return
	}
	g.find.matchesBuffer = g.SearchPane().Buf
	g.find.matchesVersion = g.SearchPane().Buf.Version()
	g.applySearch(query, opts, matches)
}

func (g *EditorGroupWidget) applySearch(query string, opts SearchOptions, matches []FindMatch) {
	if !g.IsEditorActive() {
		return
	}
	if g.SearchTargetChanged() {
		g.clearSearchState()
	}
	g.searchedPane = g.SearchPane()
	g.SearchPane().SearchQuery = query
	g.SearchPane().SearchOptions = opts
	g.SearchPane().SearchMatches = matches
	g.SearchPane().SearchActive = 0
	if g.find.query != "" {
		g.SearchPane().searchByLine = nil
	} else {
		g.SearchPane().buildSearchIndex()
	}
}

func (g *EditorGroupWidget) SetSearchActive(idx int) {
	if md := g.ActiveMarkdownPreview(); md != nil {
		if md == g.find.markdown && idx >= 0 && idx < len(g.find.matches) {
			g.find.activeMatch = idx
			md.SetActiveSearchMatch(widgets.MarkdownSearchMatch(g.find.matches[idx]))
		}
		return
	}
	if !g.IsEditorActive() {
		return
	}
	g.SearchPane().SearchActive = idx
	if g.find.query != "" && g.find.matchesBuffer == g.SearchPane().Buf {
		g.find.activeMatch = idx
	}
}

func (g *EditorGroupWidget) ClearSearch() {
	g.clearSearchState()
	g.find = findSession{}
}

// F3 must retry a cancelled scan that stopped before publishing its first hit.
func (g *EditorGroupWidget) CancelFindPreview() {
	g.find.rescan = nil
	if len(g.find.matches) == 0 {
		g.find.matchesBuffer = nil
	}
}

func (g *EditorGroupWidget) ClearFindHighlights() {
	if g.find.markdown != nil {
		g.find.markdown.ClearSearch()
		return
	}
	active := g.SearchPane().SearchActive
	g.clearSearchState()
	g.SearchPane().SearchActive = active
	g.find.activeMatch = active
}

// clearSearchState also runs while an image or binary tab is active: the
// shared editor keeps the last text tab's highlights and shows them again
// when that tab comes back.
func (g *EditorGroupWidget) clearSearchState() {
	if g.find.markdown != nil {
		g.find.markdown.ClearSearch()
	}
	p := g.searchedPane
	if p == nil {
		p = g.SearchPane()
	}
	p.SearchQuery = ""
	p.SearchOptions = SearchOptions{}
	p.SearchMatches = nil
	p.SearchActive = 0
	p.searchByLine = nil
	g.searchedPane = nil
}

func (g *EditorGroupWidget) SearchTargetChanged() bool {
	return g.searchedPane != nil && g.searchedPane != g.SearchPane()
}

func (g *EditorGroupWidget) FindTargetChanged() bool {
	md := g.ActiveMarkdownPreview()
	if md != g.find.markdown {
		return true
	}
	if md != nil {
		return md.SearchVersion() != g.find.markdownVersion
	}
	p := g.SearchPane()
	return g.SearchTargetChanged() || (g.find.query != "" && (p.Buf != g.find.matchesBuffer || p.Buf == nil || p.Buf.Version() != g.find.matchesVersion))
}

func (g *EditorGroupWidget) RefreshSearch() {
	if g.find.query == "" {
		g.SearchPane().RefreshSearch()
	} else if g.searchedPane != nil && g.FindTargetChanged() {
		g.navigateFind(0)
	}
}

func (g *EditorGroupWidget) FindNext() { g.navigateFind(1) }
func (g *EditorGroupWidget) FindPrev() { g.navigateFind(-1) }

func (g *EditorGroupWidget) navigateFind(delta int) {
	if md := g.ActiveMarkdownPreview(); md != nil {
		if g.find.query == "" {
			return
		}
		active := g.find.activeMatch
		if md != g.find.markdown {
			active = -1
		}
		result, _ := ScanFindBatch(context.Background(), md.SearchLines(), 0, 0, g.find.query, g.find.options)
		matches := result.Matches
		g.SetFindSearch(g.find.query, matches, g.find.options)
		if len(matches) > 0 {
			if active < 0 || active >= len(matches) {
				active = 0
				if delta > 0 {
					active = -1
				}
			}
			active = ((active+delta)%len(matches) + len(matches)) % len(matches)
			g.NavigateSearchMatch(matches[active], active)
		}
		return
	}
	if !g.IsEditorActive() {
		return
	}
	p := g.SearchPane()
	if g.find.query == "" {
		g.stepFind(delta)
		return
	}
	if req := g.find.rescan; req != nil && req.pane == p && req.buf == p.Buf && req.version == p.Buf.Version() {
		req.steps += delta
		g.moveRescanFind(req, false)
		return
	}
	session := g.find
	if g.FindTargetChanged() {
		active := max(0, session.activeMatch)
		if session.matchesBuffer != p.Buf {
			active = 0
			if delta > 0 {
				active = -1
			}
		}
		req := &findRescan{pane: p, buf: p.Buf, version: p.Buf.Version(), current: active, steps: delta}
		g.SetFindSearch(session.query, nil, session.options)
		g.find.rescan = req
		apply := func(result FindResults, done bool) {
			if g.find.rescan != req || g.SearchPane() != p || p.Buf != req.buf || p.Buf.Version() != req.version {
				return
			}
			req.matches = result.Matches
			if done && req.steps == 0 && req.current >= len(req.matches) {
				req.current = 0
			}
			g.SetFindSearch(session.query, req.matches, session.options)
			if !done {
				g.find.rescan = req
			}
			g.moveRescanFind(req, done)
		}
		if g.OnRescanFind != nil {
			g.OnRescanFind(session.query, session.options, apply)
		} else {
			result, _ := ScanFindBatch(context.Background(), p.Buf.Lines, 0, 0, session.query, session.options)
			apply(result, true)
		}
	} else {
		if p.SearchQuery != session.query {
			g.SetFindSearch(session.query, session.matches, session.options)
			g.SetSearchActive(max(0, session.activeMatch))
		}
		g.stepFind(delta)
	}
}

func (g *EditorGroupWidget) moveRescanFind(req *findRescan, done bool) {
	current, steps := req.current, req.steps
	req.current, req.steps = advanceFind(current, steps, len(req.matches), done)
	if req.current < 0 || req.current >= len(req.matches) {
		return
	}
	g.SetSearchActive(req.current)
	if req.current != current || req.steps != steps {
		g.NavigateSearchMatch(req.matches[req.current], req.current)
	}
}

func (g *EditorGroupWidget) stepFind(delta int) {
	p := g.SearchPane()
	n := len(p.SearchMatches)
	if n == 0 || delta == 0 {
		return
	}
	cur := ((p.SearchActive+delta)%n + n) % n
	g.SetSearchActive(cur)
	m := p.SearchMatches[cur]
	p.ResetCursorGoal()
	p.Selection.Clear()
	p.ExpandFoldContaining(m.Line)
	if p.OnCursorJump != nil {
		defer p.OnCursorJump(p.Cursor.Line, p.Cursor.Col)
	}
	p.Cursor.Line, p.Cursor.Col = m.Line, m.Col
	p.scrollViewport()
}

func (g *EditorGroupWidget) ReplaceMatch(match FindMatch, replacement string) {
	if !g.IsEditorActive() || g.SearchPane().ReadOnly {
		return
	}
	if match.Line < 0 || match.Line >= len(g.SearchPane().Buf.Lines) {
		return
	}
	if g.SearchPane().Undo != nil {
		g.SearchPane().Undo.BeginTransaction()
		defer g.SearchPane().Undo.EndTransaction()
	}
	if m := g.visualMerge(); m != nil {
		defer m.flushProjection()
	}
	runes := []rune(g.SearchPane().Buf.Lines[match.Line])
	endCol := min(match.Col+match.Len, len(runes))
	g.SearchPane().exec(&undo.DeleteSelectionCommand{
		StartLine: match.Line, StartCol: match.Col,
		EndLine: match.Line, EndCol: endCol,
	})
	if replacement != "" {
		g.SearchPane().exec(&undo.InsertStringCommand{
			Line: match.Line, Col: match.Col, Text: replacement,
		})
	}
	g.SearchPane().Cursor.Line = match.Line
	g.SearchPane().Cursor.Col = match.Col + len([]rune(replacement))
	g.SearchPane().scrollViewport()
}

func (g *EditorGroupWidget) ReplaceAll(query, replacement string, opts SearchOptions) {
	if !g.IsEditorActive() || g.SearchPane().ReadOnly || query == "" {
		return
	}
	matches, _ := FindInLines(g.SearchPane().Buf.Lines, query, opts)
	stack := g.SearchPane().Undo
	if m := g.visualMerge(); m != nil {
		stack = m.result.Undo
	}
	if stack != nil {
		stack.BeginTransaction()
		defer stack.EndTransaction()
	}
	for _, match := range slices.Backward(matches) {
		g.ReplaceMatch(match, replacement)
	}
}

func (g *EditorGroupWidget) SearchPane() *EditorPaneWidget {
	if m := g.visualMerge(); m != nil {
		return m.pane(m.focus)
	}
	return g.Editor
}

func (g *EditorGroupWidget) NavigateSearchMatch(match FindMatch, index int) {
	if p := g.SearchPane(); p.OnCursorJump != nil && g.ActiveMarkdownPreview() == nil {
		defer p.OnCursorJump(p.Cursor.Line, p.Cursor.Col)
	}
	g.PreviewSearchMatch(match, index)
}

func (g *EditorGroupWidget) PreviewSearchMatch(match FindMatch, index int) {
	g.SetSearchActive(index)
	if md := g.ActiveMarkdownPreview(); md != nil {
		md.ScrollToSearchMatch(widgets.MarkdownSearchMatch(match))
		return
	}
	p := g.SearchPane()
	p.ResetCursorGoal()
	p.Selection.Clear()
	p.ExpandFoldContaining(match.Line)
	p.Cursor.Line, p.Cursor.Col = match.Line, match.Col
	p.EnsureCursorVisible()
}
