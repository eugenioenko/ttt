package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/core/undo"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/term"
)

func recordSignatureRequest(server, text string, pos lsp.Position) bool {
	f, err := os.OpenFile(os.Getenv("TTT_APP_SIGNATURE_TRACE"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(f, "%s %s %d:%d\n", server, strings.TrimSuffix(text, "\n"), pos.Line, pos.Character)
	return f.Close() == nil && err == nil
}

func signatureTestApp(t *testing.T, primary string) (*App, func(rune), func() string, <-chan struct{}) {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "requests")
	t.Setenv("TTT_APP_SIGNATURE_TRACE", trace)
	a, path, pending := multiCompletionApp(t, primary)
	for _, d := range a.lspDocumentTargets(path, "go") {
		<-d.sent
	}
	typeRune := func(ch rune) {
		_, col := a.EditorGroup.ActiveCursor()
		a.EditorGroup.Editor.ExecCommand(&undo.InsertRuneCommand{Line: 0, Col: col, Rune: ch})
		moveCursor(a, 0, col+1)
		a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
		a.CheckSignatureHelpTrigger()
	}
	requests := func() string {
		t.Helper()
		b, err := os.ReadFile(trace)
		requireNoError(t, err)
		return string(b)
	}
	return a, typeRune, requests, pending
}

func TestMultiLSPSignatureHelpFallback(t *testing.T) {
	for _, tc := range []struct {
		primary, winner string
		askedPrimary    bool
	}{
		{"go", "go", true}, {"empty", "extra", true}, {"null", "extra", true}, {"blank", "extra", true},
		{"error", "extra", true}, {"broken", "extra", false}, {"unsupported", "extra", false},
	} {
		t.Run(tc.primary, func(t *testing.T) {
			a, typeRune, requests, _ := signatureTestApp(t, tc.primary)
			drain := queueTaskDelivery(t, a)
			typeRune('😀')
			typeRune('(')
			drain()
			if popup := a.EditorGroup.SignatureHelp; popup == nil || popup.Label != tc.winner+"(value)" {
				t.Fatalf("unexpected signature: %+v", popup)
			}
			want := ""
			if tc.askedPrimary {
				want += tc.primary + " s😀( 0:4\n"
			}
			if tc.winner == "extra" {
				want += "extra s😀( 0:4\n"
			}
			if got := requests(); got != want {
				t.Fatalf("requests %q, want %q", got, want)
			}
		})
	}
}

func TestMultiLSPSignatureHelpTriggersAndSupersession(t *testing.T) {
	a, typeRune, requests, _ := signatureTestApp(t, "go")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.initTaskDelivery(term.NewTcellScreenFrom(sim))
	next := func() func() { return syncFailureEvent(t, sim).(*taskDelivery).run }
	typeRune(';')
	typeRune('(')
	late := next()
	typeRune(':')
	next()()
	late()
	if popup := a.EditorGroup.SignatureHelp; popup == nil || popup.Label != "extra(value)" {
		t.Fatalf("old signature replaced newer reply: %+v", popup)
	}
	typeRune(';')
	next()()
	typeRune(',')
	next()()
	typeRune(')')
	if a.EditorGroup.SignatureHelp != nil {
		t.Fatal("closing parenthesis did not dismiss signature help")
	}
	want := "go s;( 0:3\nextra s;(: 0:4\nextra s;(:; 0:5\ngo s;(:;, 0:6\n"
	if got := requests(); got != want {
		t.Fatalf("requests %q, want %q", got, want)
	}
}

func TestMultiLSPSignatureHelpRestartAndEmptyReply(t *testing.T) {
	a, typeRune, _, _ := signatureTestApp(t, "empty")
	sim := term.NewSimScreen()
	requireNoError(t, sim.Init())
	t.Cleanup(sim.Fini)
	a.initTaskDelivery(term.NewTcellScreenFrom(sim))
	typeRune('(')
	deliver := syncFailureEvent(t, sim).(*taskDelivery).run
	a.lspDocs.beginRestart("extra", true)
	deliver()
	if a.EditorGroup.SignatureHelp != nil {
		t.Fatal("accepted signature from a restarted provider")
	}
	a.ShowSignatureHelp(&SignatureHelpResult{Label: "old(value)"})
	typeRune(',')
	syncFailureEvent(t, sim).(*taskDelivery).run()
	if a.EditorGroup.SignatureHelp != nil {
		t.Fatal("empty reply left the old parameter visible")
	}
}

func TestSignatureHelpFollowsTheCursorOutOfTheCall(t *testing.T) {
	for _, tc := range []struct {
		name, primary string
		edit          func(a *App, typeRune func(rune))
		open          bool
	}{
		{"typing outside a call", "empty", func(_ *App, typeRune func(rune)) { typeRune('x') }, false},
		{"typing while the server fails", "error", func(_ *App, typeRune func(rune)) { typeRune('x') }, true},
		{"typing an argument", "go", func(_ *App, typeRune func(rune)) { typeRune('x') }, true},
		{"deleting to the start of the line", "empty", func(a *App, _ func(rune)) {
			a.EditorGroup.Editor.ExecCommand(&undo.DeleteSelectionCommand{EndCol: 1})
			moveCursor(a, 0, 0)
			a.NotifyLSPChange(a.EditorGroup.ActiveFilePath(), "go", a.editorBuffer().Lines)
			a.CheckSignatureHelpTrigger()
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, typeRune, _, _ := signatureTestApp(t, tc.primary)
			for _, d := range a.lspDocumentTargets(a.EditorGroup.ActiveFilePath(), "go") {
				_, err := a.lspDocumentClient(t.Context(), a.LspManager, d)
				requireNoError(t, err)
			}
			sim := term.NewSimScreen()
			requireNoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			a.initTaskDelivery(term.NewTcellScreenFrom(sim))
			a.lspDocs.beginRestart("extra", true)
			a.ShowSignatureHelp(&SignatureHelpResult{Label: "old(value)"})
			tc.edit(a, typeRune)
			for range 2 {
				syncFailureEvent(t, sim).(*taskDelivery).run()
			}
			if got := a.EditorGroup.SignatureHelp != nil; got != tc.open {
				t.Fatalf("signature help open = %v, want %v", got, tc.open)
			}
		})
	}
}

func TestMultiLSPSignatureHelpPasteIntoAnotherCall(t *testing.T) {
	for _, when := range []string{"before fallback", "before delivery"} {
		t.Run(when, func(t *testing.T) {
			primary := "held"
			if when == "before delivery" {
				primary = "empty"
			}
			a, typeRune, requests, pending := signatureTestApp(t, primary)
			sim := term.NewSimScreen()
			requireNoError(t, sim.Init())
			t.Cleanup(sim.Fini)
			a.initTaskDelivery(term.NewTcellScreenFrom(sim))
			typeRune('(')
			var deliver func()
			if when == "before delivery" {
				deliver = syncFailureEvent(t, sim).(*taskDelivery).run
			} else {
				select {
				case <-pending:
				case <-time.After(5 * time.Second):
					t.Fatal("primary never received the request")
				}
			}
			path := a.EditorGroup.ActiveFilePath()
			const paste = "1); bar(x"
			a.EditorGroup.Editor.ExecCommand(&undo.PasteCommand{Line: 0, Col: 2, Text: paste})
			moveCursor(a, 0, 2+len(paste))
			a.NotifyLSPChange(path, "go", a.editorBuffer().Lines)
			a.CheckSignatureHelpTrigger()
			if deliver == nil {
				a.NotifyLSPSave(path, "go", a.editorBuffer().Lines)
				deliver = syncFailureEvent(t, sim).(*taskDelivery).run
				if got := requests(); got != "held s( 0:2\n" {
					t.Errorf("requested a signature at an obsolete position: %q", got)
				}
			}
			deliver()
			if a.EditorGroup.SignatureHelp != nil {
				t.Fatal("showed the previous call's signature after paste")
			}
		})
	}
}
