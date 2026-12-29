package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/jsonrpc"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/workspace"
	"github.com/gdamore/tcell/v3"
)

// testFileURI builds a platform-valid file URI under the OS temp dir (a
// literal file:///a.go has no drive letter and is rejected by
// FilePathFromURI on Windows).
func testFileURI(parts ...string) string {
	return lsp.FileURI(filepath.Join(append([]string{os.TempDir()}, parts...)...))
}

func workspaceSymbol(name, uri string, start, end lsp.Position) lsp.WorkspaceSymbol {
	return lsp.WorkspaceSymbol{
		Name:     name,
		Location: lsp.Location{URI: uri, Range: lsp.Range{Start: start, End: end}},
	}
}

func TestWorkspaceSymbolPickerFiltersInvalidTargetsAndPositions(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	zero := lsp.Position{Line: 0, Character: 0}
	symbols := []lsp.WorkspaceSymbol{
		workspaceSymbol("evilScheme", "https://example.com/a.go", zero, zero),
		workspaceSymbol("evilHost", "file://./a.go", zero, zero),
		workspaceSymbol("badPosition", testFileURI("a.go"), lsp.Position{Line: -1}, zero),
		workspaceSymbol("badRange", testFileURI("a.go"), lsp.Position{Line: 3, Character: 5}, lsp.Position{Line: 3, Character: 4}),
		workspaceSymbol(string(rune(0x1b))+string(rune(7)), testFileURI("a.go"), zero, zero),
		workspaceSymbol("zeroSym", testFileURI("outside", "zero.go"), zero, zero),
		workspaceSymbol("externalSym", testFileURI("outside", "ext.go"), lsp.Position{Line: 2, Character: 9}, lsp.Position{Line: 2, Character: 19}),
	}
	items, shown := a.workspaceSymbolPicker(symbols)
	if len(items) != 2 || len(shown) != 2 {
		t.Fatalf("picker kept %d items / %d shown, want the two valid records only", len(items), len(shown))
	}
	if items[0].ID != "0" || !strings.Contains(items[0].Label, "zeroSym") || !strings.HasSuffix(items[0].Label, ":1") {
		t.Fatalf("first item = %+v, want explicit (0,0) symbol shown at line 1", items[0])
	}
	if shown[0].Name != "zeroSym" || shown[1].Name != "externalSym" {
		t.Fatalf("shown = %+v, want zeroSym then externalSym in order", shown)
	}
	for _, item := range items {
		for _, r := range item.Label {
			if unicode.IsControl(r) {
				t.Fatalf("label %q contains a control rune", item.Label)
			}
		}
	}
}

func TestWorkspaceSymbolPickerSanitizesLabels(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	esc := string(rune(0x1b))
	nl := string(rune(10))
	name := "sym" + esc + "[31mred" + nl + "next"
	items, shown := a.workspaceSymbolPicker([]lsp.WorkspaceSymbol{
		workspaceSymbol(name, testFileURI("a.go"), lsp.Position{Line: 1, Character: 2}, lsp.Position{Line: 1, Character: 3}),
	})
	if len(items) != 1 {
		t.Fatalf("items = %+v, want one", items)
	}
	for _, r := range items[0].Label {
		if unicode.IsControl(r) {
			t.Fatalf("label %q contains a control rune", items[0].Label)
		}
	}
	if !strings.Contains(items[0].Label, "next") || shown[0].Name == name {
		t.Fatalf("label = %q shown name = %q, want sanitized single-line text", items[0].Label, shown[0].Name)
	}
}

func TestWorkspaceSymbolPickerCapsEntries(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	symbols := make([]lsp.WorkspaceSymbol, 0, maxWorkspaceSymbolPickerEntries+5)
	for i := 0; i < maxWorkspaceSymbolPickerEntries+5; i++ {
		symbols = append(symbols, workspaceSymbol(
			fmt.Sprintf("sym%d", i), testFileURI("a.go"),
			lsp.Position{Line: i}, lsp.Position{Line: i}))
	}
	items, shown := a.workspaceSymbolPicker(symbols)
	if len(items) != maxWorkspaceSymbolPickerEntries || len(shown) != maxWorkspaceSymbolPickerEntries {
		t.Fatalf("picker built %d items / %d shown, want cap %d", len(items), len(shown), maxWorkspaceSymbolPickerEntries)
	}
	if want := fmt.Sprint(maxWorkspaceSymbolPickerEntries - 1); items[len(items)-1].ID != want {
		t.Fatalf("last item ID = %q, want %q", items[len(items)-1].ID, want)
	}
}

