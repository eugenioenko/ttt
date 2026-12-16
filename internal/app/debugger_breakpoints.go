package app

import (
	"encoding/json"
	"iter"
	"maps"
	"os"
	"slices"
	"weak"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/core/buffer"
	"github.com/eugenioenko/ttt/v2/internal/icons"
)

type debugBinding struct {
	ID       *int
	Verified bool
	Line     int
	Source   struct{ Path string }
	Message  string
}
type debugBreakpoint struct {
	savedLine   int
	runtimeLine int
	confirm     bool
}

type debugPoints map[int][]*debugBreakpoint

func (points debugPoints) each() iter.Seq2[int, *debugBreakpoint] {
	return func(yield func(int, *debugBreakpoint) bool) {
		for _, line := range slices.Sorted(maps.Keys(points)) {
			for _, point := range points[line] {
				if !yield(line, point) {
					return
				}
			}
		}
	}
}

func (points debugPoints) at(line int) *debugBreakpoint {
	for _, point := range points[line] {
		if point.confirm {
			return point
		}
	}
	if len(points[line]) > 0 {
		return points[line][0]
	}
	return nil
}

func (points debugPoints) toggle(line, savedLine, runtimeLine int) {
	p := points.at(line)
	switch {
	case p == nil:
		points[line] = []*debugBreakpoint{{savedLine: savedLine, runtimeLine: runtimeLine}}
	case p.confirm:
		p.confirm = false
		p.runtimeLine = runtimeLine
	default:
		i := slices.Index(points[line], p)
		points[line] = slices.Delete(points[line], i, i+1)
		if len(points[line]) == 0 {
			delete(points, line)
		}
	}
}

type debugSourceVersion struct {
	buf        weak.Pointer[buffer.Buffer]
	version    uint64
	edits      []buffer.Change
	savedLines int
}

func (a *App) trackDebugSource(path string, b *buffer.Buffer) {
	if a.debugger.sources == nil {
		a.debugger.sources = make(map[string]debugSourceVersion)
	}
	a.debugger.sources[path] = debugSourceVersion{buf: weak.Make(b), version: b.Version(), savedLines: len(b.Lines)}
}

func (a *App) bindingFor(path string, p *debugBreakpoint) debugBinding {
	if peer := a.activeDebugPeer(); peer != nil {
		return peer.bindings[path][p.runtimeLine]
	}
	return debugBinding{}
}

func (a *App) breakpointIcon(path string, p *debugBreakpoint) icons.Name {
	if p.confirm || a.debugger.run != nil && !a.bindingFor(path, p).Verified {
		return icons.PendingBreakpoint
	}
	return icons.Breakpoint
}

func (a *App) debugBindingEvent(peer *debugRun, reason string, b debugBinding) {
	var fallback map[int]debugBinding
	var fallbackLine int
	if reason == "removed" {
		b.Verified = false
	}
	for path, lines := range peer.bindings {
		for line, old := range lines {
			if old.ID != nil && b.ID != nil {
				if *old.ID == *b.ID {
					lines[line] = b
					a.refreshDebugPanel()
					return
				}
				continue
			}
			if path == b.Source.Path && line == b.Line {
				fallback = lines
				fallbackLine = line
			}
		}
	}
	if fallback != nil {
		if b.ID == nil {
			b.ID = fallback[fallbackLine].ID
		}
		fallback[fallbackLine] = b
		a.refreshDebugPanel()
	}
}

func (a *App) restoreDebuggerWorkspace() {
	if a.Workspace == nil {
		return
	}
	var roots []string
	for _, f := range a.Workspace.Folders {
		roots = append(roots, f.Path)
	}
	slices.Sort(roots)
	key := a.Workspace.FilePath
	if key == "" && len(roots) > 0 {
		data, _ := json.Marshal(roots)
		key = string(data)
	}
	if key == a.debugger.workspaceKey {
		return
	}
	a.debugger.workspaceKey = key
	a.restoreDebugWatches()
	a.debugger.points = make(map[string]debugPoints)
	a.debugger.closedSources = nil
	for path, lines := range a.State.Breakpoints[key] {
		a.debugger.points[path] = a.restoreDebugPoints(path, lines)
		if a.EditorGroup != nil {
			if buf := a.editorBufferForPath(path); buf != nil {
				a.updateDebugSource(path, buf)
			}
		}
	}
	a.refreshDebugPanel()
}

