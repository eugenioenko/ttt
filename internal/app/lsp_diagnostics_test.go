package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
	"github.com/eugenioenko/ttt/v2/internal/ui"
)

func TestWorkspaceDiagnosticColumns(t *testing.T) {
	for _, mode := range []string{"push", "pull"} {
		t.Run(mode, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(a.CloseTasks)
			path := filepath.Join(t.TempDir(), "other.go")
			var work, deliver func()
			a.tasks.post = func(f func()) error { deliver = f; return nil }
			a.workspaceDiags = workspaceDiagnostics{
				pending: make(map[lspDiagKey]*DiagnosticsResult),
				task:    NewTask[[]ui.DiagnosticUpdate](a, asynctask.TaskOptions{Run: func(f func()) { work = f }}),
			}
			diags := []lsp.Diagnostic{{Range: utf16Edit(1, 5, 11, "").Range, Message: "example"}}
			if mode == "pull" {
				setTestLSPDocument(a, path, "go", &lspDocument{version: 3})
				key := a.lspDocs.target(path, "go").pullKey()
				a.pulls.set("go", key, pulledDiagnostics{replace: true, diags: diags})
			} else {
				a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: path, Diagnostics: diags})
			}
			if work == nil || len(a.Problems.Items) != 0 {
				t.Fatal("unopened file diagnostics were not deferred")
			}
			// Only the worker sees the text that produced the diagnostic.
			requireNoError(t, os.WriteFile(path, []byte("package a\r\n😀😀 target\r\n"), 0600))
			work()
			requireNoError(t, os.Remove(path))
			deliver()
			if got := a.Problems.Items; len(got) != 1 || got[0].Line != 1 || got[0].Col != 3 {
				t.Fatalf("problems = %+v, want 1:3", got)
			}
			requireNoError(t, os.WriteFile(path, []byte("package a\r\n😀😀 target\r\n"), 0600))
			item := a.Problems.Items[0]
			a.Problems.OnNavigate(item.File, item.Line, item.Col)
			if line, col := a.EditorGroup.ActiveCursor(); line != 1 || col != 3 {
				t.Fatalf("problem opened at %d:%d, want 1:3", line, col)
			}
			if got := a.EditorGroup.Editor.Diagnostics; len(got) != 1 || got[0].StartCol != 3 || got[0].EndCol != 9 {
				t.Fatalf("opened diagnostics = %+v, want columns 3..9", got)
			}
		})
	}
}

func TestWorkspaceDiagnosticsSupersededBeforeDelivery(t *testing.T) {
	for _, action := range []string{"clear", "replace", "open", "close", "restart", "edit"} {
		t.Run(action, func(t *testing.T) {
			a := buildTestApp(t, config.DefaultSettings())
			t.Cleanup(a.CloseTasks)
			drain := queueTaskDelivery(t, a)
			path := filepath.Join(t.TempDir(), "other.go")
			report := &DiagnosticsResult{Server: "go", Path: path, Diagnostics: []lsp.Diagnostic{{Message: "stale"}}}
			if action == "edit" {
				setTestLSPDocument(a, path, "go", &lspDocument{version: 3})
				key := a.lspDocs.target(path, "go").pullKey()
				a.pulls.set("go", key, pulledDiagnostics{replace: true, diags: report.Diagnostics})
			} else {
				a.applyLSPDiagnostics(report)
			}
			switch action {
			case "clear":
				a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: path})
			case "replace":
				a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: path, Diagnostics: []lsp.Diagnostic{{Message: "current"}}})
			case "open":
				setTestLSPDocument(a, path, "go", &lspDocument{version: 1})
			case "close":
				a.NotifyLSPClose(path, "go")
			case "restart":
				a.lspDocs.beginRestart("go", false)
			case "edit":
				a.lspDocs.target(path, "go").doc.version++
			}
			drain()
			got := a.Problems.Items
			if action == "replace" {
				if len(got) != 1 || got[0].Message != "current" {
					t.Fatalf("lost replacement: %+v", got)
				}
			} else if len(got) != 0 {
				t.Fatalf("published stale diagnostics: %+v", got)
			}
		})
	}
}

func TestWorkspaceDiagnosticsBatchUpdates(t *testing.T) {
	a := buildTestApp(t, config.DefaultSettings())
	t.Cleanup(a.CloseTasks)
	drain := queueTaskDelivery(t, a)
	dir := t.TempDir()
	refreshes := 0
	a.EditorGroup.OnDiagnosticsChanged = func() { refreshes++; a.refreshProblems() }
	for _, file := range []string{"a.go", "b.go", "c.go"} {
		a.applyLSPDiagnostics(&DiagnosticsResult{Server: "go", Path: filepath.Join(dir, file), Diagnostics: []lsp.Diagnostic{{Message: file}}})
	}
	drain()
	if len(a.Problems.Items) != 3 || refreshes != 2 {
		t.Fatalf("got %d problems in %d refreshes, want first report then one batch", len(a.Problems.Items), refreshes)
	}
}

func TestWorkspaceDiagnosticsOpenBeforeDelivery(t *testing.T) {
	for _, tc := range []string{"current", "another root", "old version"} {
		t.Run(tc, func(t *testing.T) {
			a, active, _ := fakeRestartApp(t)
			t.Cleanup(a.CloseTasks)
			a.NotifyLSPOpen(active, "go", a.EditorGroup.ActiveBuffer().Lines)
			waitDocumentSent(t, a, active)
			root := a.lspDocs.target(active, "go").root
			path := filepath.Join(filepath.Dir(active), "other.go")
			requireNoError(t, os.WriteFile(path, []byte("package a\n// 😀😀 target\n"), 0600))
			report := &DiagnosticsResult{Server: "go", Path: path, Root: root,
				Diagnostics: []lsp.Diagnostic{{Range: utf16Edit(1, 8, 14, "").Range, Message: "example"}}}
			switch tc {
			case "current":
				report.client = a.LspManager.ReadyClient("go", root)
			case "another root":
				report.Root = t.TempDir()
			case "old version":
				version := 0
				report.Version = &version
			}
			drain := queueTaskDelivery(t, a)
			a.applyLSPDiagnostics(report)
			a.EditorGroup.OnFileOpen = a.NotifyLSPOpen
			requireNoError(t, a.EditorGroup.OpenFile(path))
			waitDocumentSent(t, a, path)
			drain()
			got := a.EditorGroup.Editor.Diagnostics
			if tc == "current" {
				if len(got) != 1 || got[0].StartCol != 6 || len(a.Problems.Items) != 1 {
					t.Fatalf("lost workspace diagnostic on open: %+v", got)
				}
			} else if len(got) != 0 || len(a.Problems.Items) != 0 {
				t.Fatalf("applied stale diagnostics on open: %+v", got)
			}
		})
	}
}
