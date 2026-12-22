// Package symbolindex scans and ranks C# declarations, adapted from ttt #2086.
package symbolindex

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// LSP SymbolKind values, mirrored so the store stays independent of the
// lsp package's types.
const (
	KindClass       = 5
	KindMethod      = 6
	KindProperty    = 7
	KindField       = 8
	KindConstructor = 9
	KindEnum        = 10
	KindInterface   = 11
	KindFunction    = 12
	KindEnumMember  = 22
	KindStruct      = 23
	KindEvent       = 24
)

// Record is one indexed declaration with zero-based lines and UTF-16 columns.
type Record struct {
	Name      string   `json:"name"`
	Kind      int      `json:"kind"`
	Container string   `json:"container,omitempty"`
	Path      string   `json:"path"`
	Line      int      `json:"line"`
	Col       int      `json:"col"`
	EndLine   int      `json:"endLine"`
	EndCol    int      `json:"endCol"`
	Bases     []string `json:"bases,omitempty"`
}

type fileEntry struct {
	ModTime int64    `json:"modTime"`
	Size    int64    `json:"size"`
	Symbols []Record `json:"symbols,omitempty"`
}

// Store caches declarations from disk for the lifetime of a workspace.
type Store struct {
	files map[string]*fileEntry
}

const MaxSourceBytes = 2 << 20

func NewStore() *Store {
	return &Store{files: make(map[string]*fileEntry)}
}

// Records returns every indexed declaration in deterministic order.
func (s *Store) Records() []Record {
	paths := make([]string, 0, len(s.files))
	for p := range s.files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []Record
	for _, p := range paths {
		out = append(out, s.files[p].Symbols...)
	}
	return out
}

// skippedDirs are non-hidden build/vendor directories never indexed.
// Hidden directories are skipped too (see Scan): their sources are not
// part of the build, so indexing them surfaces duplicate symbols whose
// files no language server has loaded.
var skippedDirs = map[string]bool{
	"bin":          true,
	"obj":          true,
	"node_modules": true,
}

// ScanStats summarizes one Scan pass.
type ScanStats struct {
	Parsed  int
	Reused  int
	Total   int
	Changed bool
}

