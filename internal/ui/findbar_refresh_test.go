package ui

import "testing"

func TestFindRefreshNearLineDoesNotOverrideNavigationDuringScan(t *testing.T) {
	search := FindBarSearch{query: func() string { return "match" }}
	var publish func(FindResults, bool)
	search.OnSearch = func(_ string, _ SearchOptions, apply func(FindResults, bool)) { publish = apply }
	line := -1
	search.OnNavigate = func(m FindMatch) { line = m.Line }
	search.RefreshNearLine(50)
	matches := []FindMatch{{Line: 1}, {Line: 5}, {Line: 50}}
	publish(FindResults{Matches: matches[:2]}, false)
	search.NavigateMatch(1)
	publish(FindResults{Matches: matches}, true)
	if search.Current != 1 || line != 5 {
		t.Fatalf("navigation overwritten: active=%d line=%d", search.Current, line)
	}
}
