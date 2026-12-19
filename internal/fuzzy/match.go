package fuzzy

import (
	"cmp"
	"strings"
)

type Result struct {
	Score     int
	Substring bool
}

// Long runs of consecutive matches can outscore a literal substring.
func (r Result) Compare(other Result) int {
	if r.Substring != other.Substring {
		if r.Substring {
			return 1
		}
		return -1
	}
	return cmp.Compare(r.Score, other.Score)
}

func Match(query, candidate string) (bool, int) {
	result, ok := Rank(query, candidate)
	return ok, result.Score
}

func Rank(query, candidate string) (Result, bool) {
	if query == "" {
		return Result{}, true
	}

	lowerQuery := strings.ToLower(query)
	lowerCandidate := strings.ToLower(candidate)

	if idx := strings.Index(lowerCandidate, lowerQuery); idx >= 0 {
		score := 1000
		// Bonus for matching at start of string.
		if idx == 0 {
			score += 100
		}
		// Bonus for matching at start of a word.
		if idx > 0 && isWordBoundary(rune(lowerCandidate[idx-1])) {
			score += 50
		}
		return Result{Score: score, Substring: true}, true
	}

	// Fuzzy match: each query character must appear in order.
	candidateRunes := []rune(lowerCandidate)
	queryRunes := []rune(lowerQuery)
	origRunes := []rune(candidate)

	qi := 0 // index into query
	score := 0
	lastMatchIdx := -1
	consecutive := 0

	for ci := 0; ci < len(candidateRunes) && qi < len(queryRunes); ci++ {
		if candidateRunes[ci] == queryRunes[qi] {
			// Consecutive match bonus.
			if lastMatchIdx == ci-1 {
				consecutive++
				score += consecutive * 8
			} else {
				consecutive = 0
			}

			// Word boundary bonus: match at start of word.
			if ci == 0 {
				score += 20
			} else if isWordBoundary(candidateRunes[ci-1]) {
				score += 15
			}

			// Bonus for matching uppercase letters (initials).
			if ci < len(origRunes) && origRunes[ci] >= 'A' && origRunes[ci] <= 'Z' {
				score += 5
			}

			lastMatchIdx = ci
			qi++
		}
	}

	if qi < len(queryRunes) {
		return Result{}, false
	}

	// Base score for a fuzzy match.
	score += 100

	// Penalty for longer candidates (prefer shorter, more specific matches).
	score -= len(candidateRunes) / 4

	return Result{Score: score}, true
}

func isWordBoundary(r rune) bool {
	return r == ' ' || r == '/' || r == '\\' || r == '_' || r == '-' || r == '.' || r == ':'
}
