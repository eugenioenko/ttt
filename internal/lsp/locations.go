package lsp

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
)

func decodeLocations(data json.RawMessage) ([]Location, error) {
	entries := []json.RawMessage{data}
	if len(data) > 0 && data[0] == '[' {
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, err
		}
	}
	type span struct {
		Start *struct{ Line, Character *int }
		End   Position
	}
	var locations []Location
	for _, entry := range entries {
		var item struct {
			URI, TargetURI                           string
			Range, TargetSelectionRange, TargetRange *span
		}
		if json.Unmarshal(entry, &item) != nil {
			continue
		}
		uri, r := item.URI, item.Range
		if item.TargetURI != "" {
			uri, r = item.TargetURI, item.TargetSelectionRange
			if r == nil {
				r = item.TargetRange
			}
		}
		if r == nil || r.Start == nil || r.Start.Line == nil || r.Start.Character == nil ||
			*r.Start.Line < 0 || *r.Start.Character < 0 {
			continue
		}
		u, err := url.Parse(uri)
		if err != nil || u.Scheme != "file" || !filepath.IsAbs(URIToPath(uri)) || strings.ContainsRune(u.Path, 0) {
			continue
		}
		start := Position{Line: *r.Start.Line, Character: *r.Start.Character}
		locations = append(locations, Location{URI: uri, Range: Range{Start: start, End: r.End}})
	}
	return locations, nil
}