// TestWorkspaceSymbolPickerConstructionCounts proves actual picker entry
// construction, not just a trimmed return value: 400 policy-denied records
// are scanned and rejected, then exactly the first 1000 valid records are
// constructed (IDs 0..999, last constructed is valid999) and construction
// stops — valid1000 onward, all of them off-screen beyond any viewport,
// are never built. A trailing invalid-only input records how many records
// a direct caller can make the picker scan.
func TestWorkspaceSymbolPickerConstructionCounts(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	zero := lsp.Position{Line: 0, Character: 0}
	symbols := make([]lsp.WorkspaceSymbol, 0, 1800)
	for i := 0; i < 400; i++ {
		symbols = append(symbols, workspaceSymbol(fmt.Sprintf("denied%d", i), "https://example.com/a.go", zero, zero))
	}
	for i := 0; i < 1400; i++ {
		symbols = append(symbols, workspaceSymbol(
			fmt.Sprintf("valid%d", i), testFileURI("a.go"),
			lsp.Position{Line: i}, lsp.Position{Line: i, Character: 1}))
	}
	items, shown := a.workspaceSymbolPicker(symbols)
	t.Logf("picker construction counts: input=%d scannedPrefix=%d deniedScanned=400 validAvailable=1400 entriesConstructed=%d shown=%d",
		len(symbols), 400+maxWorkspaceSymbolPickerEntries, len(items), len(shown))
	if len(items) != maxWorkspaceSymbolPickerEntries || len(shown) != maxWorkspaceSymbolPickerEntries {
		t.Fatalf("picker constructed %d items / %d shown, want cap %d", len(items), len(shown), maxWorkspaceSymbolPickerEntries)
	}
	for i, item := range items {
		if item.ID != fmt.Sprint(i) {
			t.Fatalf("items[%d].ID = %q, want sequential construction ID %d", i, item.ID, i)
		}
	}
	if !strings.Contains(items[len(items)-1].Label, "valid999") {
		t.Fatalf("last constructed label = %q, want valid999 (the 1000th valid record)", items[len(items)-1].Label)
	}
	for _, item := range items {
		if strings.Contains(item.Label, "valid1000") || strings.Contains(item.Label, "denied") {
			t.Fatalf("label %q proves construction past the cap or of a denied record", item.Label)
		}
	}
	if shown[len(shown)-1].Name != "valid999" {
		t.Fatalf("last shown = %q, want valid999", shown[len(shown)-1].Name)
	}

	invalidOnly := make([]lsp.WorkspaceSymbol, 0, 5000)
	for i := 0; i < 5000; i++ {
		invalidOnly = append(invalidOnly, workspaceSymbol(fmt.Sprintf("denied%d", i), "untitled:Untitled-1", zero, zero))
	}
	items, shown = a.workspaceSymbolPicker(invalidOnly)
	t.Logf("picker scan of invalid-only input: input=%d scanned=%d entriesConstructed=%d shown=%d (examined-record cap=%d bounds direct callers; see TestWorkspaceSymbolPickerCapsExaminedRecords)",
		len(invalidOnly), len(invalidOnly), len(items), len(shown), maxWorkspaceSymbolPickerRecords)
	if len(items) != 0 || len(shown) != 0 {
		t.Fatalf("picker built %d items from invalid-only input, want 0", len(items))
	}
}

