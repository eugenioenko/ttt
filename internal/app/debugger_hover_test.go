package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config/debugadapter"
	"github.com/eugenioenko/ttt/v2/internal/highlight"
	"github.com/eugenioenko/ttt/v2/internal/markdown"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

func TestDebugHoverCapabilityOverrides(t *testing.T) {
	for _, tc := range []struct {
		name       string
		settings   string
		advertised bool
		want       bool
	}{
		{"omitted unsupported", `{}`, false, false},
		{"omitted supported", `{}`, true, true},
		{"enable unsupported", `{"overrides":{"evaluateForHovers":true}}`, false, true},
		{"enable supported", `{"overrides":{"evaluateForHovers":true}}`, true, true},
		{"disable unsupported", `{"overrides":{"evaluateForHovers":false}}`, false, false},
		{"disable supported", `{"overrides":{"evaluateForHovers":false}}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var adapter debugadapter.Config
			if err := json.Unmarshal([]byte(tc.settings), &adapter); err != nil {
				t.Fatal(err)
			}
			saved, err := json.Marshal(adapter)
			if err != nil {
				t.Fatal(err)
			}
			var loaded debugadapter.Config
			if err := json.Unmarshal(saved, &loaded); err != nil {
				t.Fatal(err)
			}
			caps := debugCapabilities{SupportsEvaluateForHovers: tc.advertised, SupportsDisassembleRequest: true}
			got := caps.withOverrides(loaded.Overrides)
			if got.SupportsEvaluateForHovers != tc.want || !got.SupportsDisassembleRequest {
				t.Fatalf("effective capabilities = %+v, want hover=%v and disassembly=true", got, tc.want)
			}
		})
	}
}

func TestDebugHoverExpression(t *testing.T) {
	for _, tc := range []struct {
		line string
		col  int
		want string
	}{
		{"a.b.c", 2, "a.b"}, {"a.b.c", 4, "a.b.c"},
		{"x = user . 配送.name", 15, "user . 配送.name"}, {"ptr->field", 5, "ptr->field"},
		{"f().name", 5, ""}, {"items[i].name", 10, ""}, {"a.b", 1, ""}, {"42", 1, ""},
	} {
		got, _ := debugHoverExpression(tc.line, tc.col)
		if got != tc.want {
			t.Errorf("expression at %d in %q = %q, want %q", tc.col, tc.line, got, tc.want)
		}
	}
}

func TestRuntimeHoverUsesFrameAndCombinesLiteralValueWithDiagnostic(t *testing.T) {
	_, peer, codec, _ := inspectionTestPeer(t)
	key := hoverKey{Path: "/tmp/main.c", Line: 3, Diagnostic: "diagnostic", Debug: debugHover{session: peer.session, frame: 0, column: 7, expression: "point.x"}}
	done := make(chan string, 1)
	go func() { text, _ := (&App{}).readHover(context.Background(), key, documentRead{}, nil); done <- text }()
	var req struct {
		Seq       int
		Command   string
		Arguments struct {
			Context, Expression string
			FrameID             *int
			Line, Column        int
			Source              struct{ Path string }
		}
	}
	if err := codec.ReceiveInto(&req); err != nil {
		t.Fatal(err)
	}
	a := req.Arguments
	if req.Command != "evaluate" || a.FrameID == nil || *a.FrameID != 0 || a.Context != "hover" || a.Expression != "point.x" || a.Source.Path != key.Path || a.Line != 4 || a.Column != 7 {
		t.Fatalf("evaluate request: %+v", req)
	}
	if err := codec.Send(map[string]any{"type": "response", "success": true, "request_seq": req.Seq, "body": json.RawMessage(`{"result":"**41**"}`)}); err != nil {
		t.Fatal(err)
	}
	lines := markdown.Render(<-done)
	if lines[0].Kind != markdown.KindParagraph || lines[0].Text() != "point.x = **41**" || lines[len(lines)-1].Text() != "diagnostic" {
		t.Fatalf("rendered hover: %#v", lines)
	}
	for _, span := range lines[0].Spans {
		if span.Style != term.StylePaletteItem {
			t.Fatalf("runtime text %q uses style %v", span.Text, span.Style)
		}
	}
}

func TestPendingRuntimeHoverExpiresWhenFrameChanges(t *testing.T) {
	h := hoverTestHarness(t, 123, 123)
	a := h.a
	_, peer, _, _ := inspectionTestPeer(t)
	a.debugger.run = peer
	t.Cleanup(func() { a.debugger.run = nil })
	tid := 1
	peer.thread = &tid
	path := a.EditorGroup.ActiveFilePath()
	frame := debugFrame{ID: 7}
	frame.Source.Path = path
	p := &a.debugger.panel
	p.frames, p.frameID = []debugFrame{frame}, frame.ID
	if got := a.sourceDebugHover(path, 0, 0); got.session != nil {
		t.Fatal("requested evaluation without adapter support")
	}
	peer.evaluateForHovers = true
	if got := a.sourceDebugHover(path+".other", 0, 0); got.session != nil {
		t.Fatal("used a frame from another source")
	}
	a.EditorGroup.Editor.Highlighter = highlight.New("file.go")
	t.Cleanup(a.EditorGroup.Editor.Highlighter.Close)
	a.RequestHover(path, "go", 0, 0, 8, 4, "")
	if !a.hover.debug || len(h.work) != 1 {
		t.Fatal("hover was not scheduled for the selected frame")
	}
	a.beginDebugInspection()
	h.work[0]()
	if a.hover.debug || len(h.delivery) != 0 || a.EditorGroup.Hover != nil {
		t.Fatal("expired frame retained its hover")
	}
}
