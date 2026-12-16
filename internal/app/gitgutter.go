package app

import (
	"context"
	"errors"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/core/diff"
	"github.com/eugenioenko/ttt/v2/internal/i18n"
)

const gitGutterDelay = 500 * time.Millisecond

type gitGutterResult struct {
	Path    string
	Changes []diff.LineChangeKind
	DiffOn  bool
	Diff    []diff.DiffLine
	Base    []string
	// Version and Lines are the buffer version and text the diff was
	// computed from, so edits made while it ran can be replayed onto it.
	Version uint64
	Lines   []string
	// Conflicted fallback content is safe for markers, not editable diffs.
	Conflict           bool
	MarkerSize         int
	ConflictReadFailed bool
	RelPath            string
}

func (a *App) RequestGitGutter(filePath string, bufferLines []string) {
	if a.gitGutterDebounce != nil {
		a.gitGutterDebounce.Stop()
	}
	if a.gitGutterTask != nil {
		a.gitGutterTask.Stop()
	}
	gutterOn := a.Settings.Editor.IsGitGutterEnabled()
	diffOn := a.isInlineDiffPath(filePath)
	if !gutterOn && !diffOn {
		return
	}
	if filePath == "" || a.EditorGroup.IsActiveVirtual() {
		return
	}

	repoDir, relPath, ok := a.repoPathForFile(filePath)
	source := a.Repository.repositorySource(repoDir)
	if !ok && diffOn {
		repo := a.inlineDiffRepos[filePath]
		relPath, ok = repo.rel, repo.dir != ""
		source = repo.source
	}
	if !ok {
		return
	}

	// Snapshot on the UI goroutine before the worker can race with edits.
	linesCopy := make([]string, len(bufferLines))
	copy(linesCopy, bufferLines)
	showTrailing := false
	var version uint64
	if buf := a.editorBufferForPath(filePath); buf != nil {
		showTrailing = buf.ShowTrailingNewline
		version = buf.Version()
	}

	if a.gitGutterTask == nil {
		a.gitGutterTask = NewTask[*gitGutterResult](a, asynctask.TaskOptions{})
	}
	knownConflict := a.gutterConflict
	a.gitGutterTask.Schedule(func(ctx context.Context) (*gitGutterResult, error) {
		base, err := source.readBaseline(ctx, relPath)
		result := &gitGutterResult{Path: filePath, DiffOn: diffOn, Version: version, Lines: linesCopy, Conflict: base.Conflicted, RelPath: relPath}
		if err != nil {
			return result, err
		}
		if base.Conflicted {
			if knownConflict.path == filePath {
				result.MarkerSize = knownConflict.markerSize
			} else if inputs, err := source.readConflict(ctx, filePath); err == nil {
				result.MarkerSize = inputs.MarkerSize
			} else {
				result.ConflictReadFailed = !errors.Is(err, errors.ErrUnsupported)
			}
		}
		if gutterOn && !base.Ignored {
			if !base.Exists {
				result.Changes = make([]diff.LineChangeKind, len(linesCopy))
				for i := range result.Changes {
					result.Changes[i] = diff.LineAdded
				}
			} else {
				result.Changes, err = diff.ComputeGutterChangesContext(ctx, blobLines(base.Content, showTrailing), linesCopy)
				if err != nil {
					return nil, err
				}
			}
		}
		if diffOn && !base.Conflicted {
			if base.Exists {
				result.Base = blobLines(base.Content, showTrailing)
			}
			result.Diff, err = diff.FullDiffLinesContext(ctx, result.Base, linesCopy)
			if err != nil {
				return nil, err
			}
		}
		return result, ctx.Err()
	}, func(result *gitGutterResult, err error) {
		if err == nil {
			a.applyGitGutterResult(result)
		} else if result != nil && result.DiffOn && result.Conflict {
			a.closeConflictedInlineDiff(result)
		}
	})
}

func (a *App) applyGitGutterResult(v *gitGutterResult) {
	a.gutterConflict.path = ""
	if v.Conflict && !v.ConflictReadFailed && v.MarkerSize > 0 {
		a.gutterConflict.path, a.gutterConflict.markerSize = v.Path, v.MarkerSize
	}
	for _, group := range a.editorGroups() {
		group.SetLineChanges(v.Path, v.Changes)
		if !v.ConflictReadFailed {
			group.SetFileConflicted(v.Path, v.Conflict, v.MarkerSize)
		}
	}
	switch {
	case v.DiffOn && v.Conflict:
		a.closeConflictedInlineDiff(v)
	case v.DiffOn:
		for _, group := range a.editorGroups() {
			group.SetInlineDiff(v.Path, v.Base, v.Diff, v.Version, v.Lines)
		}
	}
}

func (a *App) closeConflictedInlineDiff(v *gitGutterResult) {
	closed := false
	for _, group := range a.editorGroups() {
		if group.IsInlineDiffPath(v.Path) {
			group.DisableInlineDiff(v.Path)
			closed = true
		}
	}
	if closed {
		a.StatusNotify(i18n.Format("status.mergeConflictDiffClosed", i18n.Args{"path": v.RelPath}))
	}
}

func (a *App) RequestGitGutterForActiveFile() {
	// An explicit refresh may follow an index change. Typing only reschedules the gutter.
	a.gutterConflict.path = ""
	a.ScheduleGitGutter()
	if a.gitGutterDebounce != nil {
		a.gitGutterDebounce.Flush()
	}
}

func (a *App) ScheduleGitGutter() {
	if a.gitGutterDebounce != nil {
		a.gitGutterDebounce.Stop()
	}
	if a.gitGutterTask != nil {
		a.gitGutterTask.Stop()
	}
	path := a.EditorGroup.ActiveFilePath()
	diffOn := a.isInlineDiffPath(path)
	if a.EditorGroup.ActiveBuffer() == nil || path == "" || a.EditorGroup.IsActiveVirtual() || (!a.Settings.Editor.IsGitGutterEnabled() && !diffOn) {
		return
	}
	if _, _, ok := a.repoPathForFile(path); !ok && (!diffOn || a.inlineDiffRepos[path].dir == "") {
		return
	}
	if a.gitGutterDebounce == nil {
		a.gitGutterDebounce = NewTask[struct{}](a, asynctask.TaskOptions{Delay: gitGutterDelay})
	}
	a.gitGutterDebounce.Schedule(func(context.Context) (struct{}, error) {
		return struct{}{}, nil
	}, func(_ struct{}, err error) {
		if err != nil {
			return
		}
		if buf := a.EditorGroup.ActiveBuffer(); buf != nil {
			a.RequestGitGutter(a.EditorGroup.ActiveFilePath(), buf.Lines)
		}
	})
}

// blobLines splits a blob the way buffer.LoadFile splits a file, so an
// unchanged file diffs as identical rather than off by a trailing line.
func blobLines(content string, showTrailingNewline bool) []string {
	b := buffer.Buffer{ShowTrailingNewline: showTrailingNewline}
	b.SetText(content)
	return b.Lines
}
