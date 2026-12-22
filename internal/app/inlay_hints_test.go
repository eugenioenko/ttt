package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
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
		sent := a.lspDocumentTargets(path, "")[0].sent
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

func TestInlayHintDisableDropsQueuedRepliesAndClearsAllFiles(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "b.go", "a.go")
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	enabled := true
	s := *a.Settings
	s.LSP.InlayHints = &enabled
	a.ApplySettings(s)
	reply := inlayHintsReply{hints: []lsp.InlayHint{{Label: lsp.InlayHintLabel{Value: "HINT"}}}}
	for _, path := range paths {
		d := a.lspDocs.target(path, "go")
		key := inlayKey{path: path, version: d.version, epoch: d.epoch, root: d.root, languageID: "go"}
		a.applyInlayHints(key, "go", reply, nil)
	}
	if overlay := a.EditorGroup.Editor.DiffOverlay; overlay == nil || len(overlay.GhostText) == 0 {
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
		d := a.lspDocs.target(path, "go")
		key := inlayKey{path: path, version: d.version, epoch: d.epoch, root: d.root, languageID: "go"}
		a.applyInlayHints(key, "go", reply, nil)
		if !a.EditorGroup.SwitchToTabByPath(path) {
			t.Fatalf("no tab for %s", path)
		}
		if overlay := a.EditorGroup.Editor.DiffOverlay; overlay != nil && len(overlay.GhostText) != 0 {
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

func TestInlayHintClearAllDismissesOpenTooltip(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	a.ShowHover("tooltip", 1, 1)
	a.inlayHints.showPart(inlayHoverPart{path: paths[0], part: -1})
	a.inlayHints.ClearAll()
	if a.hoverEditorGroup().Hover != nil {
		t.Fatal("inlay tooltip popup stayed open after its hints were cleared")
	}
}

func TestInlayHintClearAllKeepsBufferHover(t *testing.T) {
	a, _ := fakePullServersApp(t, false, "a.go")
	a.ShowHover("buffer hover", 1, 1)
	a.inlayHints.ClearAll()
	if a.hoverEditorGroup().Hover == nil {
		t.Fatal("clearing inlay hints closed an unrelated hover")
	}
}

func TestInlayHintsOnHoldDrawOnlyWhileHeld(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	s := *a.Settings
	s.LSP.InlayHints = &enabled
	s.LSP.InlayHintsOnHold = true
	a.ApplySettings(s)
	a.inlayHints.holdReported = true
	shown := func() bool {
		overlay := a.EditorGroup.Editor.DiffOverlay
		return overlay != nil && len(overlay.GhostText) != 0
	}

	d := a.lspDocs.target(paths[0], "go")
	key := inlayKey{path: paths[0], version: d.version, epoch: d.epoch, root: d.root, languageID: "go"}
	reply := inlayHintsReply{hints: []lsp.InlayHint{{Label: lsp.InlayHintLabel{Value: "HINT"}}}}
	a.applyInlayHints(key, "go", reply, nil)
	if shown() {
		t.Fatal("hints drawn before the hold")
	}
	a.inlayHints.SetHeld(true)
	if !shown() {
		t.Fatal("hints not drawn while held")
	}
	if _, _, ok := a.inlayHints.HintAt(paths[0], 0, 0, 0); !ok {
		t.Fatal("no hint under the pointer while held")
	}
	a.inlayHints.SetHeld(false)
	if shown() {
		t.Fatal("hints still drawn after the release")
	}
	if _, _, ok := a.inlayHints.HintAt(paths[0], 0, 0, 0); ok {
		t.Fatal("a hidden hint answered a hover")
	}
}

// A screen that cannot report the hold must not hide hints for good.
func TestInlayHintsOnHoldStayDrawnWithoutHoldReports(t *testing.T) {
	a, paths := fakePullServersApp(t, false, "a.go")
	enabled := true
	s := *a.Settings
	s.LSP.InlayHints = &enabled
	s.LSP.InlayHintsOnHold = true
	a.ApplySettings(s)

	d := a.lspDocs.target(paths[0], "go")
	key := inlayKey{path: paths[0], version: d.version, epoch: d.epoch, root: d.root, languageID: "go"}
	a.applyInlayHints(key, "go", inlayHintsReply{hints: []lsp.InlayHint{{Label: lsp.InlayHintLabel{Value: "HINT"}}}}, nil)
	if overlay := a.EditorGroup.Editor.DiffOverlay; overlay == nil || len(overlay.GhostText) == 0 {
		t.Fatal("hints hidden on a screen that never reports the hold")
	}
}
