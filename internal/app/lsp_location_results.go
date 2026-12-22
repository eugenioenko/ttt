package app

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/lsp"
)

type locationReply struct {
	rank      int
	locations []lsp.Location
}

func collectLocations(ctx context.Context, replies <-chan locationReply, count int, grace time.Duration) []lsp.Location {
	byRank := make([][]lsp.Location, count)
	var deadline <-chan time.Time
	primaryDone := false
collect:
	for range count {
		select {
		case <-ctx.Done():
			return nil
		case <-deadline:
			break collect
		case reply := <-replies:
			byRank[reply.rank] = reply.locations
			if reply.rank == 0 {
				primaryDone = true
				if deadline != nil || len(reply.locations) > 0 {
					break collect
				}
			} else if len(reply.locations) > 0 {
				if primaryDone || grace <= 0 {
					break collect
				}
				if deadline == nil {
					deadline = time.After(grace)
				}
			}
		}
	}
	// Snapshot the queue once so late arrivals cannot extend the decision.
	if grace > 0 {
		for range len(replies) {
			reply := <-replies
			byRank[reply.rank] = reply.locations
		}
	}
	return mergeLocations(byRank)
}

func mergeLocations(byRank [][]lsp.Location) []lsp.Location {
	type destination struct {
		path  string
		start lsp.Position
	}
	seen := make(map[destination]bool)
	var merged []lsp.Location
	for _, locations := range byRank {
		for _, loc := range locations {
			key := destination{filepath.Clean(URIToPath(loc.URI)), loc.Range.Start}
			if !seen[key] {
				seen[key] = true
				merged = append(merged, loc)
			}
		}
	}
	return merged
}

// Read each target file once off the UI thread. Open buffers take precedence at delivery.
func locationColumns(ctx context.Context, locations []lsp.Location) map[int]int {
	files := make(map[string]map[int][]int)
	for i, loc := range locations {
		if loc.Range.Start.Character == 0 {
			continue
		}
		path, line := URIToPath(loc.URI), loc.Range.Start.Line
		if files[path] == nil {
			files[path] = make(map[int][]int)
		}
		files[path][line] = append(files[path][line], i)
	}
	columns := make(map[int]int)
	for path, lines := range files {
		if ctx.Err() != nil {
			break
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		reader := bufio.NewReader(f)
		for line := 0; len(lines) > 0 && ctx.Err() == nil; line++ {
			text, err := reader.ReadString('\n')
			if text != "" {
				for _, i := range lines[line] {
					columns[i] = lsp.UTF16ToRune(strings.TrimRight(text, "\r\n"), locations[i].Range.Start.Character)
				}
				delete(lines, line)
			}
			if err != nil {
				break
			}
		}
		_ = f.Close()
	}
	return columns
}

// readNeededLines returns the text of the requested zero-based lines of a
// closed file, stopping at the last wanted line.
func readNeededLines(ctx context.Context, path string, wanted map[int]bool) map[int]string {
	out := make(map[int]string, len(wanted))
	if len(wanted) == 0 {
		return out
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	reader := bufio.NewReader(f)
	for line := 0; ctx.Err() == nil && len(out) < len(wanted); line++ {
		text, readErr := reader.ReadString('\n')
		if text != "" && wanted[line] {
			out[line] = strings.TrimRight(text, "\r\n")
		}
		if readErr != nil {
			break
		}
	}
	return out
}
