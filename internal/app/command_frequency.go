package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/internal/config"
	"github.com/eugenioenko/ttt/internal/filewrite"
	"github.com/eugenioenko/ttt/internal/i18n"
	"github.com/eugenioenko/ttt/internal/ui"
)

const commandFrequencyFile = "command-frequency.json"

type commandFrequencyEntry struct {
	Count    uint64            `json:"count"`
	LastSeen time.Time         `json:"lastSeen"`
	Surfaces map[string]uint64 `json:"surfaces,omitempty"`
}

type commandFrequencyLog struct {
	loaded   bool
	commands map[string]commandFrequencyEntry
}

func (a *App) recordResolvedCommand(id string) {
	if a.Settings == nil || !a.Settings.Debug.CommandLog ||
		id == "editor.insertText" || strings.HasPrefix(id, "debug.commandFrequency.") {
		return
	}
	if a.commandFrequency == nil {
		a.commandFrequency = &commandFrequencyLog{}
	}
	if err := a.commandFrequency.record(id, a.commandFrequencySurface()); err != nil {
		a.reportCommandFrequencyError(err)
		return
	}
	a.commandFrequencyErr = ""
}

func (a *App) commandFrequencySurface() string {
	if a.Root == nil || a.Root.Focused == nil {
		return "other"
	}
	if a.Root.HasModalOverlay() {
		return "dialog"
	}

	switch focused := a.Root.Focused.(type) {
	case *ui.TerminalWidget, *ui.TerminalPanelWidget:
		return "terminal"
	case *ui.EditorGroupWidget:
		if focused.ActiveTerminalTab() != nil {
			return "terminal"
		}
		if focused.IsInlineDiffActive() || focused.ActiveDiffWidget() != nil || focused.ActiveCommitDetailWidget() != nil {
			return "editor.diff"
		}
		return "editor"
	case *ui.SidebarWidget:
		return panelSurface("sidebar", focused.ActivePanel)
	case *ui.BottomPanelWidget:
		return panelSurface("panel", focused.ActivePanel)
	}

	if a.Sidebar != nil && a.Sidebar.ActiveWidget() == a.Root.Focused {
		return panelSurface("sidebar", a.Sidebar.ActivePanel)
	}
	if a.BottomPanel != nil && a.BottomPanel.ActiveWidget() == a.Root.Focused {
		return panelSurface("panel", a.BottomPanel.ActivePanel)
	}
	if a.TerminalPanel != nil && a.TerminalPanel.ActiveWidget() == a.Root.Focused {
		return "terminal"
	}
	return "other"
}

func panelSurface(kind, id string) string {
	if id == "" {
		return kind
	}
	return kind + ":" + id
}

func (l *commandFrequencyLog) load() error {
	if l.loaded {
		return nil
	}
	path, err := commandFrequencyPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		l.commands = make(map[string]commandFrequencyEntry)
		l.loaded = true
		return nil
	}
	if err != nil {
		return err
	}
	var commands map[string]commandFrequencyEntry
	if err := json.Unmarshal(data, &commands); err != nil {
		return fmt.Errorf("read command frequency data: %w", err)
	}
	if commands == nil {
		commands = make(map[string]commandFrequencyEntry)
	}
	l.commands = commands
	l.loaded = true
	return nil
}

func (l *commandFrequencyLog) record(id, surface string) error {
	if err := l.load(); err != nil {
		return err
	}
	entry := l.commands[id]
	entry.Count++
	entry.LastSeen = time.Now().UTC()
	if entry.Surfaces == nil {
		entry.Surfaces = make(map[string]uint64)
	}
	entry.Surfaces[surface]++
	l.commands[id] = entry
	return l.save()
}

func (l *commandFrequencyLog) reset() error {
	path, err := commandFrequencyPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	l.commands = make(map[string]commandFrequencyEntry)
	l.loaded = true
	return nil
}

func (l *commandFrequencyLog) save() error {
	path, err := commandFrequencyPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l.commands, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeCommandFrequencySnapshot(path, data, func(file *os.File) error {
		_, err := file.Write(data)
		return err
	})
}

func writeCommandFrequencySnapshot(path string, data []byte, write func(*os.File) error) error {
	staged, err := filewrite.Stage(path, 0o600, write)
	if err != nil {
		return err
	}
	return staged.Commit(os.Rename)
}

func commandFrequencyPath() (string, error) {
	dir := config.UserConfigDir()
	if dir == "" {
		return "", errors.New(i18n.Text("debug.commandFrequencyUnavailable"))
	}
	return filepath.Join(dir, commandFrequencyFile), nil
}

