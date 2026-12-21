package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/dap"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type debugHover struct {
	session       *dap.Session
	frame, column int
	expression    string
}

func (a *App) dismissDebugHover() {
	if a.hover.debug {
		a.DismissHover()
	}
}

func (a *App) sourceDebugHover(path string, line, col int) debugHover {
	r := a.activeDebugPeer()
	p := &a.debugger.panel
	if r == nil || !r.evaluateForHovers || r.session == nil || r.thread == nil || r.ctx.Err() != nil || r.busy || r.stepping || p.stale {
		return debugHover{}
	}
	buf := a.EditorGroup.ActiveBuffer()
	if buf == nil || buf.Dirty || line < 0 || line >= len(buf.Lines) {
		return debugHover{}
	}
	for _, f := range p.frames {
		if f.ID != p.frameID || f.Source.Path == "" || filepath.Clean(f.Source.Path) != filepath.Clean(path) {
			continue
		}
		expr, start := debugHoverExpression(buf.Lines[line], col)
		if expr == "" {
			break
		}
		if inside, known := a.EditorGroup.Editor.Highlighter.InCommentOrString(buf, line, col); inside || !known {
			break
		}
		return debugHover{session: r.session, frame: f.ID, column: lsp.RuneToUTF16(buf.Lines[line], start) + 1, expression: expr}
	}
	return debugHover{}
}

func debugHoverExpression(line string, col int) (string, int) {
	text := []rune(line)
	ident := func(r rune) bool {
		return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
	}
	if col < 0 || col >= len(text) || !ident(text[col]) {
		return "", 0
	}
	end := col + 1
	for end < len(text) && ident(text[end]) {
		end++
	}
	start := col
	for {
		for start > 0 && ident(text[start-1]) {
			start--
		}
		if unicode.IsDigit(text[start]) || unicode.IsMark(text[start]) {
			return "", 0
		}
		base := start
		for base > 0 && unicode.IsSpace(text[base-1]) {
			base--
		}
		switch {
		case base >= 2 && (string(text[base-2:base]) == "->" || string(text[base-2:base]) == "::" || string(text[base-2:base]) == "?."):
			base -= 2
		case base > 0 && text[base-1] == '.':
			base--
		default:
			return string(text[start:end]), start
		}
		for base > 0 && unicode.IsSpace(text[base-1]) {
			base--
		}
		if base == 0 || !ident(text[base-1]) {
			return "", 0
		}
		start = base - 1
	}
}

func (h debugHover) evaluate(ctx context.Context, path string, line int) string {
	if h.session == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var body struct{ Result string }
	err := h.session.Call(ctx, "evaluate", map[string]any{
		"expression": h.expression, "context": "hover", "frameId": h.frame,
		"source": map[string]string{"path": path}, "line": line + 1, "column": h.column,
	}, &body)
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(escapeMarkdown(h.expression+" = "+body.Result), "\n", "  \n")
}
