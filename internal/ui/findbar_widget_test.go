package ui

import (
	"context"
	"strings"
	"testing"
)

func TestFindInLines(t *testing.T) {
	lines := []string{"hello world", "foo bar", "hello again"}
	matches, err := FindInLines(lines, "hello", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].Line != 0 || matches[0].Col != 0 {
		t.Fatalf("match 0 wrong: %+v", matches[0])
	}
	if matches[1].Line != 2 || matches[1].Col != 0 {
		t.Fatalf("match 1 wrong: %+v", matches[1])
	}
}

func TestFindInLinesCaseInsensitive(t *testing.T) {
	lines := []string{"Hello World", "HELLO"}
	matches, _ := FindInLines(lines, "hello", SearchOptions{})
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
}

func TestFindInLinesCaseSensitive(t *testing.T) {
	lines := []string{"Hello World", "HELLO", "hello"}
	matches, _ := FindInLines(lines, "hello", SearchOptions{CaseSensitive: true})
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if matches[0].Line != 2 {
		t.Fatalf("expected match on line 2, got %d", matches[0].Line)
	}
}

func TestFindInLinesRegex(t *testing.T) {
	lines := []string{"foo123", "bar456", "baz"}
	matches, err := FindInLines(lines, `\d+`, SearchOptions{UseRegex: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].Len != 3 || matches[1].Len != 3 {
		t.Fatalf("wrong match lengths: %+v", matches)
	}
}

func TestFindInLinesRegexCaseInsensitive(t *testing.T) {
	lines := []string{"Hello", "HELLO", "hello"}
	matches, _ := FindInLines(lines, "hello", SearchOptions{UseRegex: true})
	if len(matches) != 3 {
		t.Fatalf("expected 3 matches (case insensitive regex), got %d", len(matches))
	}
}

func TestFindInLinesRegexCaseSensitive(t *testing.T) {
	lines := []string{"Hello", "HELLO", "hello"}
	matches, _ := FindInLines(lines, "hello", SearchOptions{UseRegex: true, CaseSensitive: true})
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
}

func TestFindInLinesRegexInvalid(t *testing.T) {
	lines := []string{"hello"}
	_, err := FindInLines(lines, "[invalid", SearchOptions{UseRegex: true})
	if err == nil {
		t.Fatal("expected error for invalid regex")
	}
}

func TestFindInLinesMultiplePerLine(t *testing.T) {
	lines := []string{"abcabc"}
	matches, _ := FindInLines(lines, "abc", SearchOptions{})
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if matches[0].Col != 0 || matches[1].Col != 3 {
		t.Fatalf("unexpected cols: %d, %d", matches[0].Col, matches[1].Col)
	}
}

func TestFindInLinesEmpty(t *testing.T) {
	lines := []string{"hello"}
	matches, _ := FindInLines(lines, "", SearchOptions{})
	if len(matches) != 0 {
		t.Fatalf("expected 0 matches for empty query, got %d", len(matches))
	}
}

func TestFindInLinesNoMatch(t *testing.T) {
	lines := []string{"hello world"}
	matches, _ := FindInLines(lines, "xyz", SearchOptions{})
	if len(matches) != 0 {
		t.Fatalf("expected 0 matches, got %d", len(matches))
	}
}

func TestFindPreviewIncludesEveryMatchOnLongLine(t *testing.T) {
	const count = 10001
	for _, opts := range []SearchOptions{{}, {UseRegex: true}} {
		lines := []string{strings.Repeat("界éＤ", count)}
		result, err := ScanFindBatch(context.Background(), lines, 5, 0, "É", opts)
		if err != nil || len(result.Matches) != count {
			t.Fatalf("opts=%+v: got %d matches, err=%v", opts, len(result.Matches), err)
		}
		want := FindMatch{Line: 5, Col: 3*(count-1) + 1, Len: 1}
		if got := result.Matches[count-1]; got != want {
			t.Fatalf("last match = %+v, want %+v", got, want)
		}
	}
}

func TestFindPreviewHighlightLookup(t *testing.T) {
	pane := EditorPaneWidget{SearchMatches: []FindMatch{
		{Line: 1, Col: 4, Len: 2}, {Line: 1, Col: 6, Len: 1}, {Line: 3, Col: 0, Len: 0},
	}}
	for _, tc := range []struct{ line, col, want int }{
		{0, 4, -1}, {1, 3, -1}, {1, 4, 0}, {1, 5, 0}, {1, 6, 1}, {1, 7, -1}, {2, 0, -1}, {3, 0, -1},
	} {
		if got := pane.searchMatchAt(tc.line, tc.col); got != tc.want {
			t.Errorf("match at %d:%d = %d, want %d", tc.line, tc.col, got, tc.want)
		}
	}
}

func TestFindRescanPreservesCurrentBeyondFirstBatch(t *testing.T) {
	search := FindBarSearch{Current: 2, query: func() string { return "d" }}
	search.OnNavigate = func(FindMatch) { t.Fatal("navigated before the selected match arrived") }
	active := -1
	search.OnActive = func(index int) { active = index }
	search.OnSearch = func(_ string, _ SearchOptions, publish func(FindResults, bool)) {
		matches := []FindMatch{{Line: 0}, {Line: 1}, {Line: 2}}
		publish(FindResults{Matches: matches[:1]}, false)
		if search.Current != 2 || active != -1 {
			t.Fatalf("partial batch: current = %d, active = %d", search.Current, active)
		}
		publish(FindResults{Matches: matches}, true)
	}
	search.search()
	if active != 2 {
		t.Fatalf("completed scan: active = %d, want 2", active)
	}
}

func TestFindBatchHonorsRemainingPreviewCapacity(t *testing.T) {
	for _, opts := range []SearchOptions{{}, {UseRegex: true}} {
		for _, tc := range []struct {
			query           string
			lines           []string
			remaining, want int
			truncated       bool
		}{
			{"x", []string{"abc", "x"}, 1, 1, false},
			{"x", []string{"xxx"}, 1, 1, true},
			{"x", []string{"abc"}, 0, 0, false},
			{"x", []string{"abc", "x"}, 0, 0, true},
		} {
			got, err := ScanFindBatch(context.Background(), tc.lines, 0, findPreviewLimit-tc.remaining, tc.query, opts)
			if err != nil || len(got.Matches) != tc.want || got.Truncated != tc.truncated {
				t.Fatalf("opts=%+v remaining=%d: got %+v, err=%v", opts, tc.remaining, got, err)
			}
		}
	}
}

func TestFindPendingNavigationClearsOnCancelAndQueryChange(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		bar := NewFindBarWidget()
		var publish func(FindResults, bool)
		bar.OnSearch = func(_ string, _ SearchOptions, apply func(FindResults, bool)) { publish = apply }
		bar.OnCancel = func() {}
		bar.Input.SetText("first")
		publish(FindResults{Matches: []FindMatch{{Line: 1}}}, false)
		bar.NavigateMatch(3)
		if cancel {
			bar.ShowCancel()
			bar.cancel()
			bar.NavigateMatch(1)
		} else {
			bar.Input.SetText("second")
			publish(FindResults{Matches: []FindMatch{{Line: 2}, {Line: 3}}}, true)
		}
		if bar.Current != 0 || bar.steps != 0 {
			t.Fatalf("cancel=%v: pending navigation leaked: current=%d steps=%d", cancel, bar.Current, bar.steps)
		}
	}
}

func TestFindBackwardNavigationReachesPublishedRangeDuringRefresh(t *testing.T) {
	for _, presses := range []int{2, 4} {
		search := FindBarSearch{Current: 5, query: func() string { return "match" }}
		var publish func(FindResults, bool)
		search.OnSearch = func(_ string, _ SearchOptions, apply func(FindResults, bool)) { publish = apply }
		line := -1
		search.OnNavigate = func(m FindMatch) { line = m.Line }
		search.Refresh()
		matches := []FindMatch{{Line: 10}, {Line: 20}, {Line: 30}, {Line: 40}}
		publish(FindResults{Matches: matches[:2]}, false)
		for range presses {
			search.NavigateMatch(-1)
		}
		if presses == 4 && (search.Current != 1 || line != 20) {
			t.Fatalf("pending backward navigation: index=%d line=%d", search.Current, line)
		}
		publish(FindResults{Matches: matches}, true)
		if search.Current != 5-presses || search.steps != 0 {
			t.Fatalf("presses=%d: completion changed target: index=%d pending=%d", presses, search.Current, search.steps)
		}
	}
}
