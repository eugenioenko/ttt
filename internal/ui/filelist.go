package ui

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/internal/fuzzy"
)

func fileDetail(f string) string {
	dir := filepath.Dir(f)
	if dir == "." {
		return ""
	}
	return dir
}

// Quick Open ranking tiers, best first. A contiguous match in a directory
// outranks a scattered match in a filename so that "core" lists
// internal/core/* before completion_resolve.go.
const (
	quickOpenTierStrongName = iota
	quickOpenTierStrongPath
	quickOpenTierWeakName
	quickOpenTierWeakPath
)

func fuzzyFilterFiles(files []PaletteFile, query string, maxResults int) []PaletteItem {
	query = strings.Join(strings.Fields(query), "")
	if query == "" {
		items := make([]PaletteItem, 0, min(len(files), maxResults))
		for _, f := range files {
			items = append(items, PaletteItem{
				Label:  filepath.Base(f.Rel),
				Detail: fileDetail(f.Rel),
				ID:     f.Abs,
			})
			if len(items) >= maxResults {
				break
			}
		}
		return items
	}

	type scored struct {
		item  PaletteItem
		score int
		rel   string
		tier  int
	}
	lowerQuery := strings.ToLower(query)
	var matches []scored
	for _, f := range files {
		base := filepath.Base(f.Rel)
		ok, score := fuzzy.Match(query, f.Rel)
		baseOk, baseScore := fuzzy.Match(query, base)
		baseStrong := baseOk && strings.Contains(strings.ToLower(base), lowerQuery)
		pathStrong := ok && strings.Contains(strings.ToLower(f.Rel), lowerQuery)
		tier := quickOpenTierWeakPath
		switch {
		case baseStrong:
			tier, score = quickOpenTierStrongName, baseScore
		case pathStrong:
			tier = quickOpenTierStrongPath
		case baseOk:
			tier, score = quickOpenTierWeakName, baseScore
		}
		ok = ok || baseOk
		if ok {
			matches = append(matches, scored{
				item: PaletteItem{
					Label:  filepath.Base(f.Rel),
					Detail: fileDetail(f.Rel),
					ID:     f.Abs,
				},
				score: score,
				rel:   f.Rel,
				tier:  tier,
			})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].tier != matches[j].tier {
			return matches[i].tier < matches[j].tier
		}
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if len(matches[i].rel) != len(matches[j].rel) {
			return len(matches[i].rel) < len(matches[j].rel)
		}
		return matches[i].rel < matches[j].rel
	})
	items := make([]PaletteItem, 0, min(len(matches), maxResults))
	for _, m := range matches {
		items = append(items, m.item)
		if len(items) >= maxResults {
			break
		}
	}
	return items
}
