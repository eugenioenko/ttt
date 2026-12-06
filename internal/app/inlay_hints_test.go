package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/lsp"
)

// A refresh notification applies to every document the server has open, not
// just the one being edited.
func TestInlayHintRefreshAsksEveryOpenDocument(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "inlay.log")
	t.Setenv(fakeInlayLogEnv, logPath)
	a, _ := fakePullServersApp(t, false, "b.go", "a.go", "c.py")

	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	a.inlayHints.Refresh("go")

	requests := inlayHintRequests(t, logPath)
	for _, name := range []string{"a.go", "b.go"} {
		if requests[name] != 1 {
			t.Errorf("%s hint requests = %d, want 1", name, requests[name])
		}
	}
	if requests["c.py"] != 0 {
		t.Errorf("c.py hint requests = %d, want 0: another server serves it", requests["c.py"])
	}
}

func inlayHintRequests(t *testing.T, path string) map[string]int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	requests := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			requests[line]++
		}
	}
	return requests
}

func TestInlayHintDecorations(t *testing.T) {
	lines := []string{"x := 1", "😀call(a)"}
	hints := []lsp.InlayHint{
		// UTF-16 column 2 is after the emoji's two code units: rune column 1.
		{Position: lsp.Position{Line: 1, Character: 2}, Label: lsp.InlayHintLabel{Value: ": int"}, PaddingLeft: true},
		{Position: lsp.Position{Line: 0, Character: 5}, Label: lsp.InlayHintLabel{Value: "n:"}, PaddingRight: true},
	}
	decos, spans := inlayHintDecorations(hints, lines)
	if len(decos) != 2 {
		t.Fatalf("decorations = %d, want 2", len(decos))
	}
	if d := decos[0]; d.StartLine != 1 || d.StartCol != 1 || !d.GhostAtCol || d.GhostText != " : int" {
		t.Errorf("first decoration = %+v", d)
	}
	if d := decos[1]; d.StartLine != 0 || d.StartCol != 5 || !d.GhostAtCol || d.GhostText != "n: " {
		t.Errorf("second decoration = %+v", d)
	}
	if got := spans[[2]int{1, 1}]; len(got) != 1 || got[0].start != 0 || got[0].width != 6 || got[0].hint.Label.Value != ": int" {
		t.Errorf("spans for the first hint = %+v", got)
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
	decos, spans := inlayHintDecorations(hints, lines)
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
	// Merged previews keep a span per hint, so a hover can pick the right one.
	got := spans[[2]int{0, 1}]
	if len(got) != 2 || got[0].start != 0 || got[0].width != 7 || got[1].start != 7 || got[1].hint.Label.Value != "b: int" {
		t.Errorf("spans for the merged preview = %+v", got)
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
	decos, _ := inlayHintDecorations(hints, lines)
	if len(decos) != 1 {
		t.Fatalf("decorations = %+v, want only the clamped hint", decos)
	}
	if d := decos[0]; d.StartLine != 1 || d.StartCol != 3 || d.GhostText != "clamped" {
		t.Errorf("decoration = %+v", d)
	}
}

func TestInlayHintDecorationsNone(t *testing.T) {
	if decos, _ := inlayHintDecorations(nil, []string{"x"}); decos != nil {
		t.Fatalf("decorations = %+v, want none", decos)
	}
}

func TestHintTooltipFollowsTheLabelPartUnderThePointer(t *testing.T) {
	part := func(value, tooltip string) lsp.InlayHintLabelPart {
		p := lsp.InlayHintLabelPart{Value: value}
		if tooltip != "" {
			p.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: tooltip}
		}
		return p
	}
	hint := lsp.InlayHint{
		Label: lsp.InlayHintLabel{Value: ": int", Parts: []lsp.InlayHintLabelPart{
			part(":", "colon"),
			part(" int", "type"),
		}},
		Tooltip:     &lsp.MarkupContent{Kind: "plaintext", Value: "hint"},
		PaddingLeft: true,
	}
	// The padding shifts the label parts one column right.
	for _, c := range []struct {
		offset int
		want   string
	}{
		{0, "hint"},
		{1, "colon"},
		{2, "type"},
		{5, "type"},
		{6, "hint"},
	} {
		if got := hintTooltip(hint, c.offset); got != c.want {
			t.Errorf("hintTooltip(%d) = %q, want %q", c.offset, got, c.want)
		}
	}
}

func TestInlayHintSharedServerLanguageIsolation(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "inlay.log")
	t.Setenv(fakeInlayLogEnv, logPath)
	a, paths := fakePullServersApp(t, false, "a.js", "b.ts")
	for _, path := range paths {
		a.DocVersionsMu.Lock()
		sent := a.lspSent[path]
		a.DocVersionsMu.Unlock()
		select {
		case <-sent:
		case <-time.After(10 * time.Second):
			t.Fatal("document open did not finish before replacing its manager")
		}
	}
	a.LspManager.Shutdown()
	server := config.LSPServerConfig{
		Command:              a.LspManager.ServerConfig("js").Command,
		Languages:            map[string]string{".js": "javascript", ".ts": "typescript"},
		InlayHintsByLanguage: map[string]bool{"typescript": true},
	}
	a.Settings.LSP.Servers = map[string]config.LSPServerConfig{"typescript": server}
	a.LspManager = lsp.NewManager(&a.Settings.LSP)
	t.Cleanup(a.LspManager.Shutdown)
	for _, path := range paths {
		a.NotifyLSPOpen(path, "", []string{"package a", ""})
	}
	a.inlayHints.Refresh("typescript")
	requests := inlayHintRequests(t, logPath)
	if requests["a.js"] != 0 || requests["b.ts"] != 1 {
		t.Fatalf("requests = %v", requests)
	}
	for i, path := range paths {
		requireNoError(t, a.EditorGroup.OpenFile(path))
		want := i == 1
		for _, item := range a.BuildOptionsMenu()[3].Submenu {
			if item.Command == "options.toggleLSPInlayHints" && item.Checked != menuChecked(want) {
				t.Errorf("%s menu checked = %v, want %v", path, item.Checked, menuChecked(want))
			}
		}
	}
}

