package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMarkdownRememberViewStateDefaultsAndRoundTrip(t *testing.T) {
	dir := withTempConfigDir(t)
	for _, data := range []string{`{}`, `{"markdown":{"wrapWidth":100}}`} {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if !LoadSettings().Markdown.RememberViewState {
			t.Fatalf("rememberViewState should default to true for %s", data)
		}
	}
	s := DefaultSettings()
	s.Markdown.RememberViewState = false
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if LoadSettings().Markdown.RememberViewState {
		t.Fatal("explicit false did not survive saving and loading settings")
	}
}
