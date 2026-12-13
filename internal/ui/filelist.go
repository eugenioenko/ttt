package ui

import (
	"path/filepath"
	"sort"
	"strings"
)

func fileDetail(f string) string {
	dir := filepath.Dir(f)
	if dir == "." {
		return ""
	}
	return dir
}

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

	// Above fuzzyMatch's substring ceiling (1100): a basename match always
	// outranks a directory-only match, however early in the path it starts.
	const fileNameMatchBonus = 2000

	type scored struct {
		item  PaletteItem
		score int
		rel   string
	}
	var matches []scored
	for _, f := range files {
		ok, score := fuzzyMatch(query, f.Rel)
		if baseOk, baseScore := fuzzyMatch(query, filepath.Base(f.Rel)); baseOk {
			ok, score = true, baseScore+fileNameMatchBonus
		}
		if ok {
			matches = append(matches, scored{
				item: PaletteItem{
					Label:  filepath.Base(f.Rel),
					Detail: fileDetail(f.Rel),
					ID:     f.Abs,
				},
				score: score,
				rel:   f.Rel,
			})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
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
