package config

import (
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// LSPExcluded reports whether the language server should ignore the file at
// path. Patterns starting with a slash or a drive letter match the absolute
// path; the rest match the path relative to baseDir. An empty server checks
// only the global list.
func (l LSPSettings) LSPExcluded(server, path, baseDir string) bool {
	global, own := l.Ignore, l.Servers[server].Ignore
	if len(global) == 0 && len(own) == 0 {
		return false
	}
	rel := ""
	if baseDir != "" {
		if r, err := filepath.Rel(baseDir, path); err == nil && filepath.IsLocal(r) {
			rel = filepath.ToSlash(r)
		}
	}
	abs := filepath.ToSlash(path)
	for _, patterns := range [][]string{global, own} {
		for _, pattern := range patterns {
			target := rel
			if strings.HasPrefix(pattern, "/") || filepath.VolumeName(filepath.FromSlash(pattern)) != "" {
				target = abs
			}
			if target == "" {
				continue
			}
			if ok, _ := doublestar.Match(pattern, target); ok {
				return true
			}
		}
	}
	return false
}