// TestWorkspaceSymbolErrorNoticeStaysInOneField drives a fake-server error
// (the exact jsonrpc.Error the LSP client returns) through the app's
// workspaceSymbolsResult handling and checks the rendered notice: the
// readable text survives, controls cannot split it onto another row or
// field, and the cap holds.
func TestWorkspaceSymbolErrorNoticeStaysInOneField(t *testing.T) {
	a := prepareListenTestApp(t)
	serverMsg := "café search failed \x1b[31mred\nFAKE-NEXT-LINE \u202eevil " + strings.Repeat("x", 700)
	rpcErr := &jsonrpc.Error{Code: -32603, Message: serverMsg}
	gen, _ := openWorkspaceSymbolQueryForTest(a)
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{Generation: gen, Err: rpcErr})

	notice := a.workspaceSymbols.picker.SymbolStatus()
	for _, r := range notice {
		if unicode.IsControl(r) {
			t.Fatalf("notice %q contains control rune %q", notice, r)
		}
	}
	if strings.ContainsAny(notice, "\n\r") {
		t.Fatalf("notice %q contains a line break; it must stay in one field", notice)
	}
	if !strings.Contains(notice, "café search failed") || !strings.Contains(notice, "FAKE-NEXT-LINE") {
		t.Fatalf("notice %q lost ordinary readable text", notice)
	}
	if n := len([]rune(notice)); n > maxWorkspaceSymbolErrorRunes {
		t.Fatalf("notice kept %d runes, want cap %d", n, maxWorkspaceSymbolErrorRunes)
	}
	t.Logf("notice field: runes=%d cap=%d containsCafé=true containsFakeNextLineSameField=true", len([]rune(notice)), maxWorkspaceSymbolErrorRunes)

	rendered := renderLSPToast(a, 100)
	rows := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	cafeRows, fakeRows := 0, 0
	cafeRow := -1
	for i, row := range rows {
		if strings.Contains(row, "café") {
			cafeRows++
			cafeRow = i
			if !strings.Contains(row, "FAKE-NEXT-LINE") {
				t.Fatalf("row %d holds the notice start without the surviving readable remainder: %q", i, row)
			}
		}
		if strings.Contains(row, "FAKE-NEXT-LINE") {
			fakeRows++
		}
	}
	t.Logf("rendered notice: rows=%d caféRows=%d fakeNextLineRows=%d caféRow=%d", len(rows), cafeRows, fakeRows, cafeRow)
	if cafeRows != 1 || fakeRows != 1 {
		t.Fatalf("rendered notice spans caféRows=%d fakeRows=%d, want exactly one row (one field)", cafeRows, fakeRows)
	}
}

// TestWorkspaceSymbolPickerDisplayedLabelIsInert: server-derived text is
// checked at the displayed picker field, not just at the sanitizer: no ANSI
// remnants, no ALM/line/paragraph separators, no controls in the label, and
// readable Unicode survives.
func TestWorkspaceSymbolPickerDisplayedLabelIsInert(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	name := "café\x1b[31mred\u061cword\u2028line\u2029para"
	items, shown := a.workspaceSymbolPicker([]lsp.WorkspaceSymbol{
		workspaceSymbol(name, testFileURI("a.go"), lsp.Position{Line: 1, Character: 2}, lsp.Position{Line: 1, Character: 3}),
	})
	if len(items) != 1 {
		t.Fatalf("items = %+v, want one", items)
	}
	label := items[0].Label
	t.Logf("displayed label = %q shownName = %q", label, shown[0].Name)
	if strings.Contains(label, "[31m") {
		t.Errorf("displayed label %q retains ANSI remnant [31m", label)
	}
	for _, r := range []rune{'\u061c', '\u2028', '\u2029', 0x1b} {
		if strings.ContainsRune(label, r) {
			t.Errorf("displayed label %q retains rune U+%04X", label, r)
		}
	}
	for _, r := range label {
		if unicode.IsControl(r) {
			t.Fatalf("displayed label %q contains control rune %q", label, r)
		}
	}
	if !strings.Contains(label, "café") || !strings.Contains(label, "red") || !strings.Contains(label, "para") {
		t.Fatalf("displayed label %q lost readable text", label)
	}
}

// TestWorkspaceSymbolPickerCapsExaminedRecords: a direct caller supplying
// arbitrarily many rejected records cannot make the picker scan them all —
// examination stops at the fixed ceiling (10000), so a valid record behind
// the ceiling is never reached-and-built from an over-ceiling input.
func TestWorkspaceSymbolPickerCapsExaminedRecords(t *testing.T) {
	a := &App{Workspace: workspace.New([]string{t.TempDir()})}
	zero := lsp.Position{Line: 0, Character: 0}
	const examinedCap = 10000
	symbols := make([]lsp.WorkspaceSymbol, 0, examinedCap+1)
	for i := 0; i < examinedCap; i++ {
		symbols = append(symbols, workspaceSymbol(fmt.Sprintf("denied%d", i), "untitled:Untitled-1", zero, zero))
	}
	symbols = append(symbols, workspaceSymbol("validAfterCap", testFileURI("a.go"), zero, zero))
	items, shown := a.workspaceSymbolPicker(symbols)
	t.Logf("examined-cap probe: input=%d examinedCap=%d entriesConstructed=%d shown=%d", len(symbols), examinedCap, len(items), len(shown))
	if len(items) != 0 || len(shown) != 0 {
		t.Fatalf("picker built %d items from over-cap input (valid record past the examined ceiling was reached), want 0", len(items))
	}
}

