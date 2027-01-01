package buffer

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/filewrite"
)

const UTF8ByteOrderMark = "\ufeff"

// LoadFile loads a file into the buffer, replacing its contents.
func (b *Buffer) LoadFile(filename string) error {
	f, err := os.Open(filename)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Any file that appears here later is an external change.
			b.diskInfoSet = true
		}
		return err
	}
	defer func() { _ = f.Close() }()

	info, statErr := f.Stat()
	var sb strings.Builder
	if statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
		sb.Grow(int(info.Size()))
	}
	if _, err := io.Copy(&sb, f); err != nil {
		return err
	}
	b.SetText(sb.String())
	if statErr == nil {
		b.recordDiskInfo(info)
	}
	return nil
}

// SetText replaces the buffer's contents with text, as loading a file with
// that content would, and leaves the buffer clean.
func (b *Buffer) SetText(text string) {
	text, b.UTF8BOM = strings.CutPrefix(text, UTF8ByteOrderMark)
	b.LineEnding = detectLineEnding(text)
	lines := SplitLines(text)
	if len(lines) == 0 {
		lines = []string{""}
	}
	if b.ShowTrailingNewline && (strings.HasSuffix(text, "\n") || lines[len(lines)-1] != "") {
		lines = append(lines, "")
	}
	b.SetLines(lines)
	b.Dirty = false
	b.savedLineEnding = b.LineEnding
}

// SplitLines splits like bufio.ScanLines, with every line a substring of
// text instead of its own allocation.
func SplitLines(text string) []string {
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for text != "" {
		line, rest, found := strings.Cut(text, "\n")
		lines = append(lines, strings.TrimSuffix(line, "\r"))
		if !found {
			break
		}
		text = rest
	}
	return lines
}