// Scan walks the roots for C# sources, reusing store entries whose file
// mtime+size are unchanged and reparsing the rest. Entries for files that
// no longer exist are dropped (invalidation on use). excludeDirs lists
// additional directory names to skip anywhere in the tree (global and
// per-project scan settings); built-in skips always apply.
func Scan(ctx context.Context, roots []string, store *Store, excludeDirs []string) (ScanStats, error) {
	var stats ScanStats
	excluded := make(map[string]bool, len(excludeDirs))
	for _, d := range excludeDirs {
		if d = strings.TrimSpace(d); d != "" {
			excluded[d] = true
		}
	}
	seen := make(map[string]bool)
	// Paths the walk or a read failed on: their cached entries are kept
	// rather than pruned as if the files had been deleted.
	var failed []string
	for _, root := range roots {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				// A root that no longer exists is a deletion, not a
				// transient failure: its cached entries prune below.
				if path != root || !errors.Is(err, fs.ErrNotExist) {
					failed = append(failed, path)
				}
				return nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if entry.IsDir() {
				if path != root && (skippedDirs[entry.Name()] || excluded[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.EqualFold(filepath.Ext(path), ".cs") {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				seen[path] = true
				return nil
			}
			if !info.Mode().IsRegular() || info.Size() > MaxSourceBytes {
				return nil
			}
			seen[path] = true
			stats.Total++
			if e, ok := store.files[path]; ok && e.ModTime == info.ModTime().UnixNano() && e.Size == info.Size() {
				stats.Reused++
				return nil
			}
			content, err := readSource(path)
			if err != nil {
				// Keep the cached entry: the next scan retries the read
				// (the mtime/size check above still misses), and pruning
				// must not treat a transient read failure as a deletion.
				return nil
			}
			if len(content) > MaxSourceBytes {
				stats.Changed = stats.Changed || store.files[path] != nil
				delete(store.files, path)
				return nil
			}
			store.files[path] = &fileEntry{
				ModTime: info.ModTime().UnixNano(),
				Size:    info.Size(),
				Symbols: ExtractCSharp(path, []byte(strings.ReplaceAll(strings.ReplaceAll(string(content), "\r\n", "\n"), "\r", "\n"))),
			}
			stats.Parsed++
			stats.Changed = true
			return nil
		})
		if err != nil {
			return stats, err
		}
	}
	for p := range store.files {
		if seen[p] || underFailedPath(p, failed) {
			continue
		}
		delete(store.files, p)
		stats.Changed = true
	}
	return stats, nil
}

func underFailedPath(path string, failed []string) bool {
	for _, f := range failed {
		if path == f || strings.HasPrefix(path, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func readSource(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	content, readErr := io.ReadAll(io.LimitReader(f, MaxSourceBytes+1))
	return content, errors.Join(readErr, f.Close())
}

// Index is the in-memory search structure over a record set: per-record
// lowercased names/containers and identifier tokens, precomputed once.
type Index struct {
	records    []Record
	lowerNames []string
	lowerConts []string
	tokens     [][]string
}

func Build(records []Record) *Index {
	ix := &Index{
		records:    records,
		lowerNames: make([]string, len(records)),
		lowerConts: make([]string, len(records)),
		tokens:     make([][]string, len(records)),
	}
	for i, rec := range records {
		ix.lowerNames[i] = strings.ToLower(rec.Name)
		ix.lowerConts[i] = strings.ToLower(rec.Container)
		ix.tokens[i] = SplitTokens(rec.Name + " " + rec.Container)
	}
	return ix
}

func (ix *Index) Len() int {
	if ix == nil {
		return 0
	}
	return len(ix.records)
}

// Search returns at most limit records matching query, best first.
func (ix *Index) Search(query string, limit int) []Record {
	if ix == nil || limit <= 0 {
		return nil
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	qLower := strings.ToLower(q)
	qCompact := compactAlnum(qLower)
	qTokens := SplitTokens(q)
	type scored struct {
		rec   Record
		score int
	}
	var out []scored
	for i, rec := range ix.records {
		score := 0
		name := ix.lowerNames[i]
		switch {
		case name == qCompact:
			score = 100
		case strings.HasPrefix(name, qCompact):
			score = 80
		case strings.Contains(name, qCompact):
			score = 60
		case qCompact != "" && tokensMatch(ix.tokens[i], qTokens):
			score = 40
		case qCompact != "" && strings.Contains(name+" "+ix.lowerConts[i], qCompact):
			score = 20
		}
		if score > 0 {
			out = append(out, scored{rec, score})
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].score != out[b].score {
			return out[a].score > out[b].score
		}
		if len(out[a].rec.Name) != len(out[b].rec.Name) {
			return len(out[a].rec.Name) < len(out[b].rec.Name)
		}
		if out[a].rec.Path != out[b].rec.Path {
			return out[a].rec.Path < out[b].rec.Path
		}
		return out[a].rec.Line < out[b].rec.Line
	})
	if len(out) > limit {
		out = out[:limit]
	}
	res := make([]Record, len(out))
	for i, s := range out {
		res[i] = s.rec
	}
	return res
}

func tokensMatch(recordTokens, queryTokens []string) bool {
	if len(queryTokens) == 0 {
		return false
	}
	for _, qt := range queryTokens {
		found := false
		for _, rt := range recordTokens {
			if strings.HasPrefix(rt, qt) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func compactAlnum(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SplitTokens splits an identifier/word sequence into lowercase tokens at
// separators, digit boundaries, and camelCase transitions
// ("CreateBatchAsync" -> [create batch async], "HTTPServer" -> [http server]).
func SplitTokens(s string) []string {
	runes := []rune(s)
	var tokens []string
	start := -1
	flush := func(end int) {
		if start >= 0 && end > start {
			tokens = append(tokens, strings.ToLower(string(runes[start:end])))
		}
		start = -1
	}
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush(i)
			continue
		}
		if start < 0 {
			start = i
			continue
		}
		prev := runes[i-1]
		boundary := (unicode.IsLower(prev) && unicode.IsUpper(r)) ||
			(unicode.IsLetter(prev) && unicode.IsDigit(r)) ||
			(unicode.IsDigit(prev) && unicode.IsLetter(r)) ||
			(unicode.IsUpper(prev) && unicode.IsUpper(r) && i+1 < len(runes) && unicode.IsLower(runes[i+1]))
		if boundary {
			flush(i)
			start = i
		}
	}
	flush(len(runes))
	return tokens
}
