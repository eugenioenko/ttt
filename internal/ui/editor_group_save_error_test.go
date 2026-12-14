package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/core/buffer"
	"github.com/eugenioenko/ttt/internal/i18n"
)

func TestSaveErrorTextTranslatesRecoveryAndReplacement(t *testing.T) {
	t.Cleanup(func() { i18n.SetCatalog(nil) })
	catalog, err := i18n.ParseCatalog([]byte(`{
		"editorGroup.saveRecoveryKept": "El contenido anterior está en {path}: {error}",
		"editorGroup.saveTargetReplaced": "{path} fue reemplazado al guardar"
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	i18n.SetCatalog(catalog)

	recovery := fmt.Errorf("write: %w", &buffer.RecoveryError{Path: "/d/.f.ttt-recovery-1", Err: os.ErrPermission})
	if got, want := saveErrorText(recovery), "El contenido anterior está en /d/.f.ttt-recovery-1: permission denied"; got != want {
		t.Errorf("recovery text = %q, want %q", got, want)
	}
	if got, want := saveErrorText(&buffer.ReplacedError{Path: "/d/f.txt"}), "/d/f.txt fue reemplazado al guardar"; got != want {
		t.Errorf("replaced text = %q, want %q", got, want)
	}
	if got := saveErrorText(os.ErrNotExist); got != os.ErrNotExist.Error() {
		t.Errorf("other errors keep their own text, got %q", got)
	}
}

func TestSaveErrorTextInEnglish(t *testing.T) {
	err := &buffer.RecoveryError{Path: "/d/.f.ttt-recovery-1", Err: os.ErrPermission}
	if got := saveErrorText(err); got != err.Error() {
		t.Errorf("English recovery text = %q, want %q", got, err.Error())
	}
	replaced := &buffer.ReplacedError{Path: "/d/f.txt"}
	if got := saveErrorText(replaced); got != replaced.Error() {
		t.Errorf("English replaced text = %q, want %q", got, replaced.Error())
	}
}

func TestFormatSaveFailureReservesReasonWithinCap(t *testing.T) {
	t.Cleanup(func() { i18n.SetCatalog(nil) })
	catalog, err := i18n.ParseCatalog([]byte(`{
		"editorGroup.failedToSave": "Failed to save {filePath}: {error}",
		"editorGroup.saveRecoveryKept": "{error} (the previous contents are saved in {path})",
		"editorGroup.saveTargetReplaced": "{path} was replaced while saving"
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	i18n.SetCatalog(catalog)

	longPath := "/" + strings.Repeat("a", 600) + ".txt"
	recovery := &buffer.RecoveryError{Path: "/rec/" + strings.Repeat("r", 600), Err: os.ErrPermission}
	format := func(path, reason string) string {
		return i18n.Format("editorGroup.failedToSave", i18n.Args{"filePath": path, "error": reason})
	}
	msg := formatSaveFailure(longPath, recovery, format)
	if n := len([]rune(msg)); n > maxEditorErrorRunes {
		t.Fatalf("formatted failure = %d runes, want cap %d: %q", n, maxEditorErrorRunes, msg)
	}
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("failure reason lost behind the long path: %q", msg)
	}
	if !strings.Contains(msg, "previous contents are saved in") {
		t.Fatalf("recovery notice lost behind the long path: %q", msg)
	}

	msg = formatSaveFailure(longPath, fmt.Errorf("disk full"), format)
	if !strings.Contains(msg, "disk full") {
		t.Fatalf("plain failure reason lost behind the long path: %q", msg)
	}
}

func TestFormatSaveFailureLongPathInsideReason(t *testing.T) {
	t.Cleanup(func() { i18n.SetCatalog(nil) })
	catalog, err := i18n.ParseCatalog([]byte(`{
		"editorGroup.failedToSave": "Failed to save {filePath}: {error}",
		"editorGroup.saveRecoveryKept": "{error} (the previous contents are saved in {path})",
		"editorGroup.saveTargetReplaced": "{path} was replaced while saving"
	}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	i18n.SetCatalog(catalog)
	format := func(path, reason string) string {
		return i18n.Format("editorGroup.failedToSave", i18n.Args{"filePath": path, "error": reason})
	}

	longPath := "/" + strings.Repeat("a", 600) + ".txt"
	pathErr := &os.PathError{Op: "open", Path: longPath, Err: os.ErrPermission}
	msg := formatSaveFailure(longPath, pathErr, format)
	if n := len([]rune(msg)); n > maxEditorErrorRunes {
		t.Fatalf("formatted failure = %d runes, want cap %d: %q", n, maxEditorErrorRunes, msg)
	}
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("PathError reason lost behind its long path: %q", msg)
	}

	recovery := &buffer.RecoveryError{Path: "/rec/" + strings.Repeat("r", 600), Err: pathErr}
	msg = formatSaveFailure(longPath, recovery, format)
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("recovery PathError reason lost: %q", msg)
	}
	if !strings.Contains(msg, "previous contents are saved in") {
		t.Fatalf("recovery notice lost: %q", msg)
	}

	// A path made of many short tokens (spaces) defeats token-wise
	// bounding; the path field itself must be bounded before formatting.
	spacedPath := "/" + strings.Repeat("word ", 160) + "file.txt"
	spacedErr := &os.PathError{Op: "open", Path: spacedPath, Err: os.ErrPermission}
	msg = formatSaveFailure(spacedPath, spacedErr, format)
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("spaced-path reason lost: %q", msg)
	}
	msg = formatSaveFailure(spacedPath, &buffer.RecoveryError{Path: spacedPath, Err: spacedErr}, format)
	if !strings.Contains(msg, "permission denied") || !strings.Contains(msg, "previous contents are saved in") {
		t.Fatalf("spaced-path recovery details lost: %q", msg)
	}

	// A long containing directory must not elide the generated recovery
	// filename: the notice has to identify the file holding the
	// previous contents.
	recoveryPath := "/" + strings.Repeat("d", 120) + "/.file.txt.ttt-recovery-123456789"
	msg = saveErrorText(&buffer.RecoveryError{Path: recoveryPath, Err: os.ErrPermission})
	if !strings.Contains(msg, ".file.txt.ttt-recovery-123456789") {
		t.Fatalf("recovery filename elided from notice: %q", msg)
	}
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("recovery reason lost: %q", msg)
	}
	// Through formatSaveFailure too: its token bounding must not eat the
	// filename's last rune (path plus the template's closing paren).
	msg = formatSaveFailure("/"+strings.Repeat("d", 120)+"/file.txt",
		&buffer.RecoveryError{Path: recoveryPath, Err: os.ErrPermission}, format)
	if !strings.Contains(msg, ".file.txt.ttt-recovery-123456789") {
		t.Fatalf("recovery filename lost through formatSaveFailure: %q", msg)
	}
	if !strings.Contains(msg, "permission denied") {
		t.Fatalf("recovery reason lost through formatSaveFailure: %q", msg)
	}
	if n := len([]rune(msg)); n > maxEditorErrorRunes {
		t.Fatalf("formatted failure = %d runes, want cap %d: %q", n, maxEditorErrorRunes, msg)
	}
}