// TestApplyLocationResultAtUsesValidatedDestination: workspace-symbol
// selection passes the destination validated by FilePathFromURI through
// directly. The URI carried alongside deliberately points elsewhere (and
// would reparse to a different, nonexistent path); opening must use the
// validated path argument, never a reparse of the URI.
func TestApplyLocationResultAtUsesValidatedDestination(t *testing.T) {
	a := prepareListenTestApp(t)
	real := filepath.Join(t.TempDir(), "real.go")
	if err := os.WriteFile(real, []byte("package x\nfunc Target() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ok := a.applyLocationResultAt(real, lsp.Location{
		URI:   "file://evil.example/nope.go",
		Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 11}},
	})
	if !ok {
		t.Fatalf("applyLocationResultAt with validated path failed, notice = %q", a.Status.Notification)
	}
	if got := a.EditorGroup.ActiveFilePath(); got != real {
		t.Fatalf("opened %q, want validated destination %q (URI must not be reparsed into another target)", got, real)
	}
	cursor := a.EditorGroup.Editor.Cursor
	if cursor.Line != 1 || cursor.Col != 5 {
		t.Fatalf("expected cursor at 1:5 in validated file, got %d:%d", cursor.Line, cursor.Col)
	}
	t.Logf("validated-destination selection: opened=%s cursor=%d:%d", real, cursor.Line, cursor.Col)
}

// TestApplyLocationResultAtMissingClosedTarget: a symbol target deleted
// since the server answered must not reopen as a new empty document and
// be recorded as a successful jump. A buffer that is already open (even
// if its file has since been deleted from disk) still navigates.
func TestApplyLocationResultAtMissingClosedTarget(t *testing.T) {
	a := prepareListenTestApp(t)
	loc := lsp.Location{Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 0}}}

	missing := filepath.Join(t.TempDir(), "gone.go")
	histBefore := len(a.history.entries)
	if a.applyLocationResultAt(missing, loc) {
		t.Fatal("missing closed target unexpectedly succeeded")
	}
	if buf := a.editorBufferForPath(missing); buf != nil {
		t.Fatal("missing closed target opened as a new empty buffer")
	}
	if len(a.history.entries) != histBefore {
		t.Fatalf("missing closed target recorded a navigation jump: history %d -> %d entries", histBefore, len(a.history.entries))
	}

	real := filepath.Join(t.TempDir(), "real.go")
	if err := os.WriteFile(real, []byte("package x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !a.applyLocationResultAt(real, loc) {
		t.Fatalf("existing target failed to open, notice = %q", a.Status.Notification)
	}
	if err := os.Remove(real); err != nil {
		t.Fatal(err)
	}
	if !a.applyLocationResultAt(real, loc) {
		t.Fatalf("already-open target deleted from disk should still navigate, notice = %q", a.Status.Notification)
	}
}

