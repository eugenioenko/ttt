package config

import (
	"path"
	"path/filepath"
	"strings"
)

// GlobMatch reports whether path matches pattern. A leading **/ matches zero
// or more path segments; any other ** matches one or more. * and ? match
// within a single segment.
func GlobMatch(pattern, path string) bool {
	pattern, path = strings.Trim(pattern, "/"), strings.Trim(path, "/")
	if pattern == "" || path == "" {
		return false
	}
	pat, seg := strings.Split(pattern, "/"), strings.Split(path, "/")
	if pat[0] == "**" {
		for i := 0; i <= len(seg); i++ {
			if matchRest(pat[1:], seg[i:]) {
				return true
			}
		}
		return false
	}
	return matchRest(pat, seg)
}

func matchRest(pat, seg []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := 1; i <= len(seg); i++ {
				if matchRest(pat[1:], seg[i:]) {
					return true
				}
			}
			return false
		}
		if len(seg) == 0 || !matchSegment(pat[0], seg[0]) {
			return false
		}
		pat, seg = pat[1:], seg[1:]
	}
	return len(seg) == 0
}

func matchSegment(pat, seg string) bool {
	if !strings.ContainsAny(pat, "*?[") {
		return pat == seg
	}
	matched, err := path.Match(pat, seg)
	return err == nil && matched
}

// LSPExcluded reports whether the language server should ignore the file at
// path. The server's Ignore patterns plus LSPSettings.Ignore are matched
// against the path relative to baseDir (when the file is under it) and
// against the absolute path.
func (l LSPSettings) LSPExcluded(server, path, baseDir string) bool {
	patterns := l.Ignore
	if cfg, ok := l.Servers[server]; ok {
		patterns = append(append([]string{}, patterns...), cfg.Ignore...)
	}
	if len(patterns) == 0 {
		return false
	}
	paths := []string{filepath.ToSlash(path)}
	if baseDir != "" {
		if rel, err := filepath.Rel(baseDir, path); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			paths = append(paths, filepath.ToSlash(rel))
		}
	}
	for _, pattern := range patterns {
		for _, candidate := range paths {
			if GlobMatch(pattern, candidate) {
				return true
			}
		}
	}
	return false
}
