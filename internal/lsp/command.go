package lsp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Relative executable paths belong to the server root, not ttt's process directory.
func CommandPath(command, workDir string) string {
	if workDir != "" && !filepath.IsAbs(command) && strings.ContainsAny(command, `/\`) {
		return filepath.Join(workDir, command)
	}
	return command
}

func MissingCommand(command []string, workDir string) string {
	if len(command) == 0 {
		return ""
	}
	executable := CommandPath(command[0], workDir)
	if _, err := exec.LookPath(executable); err != nil {
		return executable
	}
	// A cmd launcher is available only when both cmd.exe and its script exist.
	if strings.EqualFold(filepath.Base(command[0]), "cmd.exe") && len(command) == 5 &&
		strings.EqualFold(command[1], "/d") && strings.EqualFold(command[2], "/s") && strings.EqualFold(command[3], "/c") &&
		strings.EqualFold(filepath.Ext(command[4]), ".cmd") {
		script := strings.ReplaceAll(command[4], `\`, "/")
		if !filepath.IsAbs(script) {
			script = filepath.Join(workDir, script)
		}
		if info, err := os.Stat(script); err != nil || !info.Mode().IsRegular() {
			if !strings.ContainsAny(command[4], `/\`) {
				if _, err := exec.LookPath(command[4]); err == nil {
					return ""
				}
			}
			return script
		}
	}
	return ""
}