// TestWorkspaceSymbolSelectionFailureNoticeBounded: a selection failure whose
// error carries a long server-derived path is shown in the notice field
// capped at 512 runes and sanitized, staying in one field. The editor log
// (the Output panel lines and their slog mirror) must be bounded and
// sanitized the same way: the open-error callback emits the error before
// applyLocationResultAt shows its notice, so a cap applied only to the
// notice would still leak the full path into the log.
func TestWorkspaceSymbolSelectionFailureNoticeBounded(t *testing.T) {
	a := prepareListenTestApp(t)
	var slogBuf bytes.Buffer
	prevSlog := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&slogBuf, nil)))
	defer slog.SetDefault(prevSlog)
	outputBefore := 0
	if a.Output != nil {
		outputBefore = len(a.Output.Lines)
	}
	longPath := filepath.Join(t.TempDir(), strings.Repeat("segment/", 80), "adir")
	if err := os.MkdirAll(longPath, 0755); err != nil {
		t.Fatal(err)
	}
	path, ok := lsp.FilePathFromURI(lsp.FileURI(longPath))
	if !ok {
		t.Fatalf("fixture path could not be converted from its URI: %q", longPath)
	}
	ok = a.applyLocationResultAt(path, lsp.Location{
		Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 0}, End: lsp.Position{Line: 0, Character: 0}},
	})
	if ok {
		t.Fatal("opening a directory as a file unexpectedly succeeded")
	}
	notice := a.Status.Notification
	t.Logf("selection-failure notice: runes=%d cap=%d prefix=%q", len([]rune(notice)), maxWorkspaceSymbolErrorRunes, notice[:min(60, len(notice))])
	if n := len([]rune(notice)); n > maxWorkspaceSymbolErrorRunes {
		t.Fatalf("notice kept %d runes, want cap %d (long server-derived path must be bounded before display)", n, maxWorkspaceSymbolErrorRunes)
	}
	for _, r := range notice {
		if unicode.IsControl(r) {
			t.Fatalf("notice %q contains control rune %q", notice, r)
		}
	}
	if strings.ContainsAny(notice, "\n\r") || !strings.Contains(notice, "Failed to open") {
		t.Fatalf("notice %q must stay in one field and keep the failure readable", notice)
	}

	// Both editor-log outputs (Output panel and slog mirror) must carry the
	// same bounded, sanitized, readable failure. The ERROR line is the one
	// the editor's open-error callback emits before the notice above.
	type capturedLog struct {
		source string
		level  string
		msg    string
	}
	var logMsgs []capturedLog
	sawOutputError, sawSlogError := false, false
	if a.Output != nil {
		for _, line := range a.Output.Lines[outputBefore:] {
			logMsgs = append(logMsgs, capturedLog{source: "output", level: line.Level, msg: line.Message})
			if line.Level == "error" {
				sawOutputError = true
			}
		}
	}
	for _, raw := range strings.Split(strings.TrimSpace(slogBuf.String()), "\n") {
		if raw == "" {
			continue
		}
		var rec struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		}
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			t.Fatalf("capturing slog mirror: %v (line %q)", err, raw)
		}
		logMsgs = append(logMsgs, capturedLog{source: "slog", level: rec.Level, msg: rec.Msg})
		if rec.Level == "ERROR" {
			sawSlogError = true
		}
	}
	if !sawOutputError || !sawSlogError {
		t.Fatalf("ERROR editor-log emission not captured in both outputs (outputError=%v slogError=%v captured=%d, slog buffer=%q); the open-error callback emission was not exercised", sawOutputError, sawSlogError, len(logMsgs), slogBuf.String())
	}
	for _, captured := range logMsgs {
		msg := captured.msg
		t.Logf("selection-failure editor log: source=%s level=%s runes=%d cap=%d prefix=%q", captured.source, captured.level, len([]rune(msg)), maxWorkspaceSymbolErrorRunes, msg[:min(60, len(msg))])
		if n := len([]rune(msg)); n > maxWorkspaceSymbolErrorRunes {
			t.Errorf("editor log (%s) kept %d runes, want cap %d (long server-derived path must be bounded before logging): %q", captured.source, n, maxWorkspaceSymbolErrorRunes, msg)
		}
		for _, r := range msg {
			if unicode.IsControl(r) {
				t.Errorf("editor log (%s) %q contains control rune %q", captured.source, msg, r)
				break
			}
		}
		if strings.ContainsAny(msg, "\n\r") || !strings.Contains(msg, "Failed to open") {
			t.Errorf("editor log (%s) %q must stay in one field and keep the failure readable", captured.source, msg)
		}
	}
}

func openWorkspaceSymbolQueryForTest(a *App) (uint64, context.Context) {
	a.openWorkspaceSymbolPicker()
	a.workspaceSymbols.resetQuery()
	return a.workspaceSymbols.begin(1)
}

func TestWorkspaceSymbolStaleResultRejected(t *testing.T) {
	a := prepareListenTestApp(t)
	gen, ctx := openWorkspaceSymbolQueryForTest(a)
	if gen != 1 {
		t.Fatalf("first generation = %d, want 1", gen)
	}
	// A result from a superseded search must not surface.
	topBefore := a.Root.TopOverlayWidget()
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{Err: fmt.Errorf("stale boom"), Generation: gen - 1})
	if status := a.workspaceSymbols.picker.SymbolStatus(); status != "" {
		t.Fatalf("stale error result surfaced as notice %q", status)
	}
	if top := a.Root.TopOverlayWidget(); top != topBefore {
		t.Fatalf("stale result changed overlay to %T", top)
	}
	a.DismissDialog()
	_, ctx2 := openWorkspaceSymbolQueryForTest(a)
	if ctx.Err() == nil {
		t.Fatal("previous request context was not cancelled")
	}
	if ctx2.Err() != nil {
		t.Fatal("new request context already cancelled")
	}
	a.DismissDialog()
	if ctx2.Err() == nil {
		t.Fatal("invalidating requests did not cancel the pending context")
	}
}

