package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func TestMultiLSPReferencesAndOutline(t *testing.T) {
	for _, primary := range []string{"go", "broken", "unsupported"} {
		t.Run(primary, func(t *testing.T) {
			a, path, _ := multiCompletionApp(t, primary)
			drain := queueTaskDelivery(t, a)
			a.RequestReferences(path, "go", 0, 1)
			a.RequestDocumentSymbols(path, "go")
			drain()
			cols, children := []int{0, 1}, []string{"go", "extra"}
			if primary != "go" {
				cols, children = []int{1}, []string{"extra"}
			}
			var got []int
			for _, item := range a.References.Items {
				if item.File != path || item.Text != "s" {
					t.Fatalf("wrong reference: %+v", item)
				}
				got = append(got, item.Col)
			}
			if !reflect.DeepEqual(got, cols) {
				t.Fatalf("columns %v, want %v", got, cols)
			}
			assertOutlineName(t, a, "parent")
			var names []string
			for _, child := range a.Symbols.Tree.Config.Items[0].Children {
				names = append(names, child.Label)
			}
			if !reflect.DeepEqual(names, children) {
				t.Fatalf("children %v, want %v", names, children)
			}
		})
	}
}

func TestMultiLSPReferencesDropStaleReply(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	drain := queueTaskDelivery(t, a)
	a.RequestReferences(path, "go", 0, 1)
	moveCursor(a, 0, 0)
	a.referenceSearch.cancelStale()
	moveCursor(a, 0, 1)
	drain()
	if len(a.References.Items) > 0 {
		t.Fatal("stale references shown after cursor moved back")
	}
}

func TestMultiLSPOutlineDropsReplyAfterRestart(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	drain := queueTaskDelivery(t, a)
	a.RequestDocumentSymbols(path, "go")
	a.lspDocs.beginRestart("extra", true)
	a.Sidebar.ActivePanel = "outline"
	drain()
	assertOutlineName(t, a, "parent")
	children := a.Symbols.Tree.Config.Items[0].Children
	if len(children) != 1 || children[0].Label != "go" {
		t.Fatalf("stale provider survived restart: %v", children)
	}
}

func TestCollectProviderReadsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		targets := []lspDocumentTarget{{Server: "primary"}, {Server: "secondary"}, {Server: "failed"}, {Server: "hung"}}
		got, err := collectProviderReads(t.Context(), targets, nil, func(ctx context.Context, d lspDocumentTarget) ([]string, error) {
			switch d.Server {
			case "primary":
				time.Sleep(200 * time.Millisecond)
			case "failed":
				return nil, errors.New("failed")
			case "hung":
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []string{d.Server}, nil
		})
		requireNoError(t, err)
		if !reflect.DeepEqual(got, [][]string{{"primary"}, {"secondary"}, nil, nil}) {
			t.Fatalf("partial results: %v", got)
		}
	})
}

func TestMergeSymbolsFlatAndNested(t *testing.T) {
	method := lsp.DocumentSymbol{Name: "Run", Kind: lsp.SKMethod, Detail: "primary", SelectionRange: lsp.Range{Start: lsp.Position{Line: 3}}}
	duplicate := method
	duplicate.Detail = "secondary"
	field := lsp.DocumentSymbol{Name: "field", Kind: lsp.SKField, SelectionRange: lsp.Range{Start: lsp.Position{Line: 2}}}
	class := lsp.DocumentSymbol{Name: "Worker", Kind: lsp.SKClass, Children: []lsp.DocumentSymbol{duplicate, field}}
	other := method
	other.Kind = lsp.SKFunction
	earlier := other
	earlier.SelectionRange.Start.Line = 1
	got := mergeSymbols([][]lsp.DocumentSymbol{{method, other}, {earlier, class}})
	class.Children = []lsp.DocumentSymbol{field, method}
	if !reflect.DeepEqual(got, []lsp.DocumentSymbol{class, earlier, other}) {
		t.Fatalf("merged symbols: %+v", got)
	}
	// A second provider can report the opposite parent relationship.
	method.Children = []lsp.DocumentSymbol{class}
	got = mergeSymbols([][]lsp.DocumentSymbol{{class}, {method}})
	if !reflect.DeepEqual(got, []lsp.DocumentSymbol{class}) {
		t.Fatalf("conflicting hierarchy: %+v", got)
	}
}

func TestMultiLSPHover(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	var previews []string
	read := func(diagnostic string) string {
		text, err := a.readHover(t.Context(), hoverKey{Path: path, Diagnostic: diagnostic}, a.documentRead(path, "go"), func(text string) { previews = append(previews, text) })
		requireNoError(t, err)
		return text
	}
	if got := read(""); got != "go\n\n---\n\nextra" || len(previews) != 1 || (previews[0] != "go" && previews[0] != "extra") {
		t.Fatalf("hover %q, previews %q", got, previews)
	}
	if got := read("extra"); got != "extra\n\n---\n\ngo" {
		t.Fatalf("duplicate diagnostic: %q", got)
	}
	a, path, _ = multiCompletionApp(t, "extra")
	if got := read(""); got != "extra" {
		t.Fatalf("identical server answers: %q", got)
	}
}