func (a *App) restoreDebugPoints(path string, saved []config.SavedBreakpoint) debugPoints {
	points := make(debugPoints)
	for _, point := range saved {
		if point.Line > 0 {
			line := a.debugBufferLine(path, point.Line)
			points[line] = append(points[line], &debugBreakpoint{savedLine: point.Line, runtimeLine: point.Line, confirm: point.NeedsConfirmation})
		}
	}
	return points
}

func (a *App) persistBreakpoints() {
	key := a.debugger.workspaceKey
	if key == "" {
		return
	}
	state, err := config.ReadState()
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	if state.Breakpoints == nil {
		state.Breakpoints = make(map[string]map[string][]config.SavedBreakpoint)
	}
	snapshot := make(map[string][]config.SavedBreakpoint)
	for path, points := range a.debugger.points {
		snapshot[path] = savedDebugPoints(points)
	}
	if len(snapshot) == 0 {
		delete(state.Breakpoints, key)
	} else {
		state.Breakpoints[key] = snapshot
	}
	a.State.Breakpoints = state.Breakpoints
	if err := config.SaveState(state); err != nil {
		a.StatusError(err.Error())
	}
}

func savedDebugPoints(points debugPoints) []config.SavedBreakpoint {
	saved := make([]config.SavedBreakpoint, 0, len(points))
	for _, point := range points.each() {
		saved = append(saved, config.SavedBreakpoint{Line: point.savedLine, NeedsConfirmation: point.confirm})
	}
	return saved
}

func (a *App) updateDebugSource(path string, b *buffer.Buffer) {
	prev, ok := a.debugger.sources[path]
	if b == nil || path == "" {
		return
	}
	if !ok {
		a.trackDebugSource(path, b)
		return
	}
	now := debugSourceVersion{buf: weak.Make(b), version: b.Version(), edits: prev.edits, savedLines: prev.savedLines}
	if now.buf != prev.buf && !b.Dirty {
		now.savedLines = len(b.Lines)
	}
	if now.buf == prev.buf && now.version == prev.version {
		return
	}
	points := a.debugger.points[path]
	previousLines := savedDebugPoints(points)
	resync := false
	replayed := prev.buf == now.buf && b.ChangesSince(prev.version, func(c buffer.Change) {
		if c.Removed != c.Added {
			now.edits = append(now.edits, c)
		}
		if len(points) == 0 {
			return
		}
		shifted := make(debugPoints, len(points))
		for line, p := range points.each() {
			switch {
			case line <= c.Start:
			case line > c.Start+c.Removed:
				line = debugShiftLine(line, c)
			default:
				if p.runtimeLine != 0 {
					resync = true
				}
				p.runtimeLine = 0

				p.confirm = true
				line = debugShiftLine(line, c)
			}
			shifted[line] = append(shifted[line], p)
		}
		points = shifted
	})
	clamped := make(debugPoints, len(points))
	for line, p := range points.each() {
		if !replayed {
			p.confirm = true
			p.runtimeLine = 0

			resync = true
		}
		line = min(line, max(1, len(b.Lines)))
		clamped[line] = append(clamped[line], p)
	}
	points = clamped
	if len(points) > 0 {
		a.debugger.points[path] = points
	}
	if !replayed {
		now.edits = nil
	}
	a.debugger.sources[path] = now
	a.updateDebugExecutionLine(path)
	if r := a.debugger.run; r != nil {
		a.debugger.edited[path] = true
		if resync {
			a.queueDebugPoints(r)
		}
	}
	if !slices.Equal(previousLines, savedDebugPoints(points)) {
		a.persistBreakpoints()
	}
	a.refreshDebugPanel()
}

