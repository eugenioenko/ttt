package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

const formatterTimeout = 5 * time.Second

// Past this, whole lines are replaced instead of characters.
const minimalEditsTimeout = 200 * time.Millisecond

func (a *App) RunExternalFormatter() {
	if !a.EditorGroup.IsEditorActive() {
		return
	}
	path := a.EditorGroup.ActiveFilePath()
	cmd := a.formatterForFile(path)
	if cmd == "" {
		ext := strings.TrimPrefix(filepath.Ext(path), ".")
		a.StatusWarn(i18n.Format("status.noFormatterConfiguredForFiles", i18n.Args{"ext": ext}))
		return
	}
	if err := a.applyExternalFormatter(cmd, path); err != nil {
		a.StatusWarn(i18n.Format("status.format", i18n.Args{"error": formatterErrorMessage(err)}))
	}
}

func (a *App) FormatExternalOnSave(path string) bool {
	cmd := a.formatterForFile(path)
	if cmd == "" {
		return false
	}
	if err := a.applyExternalFormatter(cmd, path); err != nil {
		a.StatusWarn(i18n.Format("status.formatOnSave", i18n.Args{"error": formatterErrorMessage(err)}))
		// A timeout must continue saving, not start another formatter through LSP.
		return errors.Is(err, context.DeadlineExceeded)
	}
	return true
}

func formatterErrorMessage(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.Format("formatter.timeout", i18n.Args{"seconds": int(formatterTimeout / time.Second)})
	}
	return err.Error()
}

func (a *App) formatterForFile(path string) string {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	return a.Settings.FormatterForExt(ext)
}

func (a *App) applyExternalFormatter(cmdStr, filePath string) error {
	editor := a.EditorGroup.Editor
	if editor == nil {
		return nil
	}

	original := strings.Join(editor.Buf.Lines, "\n")

	parts := strings.Fields(cmdStr)
	args := parts[:0]
	for _, part := range parts {
		part = strings.ReplaceAll(part, "{file}", filePath)
		if part != "" {
			args = append(args, part)
		}
	}
	if len(args) == 0 {
		return fmt.Errorf("empty formatter command")
	}

	ctx, cancel := context.WithTimeout(context.Background(), formatterTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	configureFormatterProcess(cmd)
	// Detached descendants must not keep the output pipes open indefinitely.
	cmd.WaitDelay = 100 * time.Millisecond
	input := original
	if editor.Buf.UTF8BOM {
		input = buffer.UTF8ByteOrderMark + input
	}
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}

	formatted := stdout.String()
	// Without BOM metadata, an existing leading U+FEFF is editable text.
	if editor.Buf.UTF8BOM || !strings.HasPrefix(original, buffer.UTF8ByteOrderMark) {
		formatted = strings.TrimPrefix(formatted, buffer.UTF8ByteOrderMark)
	}
	formatted = strings.ReplaceAll(formatted, "\r\n", "\n")
	if formatted == original {
		return nil
	}
	if formatted == "" {
		return errors.New(i18n.Text("formatter.emptyOutput"))
	}
	comparison := original
	if editor.Buf.ShowTrailingNewline {
		formatted = strings.TrimSuffix(formatted, "\n")
		comparison = strings.TrimSuffix(comparison, "\n")
	} else if editor.Buf.InsertFinalNewline {
		// Save adds a newline only when the buffer has no trailing empty line.
		// Keep multiple newlines intact so their blank lines survive saving.
		if !strings.HasSuffix(formatted, "\n\n") {
			formatted = strings.TrimSuffix(formatted, "\n")
		}
		if !strings.HasSuffix(comparison, "\n\n") {
			comparison = strings.TrimSuffix(comparison, "\n")
		}
	}
	if formatted == comparison {
		return nil
	}
	if formatted == "" {
		return errors.New(i18n.Text("formatter.emptyOutput"))
	}

	ctx, cancel = context.WithTimeout(context.Background(), minimalEditsTimeout)
	defer cancel()
	a.applyFormattingEdits(minimalEdits(ctx, lsp.Position{}, original, formatted))
	return nil
}

func (a *App) applyFormattingEdits(edits []lsp.TextEdit) {
	editor := a.EditorGroup.Editor
	a.EditorGroup.CollapseMultiCursor()
	line, top := editor.Cursor.Line, editor.Viewport.TopLine
	editor.DeferFolds(func() { a.applyRuneTextEdits(edits, nil) })
	if top > 0 {
		editor.Viewport.TopLine = max(0, top+editor.Cursor.Line-line)
	}
}

// minimalEdits reduces a formatted text starting at pos to small edits, so that
// the cursor moves with the code around it. Lines are compared first, then the
// characters of the changed lines.
func minimalEdits(ctx context.Context, pos lsp.Position, original, formatted string) []lsp.TextEdit {
	var edits []lsp.TextEdit
	add := func(before, removed, added string) {
		start := textEnd(pos, before)
		pos = textEnd(start, removed)
		edits = append(edits, lsp.TextEdit{Range: lsp.Range{Start: start, End: pos}, NewText: added})
	}
	oldLines, newLines := strings.SplitAfter(original, "\n"), strings.SplitAfter(formatted, "\n")
	changes, err := diff.ChangesContext(ctx, oldLines, newLines)
	if err != nil {
		add("", original, formatted)
		return edits
	}
	line := 0
	for _, c := range changes {
		before := strings.Join(oldLines[line:c.OldStart], "")
		removed, added := strings.Join(oldLines[c.OldStart:c.OldEnd], ""), strings.Join(newLines[c.NewStart:c.NewEnd], "")
		line = c.OldEnd
		oldChars, newChars := strings.Split(removed, ""), strings.Split(added, "")
		inner, err := diff.ChangesContext(ctx, oldChars, newChars)
		if err != nil {
			add(before, removed, added)
			continue
		}
		char := 0
		for _, i := range inner {
			add(before+strings.Join(oldChars[char:i.OldStart], ""), strings.Join(oldChars[i.OldStart:i.OldEnd], ""), strings.Join(newChars[i.NewStart:i.NewEnd], ""))
			before, char = "", i.OldEnd
		}
		pos = textEnd(pos, before+strings.Join(oldChars[char:], ""))
	}
	return edits
}

func textEnd(pos lsp.Position, text string) lsp.Position {
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		pos.Line += strings.Count(text, "\n")
		pos.Character = 0
		text = text[i+1:]
	}
	pos.Character += utf8.RuneCountInString(text)
	return pos
}