func (a *App) debugShowCommandFrequency() {
	if a.commandFrequency == nil {
		a.commandFrequency = &commandFrequencyLog{}
	}
	if err := a.commandFrequency.load(); err != nil {
		a.reportCommandFrequencyError(err)
		return
	}
	a.commandFrequencyErr = ""
	if a.EditorGroup == nil {
		if a.Status != nil {
			a.StatusError(i18n.Text("debug.commandFrequencyUnavailable"))
		}
		return
	}
	title := i18n.Text("debug.commandFrequencyTitle")
	a.EditorGroup.OpenBufferReadOnly(title, "", formatCommandFrequency(a.commandFrequency.commands, a.commandFrequencyBindings()))
}

func (a *App) debugResetCommandFrequency() {
	if a.commandFrequency == nil {
		a.commandFrequency = &commandFrequencyLog{}
	}
	if err := a.commandFrequency.reset(); err != nil {
		a.reportCommandFrequencyError(err)
		return
	}
	a.commandFrequencyErr = ""
	if a.Status != nil {
		a.StatusNotify(i18n.Text("debug.commandFrequencyReset"))
	}
}

func (a *App) commandFrequencyBindings() map[string]string {
	bindings := make(map[string][]string)
	for _, keybinding := range a.Keybindings {
		if keybinding.Command == "" {
			continue
		}
		binding := keybinding.Key
		if a.Root != nil {
			binding = FormatKeyBinding(binding, a.Root.ControlModifiers)
		}
		if !slices.Contains(bindings[keybinding.Command], binding) {
			bindings[keybinding.Command] = append(bindings[keybinding.Command], binding)
		}
	}
	result := make(map[string]string, len(bindings))
	for id, values := range bindings {
		sort.Strings(values)
		result[id] = strings.Join(values, ", ")
	}
	return result
}

func formatCommandFrequency(commands map[string]commandFrequencyEntry, bindings map[string]string) []string {
	ids := make([]string, 0, len(commands))
	var total uint64
	idWidth := len(i18n.Text("debug.commandFrequencyCommandID"))
	bindingWidth := len(i18n.Text("debug.commandFrequencyBinding"))
	for id, entry := range commands {
		ids = append(ids, id)
		total += entry.Count
		idWidth = max(idWidth, len(id))
		bindingWidth = max(bindingWidth, len(bindings[id]))
	}
	slices.SortFunc(ids, func(left, right string) int {
		leftCount, rightCount := commands[left].Count, commands[right].Count
		if leftCount > rightCount {
			return -1
		}
		if leftCount < rightCount {
			return 1
		}
		return strings.Compare(left, right)
	})

	countTitle := i18n.Text("debug.commandFrequencyCount")
	percentTitle := i18n.Text("debug.commandFrequencyPercent")
	idTitle := i18n.Text("debug.commandFrequencyCommandID")
	bindingTitle := i18n.Text("debug.commandFrequencyBinding")
	countWidth := max(len(countTitle), len(fmt.Sprint(total)))
	percentWidth := max(len(percentTitle), len("100.0%"))
	var output strings.Builder
	fmt.Fprintf(&output, "%*s  %*s  %-*s  %s\n", countWidth, countTitle, percentWidth, percentTitle, idWidth, idTitle, bindingTitle)
	fmt.Fprintf(&output, "%s  %s  %s  %s\n",
		strings.Repeat("-", countWidth), strings.Repeat("-", percentWidth),
		strings.Repeat("-", idWidth), strings.Repeat("-", bindingWidth))

	lines := strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
	if len(ids) == 0 {
		return append(lines, i18n.Text("debug.commandFrequencyEmpty"))
	}
	for _, id := range ids {
		entry := commands[id]
		percent := 0.0
		if total > 0 {
			percent = float64(entry.Count) / float64(total) * 100
		}
		fmt.Fprintf(&output, "%*d  %*s  %-*s  %s\n",
			countWidth, entry.Count, percentWidth, fmt.Sprintf("%.1f%%", percent),
			idWidth, id, bindings[id])
	}
	return strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
}

func (a *App) reportCommandFrequencyError(err error) {
	if a.commandFrequencyErr == err.Error() {
		return
	}
	a.commandFrequencyErr = err.Error()
	slog.Error("command frequency", "error", err)
	if a.Status != nil {
		a.StatusError(i18n.Format("status.error", i18n.Args{"error": err.Error()}))
	}
}
