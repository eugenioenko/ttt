package app

import (
	"testing"

	"github.com/eugenioenko/ttt/v2/internal/config"
	"github.com/eugenioenko/ttt/v2/internal/config/langtools"
)

func TestSettingsFormatterChangesAreDeferredAndMerged(t *testing.T) {
	s := config.DefaultSettings()
	s.Formatters = map[string]string{"go": "custom-go", "py": "custom-python"}
	tools, err := langtools.Tools()
	if err != nil {
		t.Fatal(err)
	}
	v := &settingsView{working: s, baseline: s, tools: &languageToolsView{tools: tools}}
	v.detachToolMaps()
	for _, tool := range tools {
		if tool.ID == "gofmt" {
			langtools.Enable(&v.working, tool)
		}
	}
	if s.Formatters["go"] != "custom-go" {
		t.Fatal("toggling a formatter changed live settings before Apply")
	}
	s.Formatters["py"] = "new-python"
	v.commitLanguageTools(&s)
	if s.Formatters["go"] != "gofmt" || s.Formatters["py"] != "new-python" {
		t.Fatalf("Apply must merge only edited formatter extensions: %v", s.Formatters)
	}
	v.working, v.baseline = s, s
	v.detachToolMaps()
	delete(v.working.Formatters, "go")
	v.commitLanguageTools(&s)
	if _, ok := s.Formatters["go"]; ok {
		t.Fatal("Apply did not remove the unchecked formatter")
	}
}
