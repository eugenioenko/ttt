package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenioenko/ttt/internal/command"
	"github.com/eugenioenko/ttt/internal/config"
)

func TestCommandFrequencyOptInPersistenceAndReset(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	a := &App{Settings: &settings}
	a.recordResolvedCommand("editor.deleteLine")
	path := filepath.Join(config.UserConfigDir(), commandFrequencyFile)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("disabled command logging created the file: err = %v", err)
	}

	settings.Debug.CommandLog = true
	a.recordResolvedCommand("editor.deleteLine")
	a.recordResolvedCommand("editor.deleteLine")
	a.recordResolvedCommand("editor.insertText")
	a.recordResolvedCommand("debug.commandFrequency.show")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]commandFrequencyEntry
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	entry, ok := got["editor.deleteLine"]
	if !ok {
		t.Fatalf("recorded IDs = %v, want editor.deleteLine", got)
	}
	if entry.Count != 2 || entry.LastSeen.IsZero() || entry.Surfaces["other"] != 2 {
		t.Fatalf("recorded entry = %+v, want two editor command executions", entry)
	}
	if len(got) != 1 {
		t.Fatalf("unexpected recorded command IDs: %v", got)
	}
	if strings.Contains(string(data), "insertText") || strings.Contains(string(data), "debug.commandFrequency.show") {
		t.Fatalf("log contains excluded command IDs: %s", data)
	}

	if err := a.commandFrequency.reset(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("reset did not remove the persisted log: err = %v", err)
	}
}

func TestCommandFrequencyRegistryHookRecordsOnlyResolvedIDs(t *testing.T) {
	config.OverrideConfigDir = t.TempDir()
	t.Cleanup(func() { config.OverrideConfigDir = "" })

	settings := config.DefaultSettings()
	settings.Debug.CommandLog = true
	a := &App{Settings: &settings, Reg: command.NewRegistry()}
	a.Reg.SetExecutionHook(a.recordResolvedCommand)
	a.Reg.Register(command.Command{ID: "changes.stageFile", Handler: func() {}})
	if !a.Reg.Execute("changes.stageFile") {
		t.Fatal("registered command did not execute")
	}

	data, err := os.ReadFile(filepath.Join(config.UserConfigDir(), commandFrequencyFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"changes.stageFile"`) {
		t.Fatalf("resolved command ID was not recorded: %s", data)
	}
	if strings.Contains(string(data), "typed text") {
		t.Fatalf("typed text was recorded: %s", data)
	}
}

func TestFormatCommandFrequencySortsAndShowsPercentages(t *testing.T) {
	entries := map[string]commandFrequencyEntry{
		"editor.save":       {Count: 1},
		"editor.deleteLine": {Count: 3},
	}
	lines := formatCommandFrequency(entries, map[string]string{"editor.deleteLine": "Ctrl+D"})
	report := strings.Join(lines, "\n")
	deleteLineIndex, saveIndex := strings.Index(report, "editor.deleteLine"), strings.Index(report, "editor.save")
	if deleteLineIndex < 0 || saveIndex < 0 || deleteLineIndex > saveIndex {
		t.Fatalf("commands are not sorted by descending count: %s", report)
	}
	if !strings.Contains(report, "75.0%") || !strings.Contains(report, "25.0%") || !strings.Contains(report, "Ctrl+D") {
		t.Fatalf("report is missing percentages or resolved binding: %s", report)
	}

	entries["editor.deleteLine"] = commandFrequencyEntry{Count: 3, Surfaces: map[string]uint64{"editor.diff": 2, "sidebar:changes": 1}}
	report = strings.Join(formatCommandFrequency(entries, nil), "\n")
	if strings.Contains(report, "editor.diff") || strings.Contains(report, "sidebar:changes") {
		t.Fatalf("report should omit surface breakdown: %s", report)
	}

	empty := formatCommandFrequency(nil, nil)
	for _, line := range empty {
		if strings.Contains(line, "\n") {
			t.Fatalf("empty report line contains embedded newline: %q", line)
		}
	}
}