func (a *App) rememberClosedDebugSource(path string) {
	a.resetDebugSource(path, nil)
	if len(a.debugger.points[path]) == 0 {
		return
	}
	if a.debugger.closedSources == nil {
		a.debugger.closedSources = make(map[string]os.FileInfo)
	}
	info, _ := os.Stat(path)
	a.debugger.closedSources[path] = info
	delete(a.debugger.sources, path)
}

func (a *App) checkDebugSource(path string) {
	info, err := os.Stat(path)
	last, closed := a.debugger.closedSources[path]
	if err != nil || !info.Mode().IsRegular() || closed && (last == nil || !os.SameFile(last, info) || last.Size() != info.Size() || !last.ModTime().Equal(info.ModTime())) {
		changed := false
		for _, p := range a.debugger.points[path].each() {
			changed = changed || !p.confirm
			p.confirm = true
		}
		if changed {
			a.persistBreakpoints()
		}
	}
	if b := a.editorBufferForPath(path); b != nil {
		a.updateDebugSource(path, b)
		delete(a.debugger.closedSources, path)
	}
}

func debugShiftLine(line int, c buffer.Change) int {
	switch {
	case line <= c.Start:
		return line
	case line > c.Start+c.Removed:
		return line + c.Added - c.Removed
	default:
		return c.Start + max(1, min(line-c.Start, c.Added))
	}
}

func (a *App) debugBufferLine(path string, line int) int {
	source := a.debugger.sources[path]
	for _, edit := range source.edits {
		line = debugShiftLine(line, edit)
	}
	if b := source.buf.Value(); b != nil {
		line = min(line, max(1, len(b.Lines)))
	}
	return line
}

func (a *App) debugSavedLine(path string, line int) int {
	edits := a.debugger.sources[path].edits
	for i := len(edits) - 1; i >= 0; i-- {
		c := edits[i]
		line = debugShiftLine(line, buffer.Change{Start: c.Start, Removed: c.Added, Added: c.Removed})
	}
	return min(line, max(1, a.debugger.sources[path].savedLines))
}

func (a *App) updateDebugExecutionLine(path string) {
	if path == a.debugger.file {
		a.debugger.displayLine = a.debugRuntimeBufferLine(path, a.debugger.line)
	}
}

func (a *App) debugRuntimeBufferLine(path string, line int) int {
	for _, edit := range a.debugger.runtimeEdits[path] {
		line = debugShiftLine(line, edit)
	}
	return a.debugBufferLine(path, line)
}

func (a *App) saveDebugSource(path string, b *buffer.Buffer) {
	if b == nil {
		return
	}
	a.updateDebugSource(path, b)
	previous := savedDebugPoints(a.debugger.points[path])
	for line, point := range a.debugger.points[path].each() {
		point.savedLine = line
	}
	if a.debugger.run != nil {
		if a.debugger.runtimeEdits == nil {
			a.debugger.runtimeEdits = make(map[string][]buffer.Change)
		}
		// Saving advances disk coordinates, but the running executable stays unchanged.
		a.debugger.runtimeEdits[path] = append(a.debugger.runtimeEdits[path], a.debugger.sources[path].edits...)
	}
	a.trackDebugSource(path, b)
	a.updateDebugExecutionLine(path)
	if !slices.Equal(previous, savedDebugPoints(a.debugger.points[path])) {
		a.persistBreakpoints()
	}
}

func (a *App) resetDebugSource(path string, b *buffer.Buffer) {
	points := a.debugger.points[path]
	if len(points) > 0 {
		restored := make(debugPoints, len(points))
		for _, point := range points.each() {
			restored[point.savedLine] = append(restored[point.savedLine], point)
		}
		a.debugger.points[path] = restored
	}
	delete(a.debugger.sources, path)
	if b != nil {
		a.trackDebugSource(path, b)
	}
	a.updateDebugExecutionLine(path)
	a.refreshDebugPanel()
}

func (a *App) reloadDebugSource(path string, b *buffer.Buffer) {
	a.resetDebugSource(path, nil)
	if a.debugger.sources == nil {
		a.debugger.sources = make(map[string]debugSourceVersion)
	}
	// A reload replaces saved content, not the unsaved buffer we discarded.
	a.debugger.sources[path] = debugSourceVersion{}
	a.saveDebugSource(path, b)
}