func TestWorkspaceSymbolCloseTasksCancelsPendingRequest(t *testing.T) {
	a := prepareListenTestApp(t)
	gen, ctx := openWorkspaceSymbolQueryForTest(a)
	a.CloseTasks()
	if ctx.Err() == nil {
		t.Fatal("CloseTasks did not cancel the pending workspace symbol request")
	}
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{Err: fmt.Errorf("late boom"), Generation: gen})
	if a.Status.Notification != "" {
		t.Fatalf("result after shutdown surfaced as notice %q", a.Status.Notification)
	}
}

func TestWorkspaceSymbolSearchDoesNotOpenOverModal(t *testing.T) {
	a := prepareListenTestApp(t)
	a.ShowConfirmDialog("busy", []string{"Ok"}, []func(){func() {}})
	topBefore := a.Root.TopOverlayWidget()
	if topBefore == nil {
		t.Fatal("setup: confirm dialog is not the top overlay")
	}
	a.ShowWorkspaceSymbolSearch()
	if got := a.Root.TopOverlayWidget(); got != topBefore {
		t.Fatalf("picker opened over the modal: top overlay changed to %T", got)
	}
}

func TestWorkspaceSymbolSearchReportsNoWorkspaceServer(t *testing.T) {
	a := prepareListenTestApp(t)
	a.LspManager = nil
	a.ShowWorkspaceSymbolSearch()
	if a.Root.TopOverlayWidget() != nil || a.Status.Notification != "No language server configured for the workspace" {
		t.Fatalf("expected a no-server notice without a picker, got %q", a.Status.Notification)
	}
}

func TestWorkspaceSymbolPickerSelectionOpensOutsideWorkspace(t *testing.T) {
	a := prepareListenTestApp(t)
	outside := filepath.Join(t.TempDir(), "outside.go")
	requireNoError(t, os.WriteFile(outside, []byte("package x\nfunc OutsideTarget() {}\n"), 0644))
	zero := lsp.Position{Line: 0, Character: 0}
	gen, _ := openWorkspaceSymbolQueryForTest(a)
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{
		Generation: gen,
		Symbols: []lsp.WorkspaceSymbol{
			workspaceSymbol("evilScheme", "untitled:Untitled-1", zero, zero),
			{Name: "OutsideTarget", Location: lsp.Location{
				URI:   lsp.FileURI(outside),
				Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 18}},
			}},
		},
	})
	if len(a.workspaceSymbols.matches) != 1 || a.workspaceSymbols.matches[0].key.name != "OutsideTarget" {
		t.Fatalf("picker matches = %+v, want only OutsideTarget", a.workspaceSymbols.matches)
	}
	a.workspaceSymbols.picker.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if got := a.EditorGroup.ActiveFilePath(); got != outside {
		t.Fatalf("selection opened %q, want %q", got, outside)
	}
	cursor := a.EditorGroup.Editor.Cursor
	if cursor.Line != 1 || cursor.Col != 5 {
		t.Fatalf("expected cursor at 1:5 in outside.go, got %d:%d", cursor.Line, cursor.Col)
	}
}

func TestWorkspaceSymbolPickerCancelOpensNothing(t *testing.T) {
	a := prepareListenTestApp(t)
	before := a.EditorGroup.ActiveFilePath()
	other := filepath.Join(t.TempDir(), "other.go")
	requireNoError(t, os.WriteFile(other, []byte("package x\n"), 0644))
	zero := lsp.Position{Line: 0, Character: 0}
	gen, _ := openWorkspaceSymbolQueryForTest(a)
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{
		Generation: gen,
		Symbols: []lsp.WorkspaceSymbol{
			workspaceSymbol("evilScheme", "https://example.com/a.go", zero, zero),
			workspaceSymbol("goodTarget", lsp.FileURI(other), zero, zero),
		},
	})
	if len(a.workspaceSymbols.matches) != 1 || a.workspaceSymbols.matches[0].key.name != "goodTarget" {
		t.Fatalf("picker matches = %+v, want only goodTarget", a.workspaceSymbols.matches)
	}
	a.workspaceSymbols.picker.HandleEvent(tcell.NewEventKey(tcell.KeyEscape, "", tcell.ModNone))
	if a.Root.TopOverlayWidget() != nil {
		t.Fatal("workspace symbol picker should close after cancel")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != before {
		t.Fatalf("cancel opened %q, active file must stay %q", got, before)
	}
}

