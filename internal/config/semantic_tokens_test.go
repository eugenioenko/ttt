package config

import (
	"encoding/json"
	"testing"
)

func TestSemanticTokensEnabledByDefault(t *testing.T) {
	var s LSPSettings
	if !s.IsSemanticTokensEnabled() {
		t.Fatal("semantic tokens are off without a setting")
	}
	disabled := false
	s.SemanticTokens = &disabled
	if s.IsSemanticTokensEnabled() {
		t.Fatal("explicit off ignored")
	}
	enabled := true
	s.SemanticTokens = &enabled
	if !s.IsSemanticTokensEnabled() {
		t.Fatal("explicit on ignored")
	}
	if err := json.Unmarshal([]byte(`{"semanticTokens":false}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.IsSemanticTokensEnabled() {
		t.Fatal("settings key ignored")
	}
}
