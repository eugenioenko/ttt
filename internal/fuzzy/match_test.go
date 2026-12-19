package fuzzy

import "testing"

func TestFuzzyMatchExactSubstring(t *testing.T) {
	ok, score := Match("open", "File: Open")
	if !ok {
		t.Fatal("expected 'open' to match 'File: Open'")
	}
	if score < 1000 {
		t.Fatalf("exact substring should score >= 1000, got %d", score)
	}
}

func TestFuzzyMatchInitials(t *testing.T) {
	ok, _ := Match("oc", "Open Changes")
	if !ok {
		t.Fatal("expected 'oc' to match 'Open Changes'")
	}
}

func TestFuzzyMatchPartialWords(t *testing.T) {
	// "ttu" matches T-r-a-n-s-f-o-r-m (skip) t-o (skip) U-ppercase
	ok, _ := Match("ttu", "Transform to Uppercase")
	if !ok {
		t.Fatal("expected 'ttu' to match 'Transform to Uppercase'")
	}
}

func TestFuzzyMatchNoMatchMissingChar(t *testing.T) {
	// "tul" should NOT match "Transform to Uppercase" -- no 'l' in the candidate
	ok, _ := Match("tul", "Transform to Uppercase")
	if ok {
		t.Fatal("expected 'tul' to NOT match 'Transform to Uppercase' (no 'l' in candidate)")
	}
}

func TestFuzzyMatchCaseInsensitive(t *testing.T) {
	ok, _ := Match("FILE", "File: Save")
	if !ok {
		t.Fatal("expected case-insensitive match")
	}
}

func TestFuzzyMatchEmptyQuery(t *testing.T) {
	ok, score := Match("", "anything")
	if !ok {
		t.Fatal("empty query should match everything")
	}
	if score != 0 {
		t.Fatalf("empty query should score 0, got %d", score)
	}
}

func TestFuzzyMatchNoMatch(t *testing.T) {
	ok, _ := Match("xyz", "File: Open")
	if ok {
		t.Fatal("expected 'xyz' to not match 'File: Open'")
	}
}

func TestFuzzyMatchOutOfOrder(t *testing.T) {
	ok, _ := Match("po", "Open")
	if ok {
		t.Fatal("expected 'po' to not match 'Open' (out of order)")
	}
}

func TestMatchRanking(t *testing.T) {
	for _, tc := range []struct {
		query, higher, lower string
	}{
		{"fb", "fb", "feature/backup"},
		{"fix", "fix", "bugfix"},
		{"feature/checkout-branch", "feature/checkout-branch", "feature/checkout--branch"},
		{"feature/checkout-branch", "myfeature/checkout-branch", "feature/checkout--branch"},
		{"feature/checkout-branch", "feature/checkout--branch", "f-eature/checkout--branch"},
		{"fix", "bug/fix", "bugfix"},
		{"fb", "feature/backup", "featureXbackup"},
		{"ftb", "ft-backup", "f-t-backup"},
	} {
		higher, okHigher := Rank(tc.query, tc.higher)
		lower, okLower := Rank(tc.query, tc.lower)
		if !okHigher || !okLower || higher.Compare(lower) <= 0 {
			t.Errorf("query %q should rank %q (%+v) above %q (%+v)", tc.query, tc.higher, higher, tc.lower, lower)
		}
	}
}

func TestFuzzyMatchFilePath(t *testing.T) {
	ok, _ := Match("pw", "internal/ui/palette_widget.go")
	if !ok {
		t.Fatal("expected 'pw' to match file path")
	}
}

func TestFuzzyMatchSingleChar(t *testing.T) {
	ok, _ := Match("s", "Split Editor Right")
	if !ok {
		t.Fatal("single char should match")
	}
}

func TestFuzzyMatchExactMatch(t *testing.T) {
	ok, score := Match("File: Save", "File: Save")
	if !ok {
		t.Fatal("exact match should work")
	}
	if score < 1000 {
		t.Fatalf("exact match should have high score, got %d", score)
	}
}

func TestFuzzyMatchStartOfString(t *testing.T) {
	_, scoreStart := Match("file", "File: Save")
	_, scoreMid := Match("save", "File: Save")

	if scoreStart <= scoreMid {
		t.Fatalf("start-of-string match (%d) should score higher than mid-string (%d)",
			scoreStart, scoreMid)
	}
}

func TestFuzzyMatchUTF8CaseLengthChange(t *testing.T) {
	ok, score := Match("a", "\u023a\u023a/a")
	if !ok {
		t.Fatal("expected 'a' to match after expanding-lowercase prefix")
	}
	if score != 1050 {
		t.Fatalf("expected word-boundary substring score 1050, got %d", score)
	}

	ok, score = Match("open", "\u0130/open")
	if !ok {
		t.Fatal("expected 'open' to match after shrinking-lowercase prefix")
	}
	if score != 1050 {
		t.Fatalf("expected word-boundary substring score 1050, got %d", score)
	}
}
