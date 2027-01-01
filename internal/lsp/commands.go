package lsp

import "encoding/json"

// ShowReferencesCommand is the VS Code client-side command for a code lens
// that lists locations. phpantom_lsp uses it when the client does not
// advertise window/showDocument, so ttt must act on it itself instead of
// sending it to workspace/executeCommand.
const ShowReferencesCommand = "editor.action.showReferences"

// ParseShowReferences returns the locations carried by an
// editor.action.showReferences command. Its arguments are the origin document
// URI, position, and locations; the origin is not needed to show or jump to
// the results.
func ParseShowReferences(command Command) ([]Location, bool) {
	if command.Command != ShowReferencesCommand || len(command.Arguments) < 3 {
		return nil, false
	}
	var locations []Location
	if err := json.Unmarshal(command.Arguments[2], &locations); err != nil {
		return nil, false
	}
	return locations, true
}
