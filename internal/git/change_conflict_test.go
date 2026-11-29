package git

import "testing"

func TestPreferredConflictEntryUsesOursThenTheirsThenBase(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stages []int
		want   int
	}{
		{name: "ours", stages: []int{1, 3, 2}, want: 2},
		{name: "theirs", stages: []int{1, 3}, want: 3},
		{name: "base", stages: []int{1}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := make([]IndexEntry, len(tc.stages))
			for i, stage := range tc.stages {
				entries[i].Stage = stage
			}
			entry, ok := preferredConflictEntry(entries)
			if !ok || entry.Stage != tc.want {
				t.Fatalf("preferred stage for %v = %d, %v; want %d", tc.stages, entry.Stage, ok, tc.want)
			}
		})
	}
}

func TestConflictCodeFromAvailableSides(t *testing.T) {
	for code, stages := range map[string][]int{"DD": {1}, "AU": {2}, "UA": {3}, "UD": {1, 2}, "DU": {1, 3}, "AA": {2, 3}, "UU": {1, 2, 3}} {
		entries := make([]IndexEntry, len(stages))
		for i, stage := range stages {
			entries[i].Stage = stage
		}
		if got := conflictCodeFromEntries(entries); got != code {
			t.Fatalf("sides %v: got %q, want %q", stages, got, code)
		}
	}
}

func TestPorcelainUnmergedCodesAppearOnce(t *testing.T) {
	for _, code := range []string{"DD", "AU", "UD", "UA", "DU", "AA", "UU"} {
		files := parseStatusPorcelainZ([]byte(code + " a.txt\x00MM ordinary\x00"))
		if len(files) != 3 || files[0] != (FileStatus{Status: code, Path: "a.txt"}) || !files[1].Staged || files[2].Staged {
			t.Fatalf("%s: %+v", code, files)
		}
	}
}

func TestMarkerScanAcrossReads(t *testing.T) {
	for _, tc := range []struct {
		text   string
		marked bool
	}{
		{"before\n<<<<<<< HEAD\n", true}, {"a\n=======\r\n", true}, {"||||||| base", true}, {">>>>>>>", true},
		{"========\n", false}, {"<<<<<<<x\n", false}, {"======= x\n", false}, {"<<<<<<<\rX\n", false}, {"======\n=\n", false},
	} {
		for split := 0; split <= len(tc.text); split++ {
			s := markerScan{width: 7}
			got := s.consume([]byte(tc.text[:split])) || s.consume([]byte(tc.text[split:])) || s.consume([]byte{'\n'})
			if got != tc.marked {
				t.Fatalf("%q at split %d: got %t", tc.text, split, got)
			}
		}
	}
}