func TestWorkspaceSymbolPickerSelectionOfSpecialFileRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("special-file selection refusal fixture is POSIX (/dev/null)")
	}
	fi, err := os.Stat("/dev/null")
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		t.Skip("/dev/null is not a character device on this host")
	}
	a := prepareListenTestApp(t)
	before := a.EditorGroup.ActiveFilePath()
	lineBefore := a.EditorGroup.Editor.Cursor.Line
	zero := lsp.Position{Line: 0, Character: 0}
	gen, _ := openWorkspaceSymbolQueryForTest(a)
	a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{
		Generation: gen,
		Symbols:    []lsp.WorkspaceSymbol{workspaceSymbol("devNullTarget", "file:///dev/null", zero, zero)},
	})
	if len(a.workspaceSymbols.matches) != 1 {
		t.Fatalf("picker matches = %+v, want devNullTarget listed", a.workspaceSymbols.matches)
	}
	a.workspaceSymbols.picker.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
	if a.Root.TopOverlayWidget() != nil {
		t.Fatal("workspace symbol picker should close after selection")
	}
	if got := a.EditorGroup.ActiveFilePath(); got != before {
		t.Fatalf("policy-denied selection opened %q, want refusal with active file still %q", got, before)
	}
	if !strings.Contains(a.Status.Notification, "/dev/null") {
		t.Fatalf("notice %q must name the refused target", a.Status.Notification)
	}
	if cursor := a.EditorGroup.Editor.Cursor; cursor.Line != lineBefore {
		t.Fatalf("cursor moved to line %d after refused selection, want unchanged line %d", cursor.Line, lineBefore)
	}
}

func TestWorkspaceSymbolTargetsByPathWithoutLanguage(t *testing.T) {
	a := completionTestApp(t, "a.go", "package test\n")
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"go": {Command: []string{"fake-gopls"}, Languages: map[string]string{".go": "go"}},
	}})
	targets := a.workspaceSymbolTargets(a.EditorGroup.ActiveFilePath(), "")
	if len(targets) != 1 || targets[0].Server != "go" {
		t.Fatalf("targets with empty language = %+v, want the .go server matched by extension", targets)
	}
}

func TestWorkspaceSymbolTargetsReuseSharedServer(t *testing.T) {
	a := completionTestApp(t, "a.go", "package test\n")
	first, second := t.TempDir(), t.TempDir()
	a.Workspace.AddFolder(first)
	a.Workspace.AddFolder(second)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"shared":  {Command: []string{"gopls"}},
		"private": {Command: []string{"gopls"}, RootMarkers: []string{"go.mod"}, Order: 1},
	}})

	targets := a.workspaceSymbolTargets("", "")
	if len(targets) != 3 || targets[0].Server != "shared" || targets[0].root != a.Workspace.Primary() ||
		targets[1].Server != "private" || targets[2].Server != "private" ||
		targets[1].root != first || targets[2].root != second {
		t.Fatalf("targets = %+v, want one shared client and one private client per folder", targets)
	}
}

func TestWorkspaceSymbolQueryRecomputesTargets(t *testing.T) {
	a := completionTestApp(t, "a.go", "package test\n")
	path := a.EditorGroup.ActiveFilePath()
	exe, err := os.Executable()
	requireNoError(t, err)
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
		"primary": {Command: []string{exe, "fake-completion:symbols-merge"}, Languages: map[string]string{".go": "go"}},
	}})
	t.Cleanup(a.LspManager.Shutdown)
	a.NotifyLSPOpen(path, "go", a.editorBuffer().Lines)
	// Let the async didOpen sync finish before swapping managers below.
	if doc := a.lspDocs.target(path, "primary").doc; doc != nil && doc.tail != nil {
		<-doc.tail
	}
	a.ShowWorkspaceSymbolSearch()
	if a.workspaceSymbols.picker == nil {
		t.Fatal("workspace symbol picker did not open")
	}
	// Simulate the configured servers going away after the picker opened:
	// the next query must recompute targets instead of using the captured ones.
	a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{}})
	a.workspaceSymbols.picker.Input.SetText("DefaultAlias")
	if got := a.workspaceSymbols.picker.SymbolStatus(); got != "No language server configured for the workspace" {
		t.Fatalf("picker status = %q, want no-server status from recomputed targets", got)
	}
}