// detectLineEnding checks the first 64KB of a file's contents for its line ending.
// Returns "\r\n" if CRLF is found, "\n" otherwise.
func detectLineEnding(text string) string {
	if strings.Contains(text[:min(len(text), 64*1024)], "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// recordDiskInfo stores the file's modification time and size so a later save
// can detect whether the file changed on disk in the meantime.
func (b *Buffer) recordDiskInfo(info os.FileInfo) {
	b.diskModTime = info.ModTime()
	b.diskSize = info.Size()
	b.diskInfoSet = true
	b.ReadOnlyOnDisk = info.Mode().Perm()&0222 == 0
}

// DiskChanged reports whether the file on disk has been modified since the
// buffer last loaded or saved it. It returns false when there is no recorded
// disk state (a buffer never loaded from a path) or when stat fails. Callers
// that need to distinguish missing files from other stat errors must check
// those separately. Saving a missing file recreates it without a conflict.
func (b *Buffer) DiskChanged(filename string) bool {
	if !b.diskInfoSet {
		return false
	}
	info, err := os.Stat(filename)
	if err != nil {
		return false
	}
	return !info.ModTime().Equal(b.diskModTime) || info.Size() != b.diskSize
}

// DiskSize returns the size of the file on disk when it was last loaded or saved,
// or 0 when the buffer has no recorded disk state.
func (b *Buffer) DiskSize() int64 { return b.diskSize }

// SaveFile writes the buffer contents to a file atomically: it writes to a
// temporary file in the same directory, fsyncs it, then renames it over the
// target. This guarantees the file on disk is always either the complete old
// or complete new content, never a truncated partial write. The target's
// permissions, owner and group are preserved; symlinks are followed so the
// link is kept intact. When the owner or group can't be given to a new file,
// or the target has other hard links a rename would split it from, the target
// is overwritten in place instead (see writeInPlace). A hard-linked target that
// can't be opened for reading and writing is still replaced, as overwriting a
// read-only file has to.
func (b *Buffer) SaveFile(filename string) error {
	return b.SaveLines(filename, b.CleanedLines())
}

// SaveLines writes the supplied lines verbatim without save cleanups and records a successful write as the buffer's new disk state.
func (b *Buffer) SaveLines(filename string, lines []string) error {
	// Resolve symlinks so we write through to the real file rather than
	// replacing the link itself with a regular file on rename.
	target := filename
	if resolved, err := filepath.EvalSymlinks(filename); err == nil {
		target = resolved
	}

	mode := os.FileMode(0644)
	orig, statErr := os.Stat(target)
	if statErr == nil {
		mode = orig.Mode().Perm()
	}

	staged, err := filewrite.Stage(target, 0o600, func(tmp *os.File) error {
		w := bufio.NewWriter(tmp)
		if err := b.writeLines(w, lines); err != nil {
			return err
		}
		return w.Flush()
	})
	if err != nil {
		return err
	}
	defer staged.Discard()
	tmp := staged.File
	// Once keepOwner hands the file to the target's owner, they can replace
	// the temporary path, so metadata changes go through the descriptor, never the path.
	// The mode is applied only after the group is right, so the temp file never
	// lets the saver's own group read it.
	var linked *os.File
	if statErr == nil && hardLinked(orig) {
		linked = openHardLinked(target, orig)
	}
	if linked != nil {
		defer func() { _ = linked.Close() }()
	}
	inPlace := linked != nil || (statErr == nil && keepOwner(tmp, orig) != nil)
	if !inPlace {
		if err := tmp.Chmod(mode); err != nil {
			return err
		}
	}
	replace := os.Rename
	if inPlace {
		replace = func(from, to string) error {
			write := func() error { return writeInPlace(to, from) }
			if linked != nil {
				write = func() error { return overwrite(linked, to, from) }
			}
			if err := write(); err != nil {
				return err
			}
			_ = os.Remove(from)
			return nil
		}
	}
	if err := staged.Commit(replace); err != nil {
		return err
	}

	b.Dirty = false
	b.savedLineEnding = b.LineEnding
	if info, err := os.Stat(target); err == nil {
		b.recordDiskInfo(info)
	}
	return nil
}

// writeInPlace overwrites target with the contents of src without replacing the
// file, so its owner and group stay. A recovery copy of target's old contents is
// made first and kept if the overwrite fails partway.
func writeInPlace(target, src string) error {
	out, err := os.OpenFile(target, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return overwrite(out, target, src)
}

// openHardLinked opens name for an in-place save when it is still orig, the
// regular file with other hard links that the save examined, and returns nil
// otherwise. The identity and link count are read from the descriptor the save
// then writes through, and a symlink at name is refused, so swapping the path
// cannot redirect the write to another file.
func openHardLinked(name string, orig os.FileInfo) *os.File {
	f, err := os.OpenFile(name, os.O_RDWR|openNoFollow, 0)
	if err != nil {
		return nil
	}
	if info, err := f.Stat(); err != nil || !os.SameFile(info, orig) || !info.Mode().IsRegular() || !hardLinked(info) {
		_ = f.Close()
		return nil
	}
	return f
}

// overwrite replaces the contents of out, the open file at target, with those
// of src, and closes out.
func overwrite(out *os.File, target, src string) error {
	in, err := os.Open(src)
	if err != nil {
		_ = out.Close()
		return err
	}
	defer func() { _ = in.Close() }()
	recovery, err := copyToTemp(out, filepath.Dir(target), "."+filepath.Base(target)+".ttt-recovery-*")
	if err != nil {
		_ = out.Close()
		return err
	}
	if err := checkSameFile(out, target); err != nil {
		_ = out.Close()
		_ = os.Remove(recovery)
		return err
	}
	err = out.Truncate(0)
	if err == nil {
		_, err = out.Seek(0, io.SeekStart)
	}
	if err == nil {
		_, err = io.Copy(out, in)
	}
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return &RecoveryError{Path: recovery, Err: err}
	}
	_ = os.Remove(recovery)
	return nil
}

// RecoveryError is returned when an in-place save fails after the previous
// contents of the file were copied to Path.
type RecoveryError struct {
	Path string
	Err  error
}

func (e *RecoveryError) Error() string {
	return fmt.Sprintf("%v (the previous contents are saved in %s)", e.Err, e.Path)
}

func (e *RecoveryError) Unwrap() error { return e.Err }

// ReplacedError is returned when another file replaced Path while it was being
// saved in place, so nothing was written.
type ReplacedError struct {
	Path string
}

func (e *ReplacedError) Error() string {
	return fmt.Sprintf("%s was replaced while saving", e.Path)
}

func copyToTemp(in *os.File, dir, pattern string) (string, error) {
	out, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

func checkSameFile(f *os.File, name string) error {
	open, err := f.Stat()
	if err != nil {
		return err
	}
	cur, err := os.Stat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(open, cur) {
		return &ReplacedError{Path: name}
	}
	return nil
}

// CleanedLines returns a copy of Lines with the save-time cleanups applied.
// It never mutates the buffer — callers apply it through an undo command.
func (b *Buffer) CleanedLines() []string {
	lines := make([]string, len(b.Lines))
	copy(lines, b.Lines)

	if b.TrimTrailingWhitespace {
		for i, line := range lines {
			lines[i] = strings.TrimRight(line, " \t")
		}
	}
	if b.InsertFinalNewline && (len(lines) == 0 || lines[len(lines)-1] != "") {
		lines = append(lines, "")
	}
	if !b.InsertFinalNewline && b.ShowTrailingNewline && len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (b *Buffer) writeLines(w io.Writer, lines []string) error {
	if b.UTF8BOM {
		if _, err := io.WriteString(w, UTF8ByteOrderMark); err != nil {
			return err
		}
	}
	eol := effectiveLineEnding(b.LineEnding)
	for i, line := range lines {
		if _, err := io.WriteString(w, line); err != nil {
			return err
		}
		if i < len(lines)-1 {
			if _, err := io.WriteString(w, eol); err != nil {
				return err
			}
		}
	}
	return nil
}
