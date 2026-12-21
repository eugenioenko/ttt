package ui

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/eugenioenko/ttt/v2/internal/fuzzy"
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
	var matches []scored
	for _, f := range files {
		base := filepath.Base(f.Rel)
		pathMatch, pathOK := fuzzy.Rank(query, f.Rel)
		nameMatch, nameOK := fuzzy.Rank(query, base)
		tier, score := quickOpenTierWeakPath, pathMatch.Score
		switch {
		case nameMatch.Substring:
			tier, score = quickOpenTierStrongName, nameMatch.Score
		case pathMatch.Substring:
			tier = quickOpenTierStrongPath
		case nameOK:
			tier, score = quickOpenTierWeakName, nameMatch.Score
		}
		if pathOK || nameOK {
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
