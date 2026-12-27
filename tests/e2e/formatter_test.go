package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
)

func TestFormatterShortcuts(t *testing.T) {
	h := newTestHarness(t, 80, 24)
	defer h.stop()
	h.openFile(filepath.Join(h.dir, "alpha.txt"))
	var invoked string
	for _, id := range []string{"editor.formatExternal", "editor.formatDocument"} {
		cmd, ok := h.app.Reg.Get(id)
		if !ok {
			t.Fatalf("missing command %s", id)
		}
		cmd.Handler = func() { invoked = id }
		h.app.Reg.Register(cmd)
	}
	for _, tc := range []struct {
		key     rune
		command string
	}{
		{'f', "editor.formatExternal"},
		{'e', "editor.formatDocument"},
	} {
		invoked = ""
		h.pressKey(tcell.KeyCtrlL, tcell.ModCtrl)
		h.pressRune(tc.key)
		if invoked != tc.command {
			t.Errorf("Ctrl+L %c invoked %q, want %q", tc.key, invoked, tc.command)
		}
	}
}

func TestExternalFormatterGofmt(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not available")
	}

	h := newTestHarness(t, 80, 24)

	unformatted := "package main\n\nimport (\n\"fmt\"\n)\n\nfunc    main()    {\nfmt.Println(   \"hello\"   )\n}"
	requireNoError(t, os.WriteFile(filepath.Join(h.dir, "test.go"), []byte(unformatted), 0644))
	h.app.Settings.Formatters = map[string]string{"go": "gofmt"}
	h.openFile(filepath.Join(h.dir, "test.go"))
	h.redraw()

	h.exec("editor.formatExternal")

	lines := h.app.EditorGroup.Editor.Buf.Lines
	content := strings.Join(lines, "\n")

	if strings.Contains(content, "func    main()") {
		t.Error("expected gofmt to fix spacing in func declaration")
	}
	if !strings.Contains(content, "func main() {") {
		t.Errorf("expected formatted func signature, got: %s", content)
	}
	if !strings.Contains(content, "\t\"fmt\"") {
		t.Errorf("expected gofmt to add tab indentation to import, got: %s", content)
	}
	if !strings.Contains(content, "\tfmt.Println(\"hello\")") {
		t.Errorf("expected gofmt to fix Println spacing, got: %s", content)
	}
}

func TestExternalFormatterNoConfig(t *testing.T) {
	h := newTestHarness(t, 80, 24)

	requireNoError(t, os.WriteFile(filepath.Join(h.dir, "test.txt"), []byte("hello world"), 0644))
	h.openFile(filepath.Join(h.dir, "test.txt"))
	h.redraw()

	h.exec("editor.formatExternal")

	screen := h.screenText()
	if !strings.Contains(screen, "No formatter configured") {
		t.Error("expected 'No formatter configured' status message")
	}
}

func TestExternalFormatterOnSavePriority(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not available")
	}

	h := newTestHarness(t, 80, 24)

	unformatted := "package main\n\nfunc    main()    {\n}"
	requireNoError(t, os.WriteFile(filepath.Join(h.dir, "test.go"), []byte(unformatted), 0644))
	h.app.Settings.Formatters = map[string]string{"go": "gofmt"}
	h.app.Settings.Editor.FormatOnSave = true
	h.openFile(filepath.Join(h.dir, "test.go"))
	h.redraw()

	h.exec("file.save")

	lines := h.app.EditorGroup.Editor.Buf.Lines
	content := strings.Join(lines, "\n")
	if !strings.Contains(content, "func main() {") {
		t.Errorf("expected format on save to run gofmt, got: %s", content)
	}
}

func TestSaveWithoutFormattingSkipsExternalFormatter(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not available")
	}

	h := newTestHarness(t, 80, 24)
	defer h.stop()

	path := filepath.Join(h.dir, "test.go")
	requireNoError(t, os.WriteFile(path, []byte("package main\n\nfunc    main()    {\n}\n"), 0644))
	h.app.Settings.Formatters = map[string]string{"go": "gofmt"}
	h.app.Settings.Editor.FormatOnSave = true
	h.openFile(path)
	h.typeText("// note ")

	modifyOnDisk(t, path, "changed by another tool\n")
	h.exec("file.saveWithoutFormatting")
	h.assertContains("modified on disk")
	if got := readFile(t, path); got != "changed by another tool\n" {
		t.Fatalf("saved before the overwrite was confirmed: %q", got)
	}

	h.pressKey(tcell.KeyEnter, tcell.ModNone)
	want := "// note package main\n\nfunc    main()    {\n}\n"
	if got := readFile(t, path); got != want || h.app.EditorGroup.IsDirty() {
		t.Fatalf("saved %q, dirty=%v, want %q", got, h.app.EditorGroup.IsDirty(), want)
	}
}
