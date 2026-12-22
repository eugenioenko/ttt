package ui

import (
	"cmp"
	"maps"
	"slices"

	"github.com/eugenioenko/ttt/v2/internal/term"
)

type DiagnosticSeverity int

const (
	DiagError       DiagnosticSeverity = 1
	DiagWarning     DiagnosticSeverity = 2
	DiagInformation DiagnosticSeverity = 3
	DiagHint        DiagnosticSeverity = 4
)

type Diagnostic struct {
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
	Severity  DiagnosticSeverity
	Style     term.Style
	Message   string
	Source    string
	Code      any
}

// SetDiagnostics replaces the LSP diagnostics for path. It is a thin wrapper
// over SetDiagnosticsSource so LSP and plugin diagnostics merge on the same tab.
func (g *EditorGroupWidget) SetDiagnostics(path string, diags []Diagnostic) {
	g.SetDiagnosticsSource("lsp", path, diags)
}

type DiagnosticUpdate struct {
	Source, Path string
	Diagnostics  []Diagnostic
}

// SetDiagnosticsSource stores the diagnostics for a given source/path pair and
// recomputes the merged diagnostics shown for that path.
func (g *EditorGroupWidget) SetDiagnosticsSource(source, path string, diags []Diagnostic) {
	g.SetDiagnosticsBatch([]DiagnosticUpdate{{Source: source, Path: path, Diagnostics: diags}})
}

func (g *EditorGroupWidget) SetDiagnosticsBatch(updates []DiagnosticUpdate) {
	for _, update := range updates {
		g.setDiagnosticsSource(update.Source, update.Path, update.Diagnostics)
	}
	if len(updates) > 0 && g.OnDiagnosticsChanged != nil {
		g.OnDiagnosticsChanged()
	}
}

func (g *EditorGroupWidget) setDiagnosticsSource(source, path string, diags []Diagnostic) {
	if g.diagSources == nil {
		g.diagSources = make(map[string]map[string][]Diagnostic)
	}
	byPath := g.diagSources[source]
	if byPath == nil {
		byPath = make(map[string][]Diagnostic)
		g.diagSources[source] = byPath
	}
	if len(diags) == 0 {
		delete(byPath, path)
	} else {
		byPath[path] = diags
	}
	g.recomputeDiagnostics(path)
}

// DiagnosticsByPath returns every diagnostic across all sources, merged by
// file path — used to populate the Diagnostics panel.
func (g *EditorGroupWidget) DiagnosticsByPath() map[string][]Diagnostic {
	merged := make(map[string][]Diagnostic)
	for _, source := range slices.Sorted(maps.Keys(g.diagSources)) {
		for path, diags := range g.diagSources[source] {
			merged[path] = append(merged[path], diags...)
		}
	}
	for _, diags := range merged {
		sortDiagnostics(diags)
	}
	return merged
}

func (g *EditorGroupWidget) DiagnosticsForSource(source, path string) []Diagnostic {
	return append([]Diagnostic(nil), g.diagSources[source][path]...)
}

// ClearDiagnosticsSource removes all diagnostics published by source and
// recomputes every path it touched.
func (g *EditorGroupWidget) ClearDiagnosticsSource(source string) {
	byPath, ok := g.diagSources[source]
	if !ok {
		return
	}
	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	delete(g.diagSources, source)
	for _, path := range paths {
		g.recomputeDiagnostics(path)
	}
	if g.OnDiagnosticsChanged != nil {
		g.OnDiagnosticsChanged()
	}
}

func (g *EditorGroupWidget) mergedDiagnostics(path string) []Diagnostic {
	var merged []Diagnostic
	for _, source := range slices.Sorted(maps.Keys(g.diagSources)) {
		merged = append(merged, g.diagSources[source][path]...)
	}
	sortDiagnostics(merged)
	return merged
}

// Hover and underlines take the first match. Preserve source and publication
// order for ties, including diagnostics with identical ranges.
func sortDiagnostics(diags []Diagnostic) {
	rank := func(severity DiagnosticSeverity) DiagnosticSeverity {
		if severity < DiagError || severity > DiagHint {
			return DiagHint + 1
		}
		return severity
	}
	slices.SortStableFunc(diags, func(a, b Diagnostic) int {
		return cmp.Compare(rank(a.Severity), rank(b.Severity))
	})
}

func (g *EditorGroupWidget) recomputeDiagnostics(path string) {
	for i := range g.tabs {
		if g.tabs[i].FilePath == path {
			merged := g.mergedDiagnostics(path)
			g.tabs[i].Diagnostics = merged
			if i == g.active {
				g.Editor.Diagnostics = merged
				g.Editor.buildDiagIndex()
			}
			return
		}
	}
}