// A continuation finishes the labels a slow server left unresolved past the
// display deadline. Applying it must not rewrite hints that were already
// resolved, or a tooltip open over an unchanged hint would be dismissed.
func TestInlayHintContinuationKeepsResolvedTooltip(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	path := paths[0]
	key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
	aHint := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: lsp.InlayHintLabel{Value: "A"}}
	// B came back without a label, so the bounded resolve left it for later.
	bHint := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 7}, Label: lsp.InlayHintLabel{Value: ""}}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{aHint, bHint}, resolvePending: true}, nil); !ok {
		t.Fatal("first hint set was not applied")
	}
	h := a.inlayHints
	anchor := [2]int{0, 0}
	spans := h.byFile[path].spans[anchor]
	shown, ok := inlaySpanAt(spans, 0)
	if !ok {
		t.Fatalf("hint A was not placed: %+v", h.byFile[path].spans)
	}

	// A's tooltip resolve completes and its popup opens while B is still
	// resolving, the way ShowTooltip records it.
	spans[0].hint.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "A's tooltip"}
	spans[0].resolved = true
	part := inlayHoverPart{path: path, anchor: anchor, start: shown.start, part: -1}
	a.ShowHover(hintTooltip(spans[0].hint, 0), 4, 2)
	h.showPart(part)

	// B finishes resolving and the continuation reaches applyInlayHints.
	resolvedB := lsp.InlayHint{Position: bHint.Position, Label: lsp.InlayHintLabel{Value: "B: int"}}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{aHint, resolvedB}, continuation: true}, nil); !ok {
		t.Fatal("continuation was not applied")
	}

	aSpan, ok := inlaySpanAt(h.byFile[path].spans[anchor], part.start)
	if !ok || !aSpan.resolved || hintTooltip(aSpan.hint, 0) != "A's tooltip" {
		t.Errorf("hint A lost its resolved tooltip: %+v", h.byFile[path].spans[anchor])
	}
	if h.shown == nil || *h.shown != part || a.EditorGroup.Hover == nil {
		t.Error("hint A's tooltip was dismissed by the continuation")
	}
	if got := h.byFile[path].spans[[2]int{0, 7}]; len(got) != 1 || got[0].hint.Label.Value != "B: int" {
		t.Errorf("hint B's label was not applied: %+v", h.byFile[path].spans[[2]int{0, 7}])
	}
}