func TestMultiLSPCodeActions(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	drain := queueTaskDelivery(t, a)
	moveCursor(a, 0, 0)
	for _, server := range []string{"go", "extra"} {
		a.EditorGroup.SetDiagnosticsSource(lspDiagnosticsSource(server), path, []ui.Diagnostic{{EndCol: 1, Message: server}})
	}
	pick := func(index int) {
		t.Helper()
		a.RequestInteractiveCodeActions()
		drain()
		picker := roslynSelectWidget(t, a)
		var labels []string
		for _, item := range picker.Config.Items {
			labels = append(labels, item.Label)
		}
		if !reflect.DeepEqual(labels, []string{"[go] Direct", "[go] Fix", "[go] Deferred", "[extra] Fix", "[extra] Deferred"}) {
			t.Fatalf("actions %v", labels)
		}
		picker.Config.OnSelect(picker.Config.Items[index].ID)
		drain()
	}
	pick(3)
	event := syncFailureEvent(t, sim).(*CodeActionCommandResult)
	requireNoError(t, event.Err)
	pick(4)
	if a.editorBuffer().Lines[0] != "s" || a.Status.Notification != i18n.Format("lsp.actionEditRejected", i18n.Args{"server": "extra"}) {
		t.Fatal("secondary resolved an edit owned by primary")
	}
	pick(0)
	if a.editorBuffer().Lines[0] != "go" {
		t.Fatal("primary edit did not apply")
	}
}

func TestMultiLSPCodeActionsKeepPrimaryAfterSecondaryRestart(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.initTaskDelivery(term.NewTcellScreenFrom(sim))
	moveCursor(a, 0, 0)
	for _, server := range []string{"go", "extra"} {
		a.EditorGroup.SetDiagnosticsSource(lspDiagnosticsSource(server), path, []ui.Diagnostic{{EndCol: 1, Message: server}})
	}
	a.RequestInteractiveCodeActions()
	deliver := syncFailureEvent(t, sim).(*taskDelivery).run
	a.lspDocs.beginRestart("extra", true)
	deliver()
	picker := roslynSelectWidget(t, a)
	if len(picker.Config.Items) != 3 {
		t.Fatalf("expected only primary actions, got %+v", picker.Config.Items)
	}
	picker.Config.OnSelect(picker.Config.Items[0].ID)
	if a.editorBuffer().Lines[0] != "go" {
		t.Fatal("primary action lost during secondary restart")
	}
}

func TestSecondaryCommandCannotReportSuccessAfterRejectedEdit(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.Screen = term.NewTcellScreenFrom(sim)
	target := a.lspDocs.target(path, "extra")
	<-target.sent
	source := &CodeActionsResult{target: target, client: target.doc.client, manager: a.LspManager, Path: path}
	edit, err := json.Marshal(lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{FileURI(path): {utf16Edit(0, 0, 1, "changed")}}})
	requireNoError(t, err)
	a.executeCodeActionCommand(source, lsp.Command{Command: "extra", Arguments: []json.RawMessage{edit}}, true)
	syncFailureEvent(t, sim).(*taskDelivery).run()
	result := syncFailureEvent(t, sim).(*CodeActionCommandResult)
	requireNoError(t, result.Err)
	a.handleCodeActionCommandResult(result)
	want := i18n.Format("lsp.actionEditRejected", i18n.Args{"server": "extra"})
	if a.Status.Notification != want || a.editorBuffer().Lines[0] != "s" {
		t.Fatalf("rejected edit reported %q, want %q", a.Status.Notification, want)
	}
	a.executeCodeActionCommand(source, lsp.Command{Command: "extra"}, true)
	a.handleCodeActionCommandResult(syncFailureEvent(t, sim).(*CodeActionCommandResult))
	if a.Status.Notification != i18n.Text("status.codeActionCompleted") {
		t.Fatalf("subsequent command reported %q", a.Status.Notification)
	}
}

func TestReferencesFinalReplyRetainedWhenPanelHidden(t *testing.T) {
	a, path, _ := multiCompletionApp(t, "go")
	queue := make(chan func(), 64)
	a.tasks.post = func(run func()) error {
		queue <- run
		return nil
	}
	for _, task := range a.tasks.tasks {
		task.SetPost(a.tasks.post)
	}
	a.RequestReferences(path, "go", 0, 1)

	runNext := func() {
		t.Helper()
		select {
		case run := <-queue:
			run()
		case <-time.After(10 * time.Second):
			t.Fatal("no task delivery")
		}
	}
	runNext()
	if len(a.References.Items) == 0 {
		t.Fatal("partial reply did not populate references")
	}
	if !a.ContentSplit.ShowBottom || a.BottomPanel.ActivePanel != "references" {
		t.Fatal("partial reply did not activate the references panel")
	}

	partialCount := len(a.References.Items)
	a.HideBottomPanel()
	if a.ContentSplit.ShowBottom {
		t.Fatal("panel not hidden")
	}
	// Deliver callbacks until the reference task completes, so the final
	// reply (not just a second partial) is what gets retained.
	deadline := time.Now().Add(10 * time.Second)
	for {
		task, ok := any(a.referenceSearch.task).(interface{ Pending() bool })
		if !ok || !task.Pending() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("reference task still pending after final delivery window")
		}
		runNext()
	}
	if partialCount >= 2 {
		t.Fatalf("partial reply already contained %d items, want fewer than the final reply", partialCount)
	}
	if a.ContentSplit.ShowBottom {
		t.Fatal("late reply reopened the hidden panel")
	}
	var cols []int
	for _, item := range a.References.Items {
		cols = append(cols, item.Col)
	}
	slices.Sort(cols)
	if !reflect.DeepEqual(cols, []int{0, 1}) {
		t.Fatalf("final reference columns = %v, want [0 1] (final reply retained)", cols)
	}
}
