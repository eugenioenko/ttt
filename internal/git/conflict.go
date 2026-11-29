package git

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/eugenioenko/ttt/internal/scm"
)

func (r repository) ReadConflict(ctx context.Context, path string) (scm.ConflictInputs, error) {
	entries, inputs, err := r.conflictEntries(ctx, path)
	if err != nil {
		return scm.ConflictInputs{}, err
	}
	sides := [...]*scm.FileContent{nil, &inputs.Base, &inputs.Current, &inputs.Incoming}
	for _, entry := range entries {
		// Read the immutable object: the index can change between these reads.
		content, err := showString(ctx, r.root, entry.Object)
		if err != nil {
			return scm.ConflictInputs{}, err
		}
		if strings.IndexByte(content, 0) >= 0 || !utf8.ValidString(content) {
			return scm.ConflictInputs{}, errors.ErrUnsupported
		}
		*sides[entry.Stage] = scm.FileContent{Exists: true, Content: content}
	}
	return inputs, nil
}

func (r repository) ConflictIdentity(ctx context.Context, path string) (string, error) {
	_, inputs, err := r.conflictEntries(ctx, path)
	return inputs.Identity, err
}

func (r repository) conflictEntries(ctx context.Context, path string) ([]IndexEntry, scm.ConflictInputs, error) {
	entries, err := IndexEntriesContext(ctx, r.root, path)
	if err != nil {
		return nil, scm.ConflictInputs{}, err
	}
	width, err := r.conflictMarkerSize(ctx, path)
	if err != nil {
		return nil, scm.ConflictInputs{}, err
	}
	inputs := scm.ConflictInputs{MarkerSize: width, Identity: strconv.Itoa(width) + ":"}
	var stages [4]bool
	for _, entry := range entries {
		if entry.Stage < 1 || entry.Stage > 3 || (entry.Mode != "100644" && entry.Mode != "100755") {
			return nil, scm.ConflictInputs{}, errors.ErrUnsupported
		}
		stages[entry.Stage] = true
		inputs.Identity += string(rune('0'+entry.Stage)) + ":" + entry.Mode + ":" + entry.Object + ";"
	}
	if !stages[2] || !stages[3] {
		return nil, scm.ConflictInputs{}, errors.ErrUnsupported
	}
	return entries, inputs, nil
}

func (r repository) conflictMarkerSize(ctx context.Context, path string) (int, error) {
	out, err := gitCommandContext(ctx, "-C", r.root, "check-attr", "-z", "merge", "conflict-marker-size", "--", path).Output()
	if err != nil {
		return 0, err
	}
	attrs := strings.Split(string(out), "\x00")
	if len(attrs) != 7 {
		return 0, errors.ErrUnsupported
	}
	driver := attrs[2]
	if driver == "unspecified" {
		out, err = gitCommandContext(ctx, "-C", r.root, "config", "--get", "merge.default").Output()
		var exit *exec.ExitError
		if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
			return 0, err
		}
		driver = strings.TrimSpace(string(out))
	}
	switch driver {
	case "", "set", "text":
	default:
		return 0, errors.ErrUnsupported
	}
	width, err := strconv.Atoi(attrs[5])
	if err != nil || width < 1 {
		width = 7
	}
	return width, nil
}

// Only inspect the unmerged paths in the selection. Grouping by marker width
// keeps Stage All from starting two Git processes per conflicted file.
func FirstMarkedConflict(ctx context.Context, dir string, paths []string) (string, error) {
	if len(paths) == 0 {
		return "", nil
	}
	args := append([]string{"-C", dir, "--literal-pathspecs", "check-attr", "-z", "conflict-marker-size", "--"}, paths...)
	out, err := gitCommandContext(ctx, args...).Output()
	if err != nil {
		return "", err
	}
	attrs := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(attrs) != 3*len(paths) {
		return "", errors.ErrUnsupported
	}
	byWidth := map[int][]string{}
	for i := 0; i < len(attrs); i += 3 {
		width, err := strconv.Atoi(attrs[i+2])
		if err != nil || width <= 0 {
			width = 7
		}
		byWidth[width] = append(byWidth[width], attrs[i])
	}
	for width, files := range byWidth {
		n := fmt.Sprintf("{%d}", width)
		pattern := "^(<" + n + "|>" + n + "|[|]" + n + ")( |\r?$)|^=" + n + "\r?$"
		args := append([]string{"-C", dir, "--literal-pathspecs", "grep", "--no-textconv", "--full-name", "-I", "-l", "-z", "-E", "-e", pattern, "--"}, files...)
		out, err := gitCommandContext(ctx, args...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			continue
		}
		if err != nil {
			return "", err
		}
		path, _, _ := strings.Cut(string(out), "\x00")
		return path, nil
	}
	return "", nil
}