// Only a continuation of the same fetched set inherits a resolved tooltip. A
// fresh pull is authoritative, and a new document version starts clean.
func TestInlayHintResolvedTooltipNotCarriedAcrossPullsOrVersions(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	path := paths[0]
	key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
	label := lsp.InlayHintLabel{Value: "A", Parts: []lsp.InlayHintLabelPart{{Value: "A"}}}
	hint := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: label}
	anchor := [2]int{0, 0}
	openTooltip := func(reply inlayHintsReply) *inlayHintSpan {
		t.Helper()
		if _, ok := a.applyInlayHints(key, "go", reply, nil); !ok {
			t.Fatal("hint set was not applied")
		}
		h := a.inlayHints
		span := &h.byFile[path].spans[anchor][0]
		span.hint.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "A's tooltip"}
		span.hint.Label.Parts[0].Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "part tooltip"}
		span.resolved = true
		return span
	}

	openTooltip(inlayHintsReply{hints: []lsp.InlayHint{hint}, resolvePending: true})
	// A fresh pull with the same label replaces that hint set.
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{hint}}, nil); !ok {
		t.Fatal("fresh pull was not applied")
	}
	if span := a.inlayHints.byFile[path].spans[anchor][0]; span.resolved || span.hint.Tooltip != nil {
		t.Errorf("fresh pull kept a resolved tooltip: %+v", span)
	}

	openTooltip(inlayHintsReply{hints: []lsp.InlayHint{hint}, resolvePending: true})
	// A continuation for a newer document version must not carry the answer
	// into text it was not resolved for.
	a.DocVersionsMu.Lock()
	a.DocVersions[path]++
	newKey := key
	newKey.version = a.DocVersions[path]
	a.DocVersionsMu.Unlock()
	if _, ok := a.applyInlayHints(newKey, "go", inlayHintsReply{hints: []lsp.InlayHint{hint}, continuation: true}, nil); !ok {
		t.Fatal("continuation for the new version was not applied")
	}
	if span := a.inlayHints.byFile[path].spans[anchor][0]; span.resolved || span.hint.Tooltip != nil {
		t.Errorf("new version kept a resolved tooltip: %+v", span)
	}
}

// A continuation reply's own label-part tooltips stay authoritative; the cached
// hint only supplies answers the reply is missing.
func TestInlayHintContinuationKeepsReplyLabelPartTooltips(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	path := paths[0]
	key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
	anchor := [2]int{0, 0}
	label := lsp.InlayHintLabel{Value: "A", Parts: []lsp.InlayHintLabelPart{{Value: "A"}}}
	hint := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: label}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{hint}, resolvePending: true}, nil); !ok {
		t.Fatal("first hint set was not applied")
	}
	span := &a.inlayHints.byFile[path].spans[anchor][0]
	span.resolved = true
	span.hint.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "cached tooltip"}
	span.hint.Label.Parts[0].Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "cached part tooltip"}

	freshPart := &lsp.MarkupContent{Kind: "plaintext", Value: "fresh part tooltip"}
	reply := hint
	reply.Label.Parts = []lsp.InlayHintLabelPart{{Value: "A", Tooltip: freshPart}}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{reply}, continuation: true}, nil); !ok {
		t.Fatal("continuation was not applied")
	}
	got := a.inlayHints.byFile[path].spans[anchor][0]
	if got.hint.Label.Parts[0].Tooltip != freshPart {
		t.Errorf("reply's label-part tooltip was replaced: %+v", got.hint.Label.Parts[0].Tooltip)
	}
	if got.hint.Tooltip == nil || got.hint.Tooltip.Value != "cached tooltip" {
		t.Errorf("cached hint tooltip was lost: %+v", got.hint.Tooltip)
	}
}

// A label that was resolved once can later come back drawn only as a string,
// with no parts, so the continuation must still carry the parts and their
// tooltips that the cache resolved; a tooltip on the reply's own label wins.
func TestInlayHintContinuationKeepsResolvedPartsWhenReplyHasNoParts(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	path := paths[0]
	key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
	anchor := [2]int{0, 0}
	partsLabel := lsp.InlayHintLabel{Value: "n: int", Parts: []lsp.InlayHintLabelPart{
		{Value: "n"},
		{Value: ": int", Tooltip: &lsp.MarkupContent{Kind: "plaintext", Value: "cached part tooltip"}},
	}}
	stringLabel := lsp.InlayHintLabel{Value: "n: int"}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{
		{Position: lsp.Position{Line: 0, Character: 0}, Label: partsLabel},
	}, resolvePending: true}, nil); !ok {
		t.Fatal("first hint set was not applied")
	}
	span := &a.inlayHints.byFile[path].spans[anchor][0]
	span.resolved = true
	span.hint.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "cached tooltip"}

	// The continuation drops the parts, so the label can only be the resolved
	// string; the parts must still be there with their cached tooltip.
	reply := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: stringLabel}
	reply.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "reply tooltip"}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{reply}, continuation: true}, nil); !ok {
		t.Fatal("continuation was not applied")
	}
	got := a.inlayHints.byFile[path].spans[anchor][0]
	if !got.resolved || got.hint.Tooltip != reply.Tooltip {
		t.Errorf("hint tooltip was not authoritative: %+v", got.hint.Tooltip)
	}
	if got.hint.Label.Value != "n: int" {
		t.Errorf("label = %q, want the reply's string label", got.hint.Label.Value)
	}
	if len(got.hint.Label.Parts) != 2 || got.hint.Label.Parts[0].Value != "n" ||
		got.hint.Label.Parts[1].Tooltip == nil || got.hint.Label.Parts[1].Tooltip.Value != "cached part tooltip" {
		t.Errorf("cached parts were dropped: %+v", got.hint.Label.Parts)
	}
}