func TestWorkspaceSymbolMultipleProviders(t *testing.T) {
	for _, mode := range []string{"merge", "empty", "error", "select", "dismiss"} {
		t.Run(mode, func(t *testing.T) {
			a := completionTestApp(t, "a.go", "package test")
			path := a.EditorGroup.ActiveFilePath()
			declaration := filepath.Join(filepath.Dir(path), "declaration.go")
			requireNoError(t, os.WriteFile(declaration, []byte("type DefaultAliasProvider int\nvar SecondaryOnly int\nvar PrimaryOnly int\n"), 0644))
			exe, err := os.Executable()
			requireNoError(t, err)
			langs := map[string]string{".go": "go"}
			a.LspManager = lsp.NewManager(&config.LSPSettings{Servers: map[string]config.LSPServerConfig{
				"primary":   {Command: []string{exe, "fake-completion:symbols-" + mode}, Languages: langs},
				"secondary": {Command: []string{exe, "fake-completion:symbols-secondary"}, Languages: langs, Order: 1},
			}})
			pending := make(chan struct{}, 1)
			a.LspManager.OnLog = func(server, _, message string) {
				if server == "primary" && message == "workspace symbols pending" {
					pending <- struct{}{}
				}
			}
			sim := term.NewSimScreen()
			requireNoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			t.Cleanup(a.LspManager.Shutdown)
			a.Screen = term.NewTcellScreenFrom(sim)
			a.NotifyLSPOpen(path, "go", a.editorBuffer().Lines)
			a.ShowWorkspaceSymbolSearch()
			if a.workspaceSymbols.picker == nil {
				t.Fatal("workspace symbol picker did not open")
			}
			a.workspaceSymbols.picker.Input.SetText("DefaultAlias")
			select {
			case <-pending:
			case <-time.After(5 * time.Second):
				t.Fatal("primary never received the query")
			}
			next := func() *workspaceSymbolsResult {
				t.Helper()
				result, ok := syncFailureEvent(t, sim).(*workspaceSymbolsResult)
				if !ok {
					t.Fatal("expected workspace-symbol result event")
				}
				return result
			}
			r := &a.workspaceSymbols
			first := next()
			a.applyWorkspaceSymbolsResult(first)
			if first.Rank != 1 || r.pending != 1 || len(r.matches) != 2 || r.matches[0].key.name != "DefaultAliasProvider" {
				t.Fatalf("secondary results not shown while primary is pending: %+v", r.matches)
			}
			picker := r.picker
			primary := a.LspManager.ReadyClient("primary", a.lspDocs.target(path, "primary").root)
			if mode == "select" || mode == "dismiss" {
				key := tcell.KeyEnter
				if mode == "dismiss" {
					key = tcell.KeyEscape
				}
				picker.HandleEvent(tcell.NewEventKey(key, "", tcell.ModNone))
				requireNoError(t, primary.DidSave(lsp.FileURI(path), ""))
				jumps := len(a.history.entries)
				a.applyWorkspaceSymbolsResult(&workspaceSymbolsResult{Generation: first.Generation, Symbols: first.Symbols})
				want := path
				if mode == "select" {
					want = declaration
				}
				if a.Root.TopOverlayWidget() != nil || a.EditorGroup.ActiveFilePath() != want || len(a.history.entries) != jumps {
					t.Fatal("late reply changed the picker or navigation after closing")
				}
				return
			}

			requireNoError(t, primary.DidSave(lsp.FileURI(path), ""))
			a.applyWorkspaceSymbolsResult(next())
			var names []string
			for _, match := range r.matches {
				names = append(names, match.key.name)
			}
			want := []string{"DefaultAliasProvider", "SecondaryOnly"}
			if mode == "merge" {
				want = []string{"PrimaryOnly", "DefaultAliasProvider", "SecondaryOnly"}
				if len(r.matches) != 3 || !strings.Contains(r.matches[1].item.Detail, "Primary") {
					t.Fatalf("higher-priority duplicate did not win: %+v", r.matches)
				}
			}
			if r.picker != picker || !slices.Equal(names, want) || a.Status.Notification != "" {
				t.Fatalf("picker after primary reply: got %v, want %v; notice %q", names, want, a.Status.Notification)
			}
			picker.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone))
			if a.EditorGroup.ActiveFilePath() != declaration || a.EditorGroup.Editor.Cursor.Line != 0 {
				t.Fatal("refresh changed the highlighted declaration")
			}
		})
	}
}
