package lsp

import (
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