// Two hints at one anchor can draw the same label; a continuation must carry a
// resolved answer to the hint it was resolved for, not to the first hint that
// happens to match its label.
func TestInlayHintContinuationMatchesHintIdentity(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	a.Settings.LSP.InlayHints = &enabled
	path := paths[0]
	key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
	anchor := [2]int{0, 0}
	first := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: lsp.InlayHintLabel{Value: "x"}}
	second := lsp.InlayHint{Position: lsp.Position{Line: 0, Character: 0}, Label: lsp.InlayHintLabel{Value: "x"}}
	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{first, second}, resolvePending: true}, nil); !ok {
		t.Fatal("first hint set was not applied")
	}
	h := a.inlayHints
	spans := h.byFile[path].spans[anchor]
	if len(spans) != 2 {
		t.Fatalf("expected two hints at the anchor, got %+v", spans)
	}
	// Only the second hint was resolved while the popup opened.
	spans[1].hint.Tooltip = &lsp.MarkupContent{Kind: "plaintext", Value: "second's tooltip"}
	spans[1].resolved = true

	if _, ok := a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{first, second}, continuation: true}, nil); !ok {
		t.Fatal("continuation was not applied")
	}
	spans = h.byFile[path].spans[anchor]
	if len(spans) != 2 {
		t.Fatalf("expected two hints after the continuation, got %+v", spans)
	}
	if spans[0].resolved || spans[0].hint.Tooltip != nil {
		t.Errorf("the first hint took the second hint's resolved state: %+v", spans[0])
	}
	if !spans[1].resolved || hintTooltip(spans[1].hint, 0) != "second's tooltip" {
		t.Errorf("the second hint lost its resolved tooltip: %+v", spans[1])
	}
}

func TestInlayHintDisableDropsQueuedRepliesAndClearsAllFiles(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	enabled := true
	s := *a.Settings
	s.LSP.InlayHints = &enabled
	a.ApplySettings(s)
	reply := inlayHintsReply{hints: []lsp.InlayHint{{Label: lsp.InlayHintLabel{Value: "HINT"}}}}
	for _, path := range paths {
		key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
		a.applyInlayHints(key, "go", reply, nil)
	}
	if a.EditorGroup.Editor.DiffOverlay == nil {
		t.Fatal("expected displayed hints before disabling")
	}
	queued := make(chan func(), 1)
	a.inlayHints.active.SetPost(func(run func()) error { queued <- run; return nil })
	a.inlayHints.Schedule(true)
	var deliver func()
	select {
	case deliver = <-queued:
	case <-time.After(10 * time.Second):
		t.Fatal("hint reply was not queued")
	}
	a.ToggleLSPInlayHints()
	if a.Settings.LSP.InlayHints == nil || *a.Settings.LSP.InlayHints {
		t.Fatal("toggle must save explicit global off")
	}
	deliver()
	for _, path := range paths {
		key := inlayKey{path: path, version: a.DocVersions[path], epoch: a.lspEpochs["go"], root: a.lspWorkDirFor(path, "go"), languageID: "go"}
		a.applyInlayHints(key, "go", reply, nil)
		requireNoError(t, a.EditorGroup.OpenFile(path))
		if a.EditorGroup.Editor.DiffOverlay != nil {
			t.Errorf("%s regained hints after disabling", path)
		}
	}
}

func TestInlayHintsDisabledDoNotRequest(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint("explicit=", explicit), func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "inlay.log")
			t.Setenv(fakeInlayLogEnv, logPath)
			a, _ := fakePullServersApp(t, false, "b.go", "a.go")
			if explicit {
				disabled, enabled := false, true
				a.Settings.LSP.InlayHints = &disabled
				a.Settings.LSP.Servers = map[string]config.LSPServerConfig{"go": {InlayHints: &enabled}}
			}
			a.inlayHints.Schedule(true)
			a.inlayHints.Refresh("go")
			if requests := inlayHintRequests(t, logPath); len(requests) != 0 {
				t.Fatalf("disabled hints requested: %v", requests)
			}
		})
	}
}

func TestInlayHintGlobalToggleWithoutServer(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	for _, want := range []bool{true, false} {
		a.ToggleLSPInlayHints()
		if a.Settings.LSP.InlayHints == nil || *a.Settings.LSP.InlayHints != want {
			t.Fatalf("global override = %v, want %v", a.Settings.LSP.InlayHints, want)
		}
	}
}
