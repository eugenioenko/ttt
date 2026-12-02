package app

import (
	"testing"

	"github.com/eugenioenko/ttt/internal/lsp"
)

func TestInlayHintDecorations(t *testing.T) {
	lines := []string{"x := 1", "😀call(a)"}
	hints := []lsp.InlayHint{
		// UTF-16 column 2 is after the emoji's two code units: rune column 1.
		{Position: lsp.Position{Line: 1, Character: 2}, Label: lsp.InlayHintLabel{Value: ": int"}, PaddingLeft: true},
		{Position: lsp.Position{Line: 0, Character: 5}, Label: lsp.InlayHintLabel{Value: "n:"}, PaddingRight: true},
	}
	decos := inlayHintDecorations(hints, lines)
	if len(decos) != 2 {
		t.Fatalf("decorations = %d, want 2", len(decos))
	}
	if d := decos[0]; d.StartLine != 1 || d.StartCol != 1 || !d.GhostAtCol || d.GhostText != " : int" {
		t.Errorf("first decoration = %+v", d)
	}
	if d := decos[1]; d.StartLine != 0 || d.StartCol != 5 || !d.GhostAtCol || d.GhostText != "n: " {
		t.Errorf("second decoration = %+v", d)
	}
}

func TestInlayHintDecorationsCombineSameAnchor(t *testing.T) {
	lines := []string{"x := 1", "y := 2"}
	hints := []lsp.InlayHint{
		{Position: lsp.Position{Line: 0, Character: 1}, Label: lsp.InlayHintLabel{Value: "a: int"}, PaddingRight: true},
		{Position: lsp.Position{Line: 1, Character: 0}, Label: lsp.InlayHintLabel{Value: "other"}},
		{Position: lsp.Position{Line: 0, Character: 1}, Label: lsp.InlayHintLabel{Value: "b: int"}, PaddingLeft: true},
		// Past the line end both clamp to the last rune column and merge.
		{Position: lsp.Position{Line: 0, Character: 99}, Label: lsp.InlayHintLabel{Value: "tail"}},
		{Position: lsp.Position{Line: 0, Character: 99}, Label: lsp.InlayHintLabel{Value: "end"}, PaddingLeft: true},
	}
	decos := inlayHintDecorations(hints, lines)
	if len(decos) != 3 {
		t.Fatalf("decorations = %+v, want 3", decos)
	}
	// Both hints keep their padding, so the boundary carries both spaces.
	if d := decos[0]; d.StartLine != 0 || d.StartCol != 1 || !d.GhostAtCol || d.GhostText != "a: int  b: int" {
		t.Errorf("combined decoration = %+v", d)
	}
	if d := decos[1]; d.StartLine != 1 || d.StartCol != 0 || d.GhostText != "other" {
		t.Errorf("separate decoration = %+v", d)
	}
	if d := decos[2]; d.StartLine != 0 || d.StartCol != 6 || d.GhostText != "tail end" {
		t.Errorf("clamped combined decoration = %+v", d)
	}
}

func TestInlayHintDecorationsDropUnrenderableHints(t *testing.T) {
	lines := []string{"one", "two"}
	hints := []lsp.InlayHint{
		{Position: lsp.Position{Line: 0, Character: 1}, Label: lsp.InlayHintLabel{Value: ""}},
		{Position: lsp.Position{Line: 0, Character: 1}, Label: lsp.InlayHintLabel{Value: "line\nbreak"}},
		{Position: lsp.Position{Line: 9, Character: 0}, Label: lsp.InlayHintLabel{Value: "past the end"}},
		{Position: lsp.Position{Line: 1, Character: 0}, Label: lsp.InlayHintLabel{Value: "needs an edit"},
			TextEdits: []lsp.TextEdit{{Range: lsp.Range{}, NewText: "x"}}},
		{Position: lsp.Position{Line: 1, Character: 99}, Label: lsp.InlayHintLabel{Value: "clamped"}},
	}
	decos := inlayHintDecorations(hints, lines)
	if len(decos) != 1 {
		t.Fatalf("decorations = %+v, want only the clamped hint", decos)
	}
	if d := decos[0]; d.StartLine != 1 || d.StartCol != 3 || d.GhostText != "clamped" {
		t.Errorf("decoration = %+v", d)
	}
}

func TestInlayHintDecorationsNone(t *testing.T) {
	if decos := inlayHintDecorations(nil, []string{"x"}); decos != nil {
		t.Fatalf("decorations = %+v, want none", decos)
	}
}
