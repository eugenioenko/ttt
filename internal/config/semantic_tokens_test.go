package config

import (
	"encoding/json"
	"testing"
)

func TestSemanticTokensRequireOptIn(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{`{}`, false},
		{`{"semanticTokens":null}`, false},
		{`{"semanticTokens":false}`, false},
		{`{"semanticTokens":true}`, true},
	} {
		s := DefaultLSPSettings()
		if err := json.Unmarshal([]byte(tc.input), &s); err != nil {
			t.Fatal(err)
		}
		if got := s.IsSemanticTokensEnabled(); got != tc.want {
			t.Errorf("%s: enabled = %v, want %v", tc.input, got, tc.want)
		}
	}
}
